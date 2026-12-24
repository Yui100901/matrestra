package mqtt5

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"errors"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/eclipse/paho.golang/paho"
	"io"
	"testing"
)

func TestProfile(t *testing.T) {
	key := "device." + rand.Text()
	for _, v := range []string{"mqtt://host:1883", "https://host", "mqtts://host", "mqtts://host:1/mqtt", "mqtts://host:65536", "wss://user:secret@broker/mqtt", "wss://broker/mqtt?token=unsafe", "wss://broker/mqtt#fragment", "wss://broker/../admin"} {
		if (Config{URL: v, Username: "node", Password: []byte("test")}).Valid() {
			t.Fatal("unsafe broker URL")
		}
	}
	for _, v := range []string{"mqtts://host:8883", "wss://[::1]:8084/mqtt"} {
		if !(Config{URL: v, Username: "node", Password: []byte("test")}).Valid() {
			t.Fatal("broker URL")
		}
	}
	if (Config{URL: "mqtts://host:8883"}).Valid() {
		t.Fatal("anonymous broker")
	}
	for _, lane := range lanes {
		r := Route{key, rand.Text(), lane}
		for _, v := range []string{r.Request(), r.Reply()} {
			if got, ok := Parse(v); !ok || got != r {
				t.Fatal("route")
			}
			if _, ok := Parse(v + "/suffix"); ok {
				t.Fatal("extra segment")
			}
		}
	}
	for _, k := range []string{"+", "#", "enroll." + rand.Text(), "device.bad", "device." + rand.Text() + "/other"} {
		if (Route{k, rand.Text(), "commands"}).Valid() {
			t.Fatal("invalid route")
		}
	}
	for _, v := range Requests() {
		if _, ok := Parse(v); ok {
			t.Fatal("wildcard publish")
		}
	}
}

func TestFrameAdmission(t *testing.T) {
	s := &Session{frames: make(chan Frame, 2)}
	r := Route{"device." + rand.Text(), rand.Text(), "commands"}
	for _, p := range []*paho.Publish{
		{Topic: r.Reply(), Payload: []byte("cmd"), QoS: 1, Retain: true},
		{Topic: r.Request(), Payload: []byte("pull"), QoS: 1, Retain: true},
		{Topic: r.Reply(), Payload: []byte("cmd"), QoS: 0},
		{Topic: r.Reply(), Payload: []byte("cmd"), QoS: 2},
		{Topic: r.Reply(), Payload: make([]byte, device.DataLimit+1), QoS: 1},
		{Topic: Requests()[0], Payload: []byte("x"), QoS: 1},
	} {
		s.receive(paho.PublishReceived{Packet: p})
	}
	if len(s.frames) != 0 {
		t.Fatal("invalid frame accepted")
	}
	s.receive(paho.PublishReceived{Packet: &paho.Publish{Topic: r.Reply(), Payload: make([]byte, device.DataLimit), QoS: 1}})
	if len(s.frames) != 1 {
		t.Fatal("limit rejected")
	}
}
func TestBoundBeforePacketAllocation(t *testing.T) {
	for _, b := range [][]byte{{0x30, 0xff, 0xff, 0x7f}, {0x30, 0x80, 0x80, 0x80, 0x80}, {0x30, 0x80, 0}} {
		c := &boundedConn{reader: bufio.NewReader(bytes.NewReader(b))}
		if _, err := c.Read(make([]byte, 1)); !errors.Is(err, device.ErrInvalid) {
			t.Fatal("invalid remaining length", err)
		}
	}
	wire := []byte{0x30, 2, 9, 1, 0xd0, 0}
	c := &boundedConn{reader: bufio.NewReader(bytes.NewReader(wire))}
	if got, err := io.ReadAll(c); err != nil || !bytes.Equal(got, wire) {
		t.Fatal("packet boundaries", err)
	}
}
