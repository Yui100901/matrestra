package mqtt5

import (
	"context"
	"crypto/rand"
	"net"
	"sync"
	"sync/atomic"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/eclipse/paho.golang/packets"
	"github.com/eclipse/paho.golang/paho"
)

type Frame struct {
	Topic   string
	Payload []byte
}

type Session struct {
	client *paho.Client
	conn   net.Conn
	id     string
	frames chan Frame
	once   sync.Once
	paused atomic.Bool
}

// Open starts a clean MQTT 5 session. No durable broker queue or library
// reconnect loop may replay a previously extracted operation.
func Open(ctx context.Context, c Config) (*Session, error) {
	return open(ctx, c, false)
}

// OpenPaused permits subscription checks without accepting application frames.
// While a previous bridge still owns the topics, discard all candidate traffic.
func OpenPaused(ctx context.Context, c Config) (*Session, error) {
	return open(ctx, c, true)
}

func (s *Session) Activate() { s.paused.Store(false) }

func open(ctx context.Context, c Config, paused bool) (*Session, error) {
	ctx, cancel := context.WithTimeout(ctx, device.RequestTimeout)
	defer cancel()
	conn, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}
	s := &Session{id: rand.Text(), conn: conn, frames: make(chan Frame, 64)}
	s.paused.Store(paused)
	s.client = paho.NewClient(paho.ClientConfig{ClientID: s.id, Conn: packets.NewThreadSafeConn(conn), PacketTimeout: device.RequestTimeout, OnPublishReceived: []func(paho.PublishReceived) (bool, error){s.receive}})
	size := uint32(packetLimit)
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	ack, err := s.client.Connect(ctx, &paho.Connect{ClientID: s.id, KeepAlive: 10, CleanStart: true,
		UsernameFlag: true, PasswordFlag: true, Username: c.Username, Password: c.Password,
		Properties: &paho.ConnectProperties{MaximumPacketSize: &size}})
	stop()
	if err != nil || ack == nil || ack.ReasonCode != 0 || ack.SessionPresent {
		conn.Close()
		if ack != nil {
			if ack.ReasonCode == 0x86 || ack.ReasonCode == 0x87 {
				return nil, ErrAuthentication
			}
			return nil, ErrRefused
		}
		return nil, ErrClosed
	}
	return s, nil
}

func (s *Session) receive(v paho.PublishReceived) (bool, error) {
	if s.paused.Load() {
		return true, nil
	}
	p := v.Packet
	if p == nil || p.QoS != 1 || p.Retain || len(p.Payload) == 0 || len(p.Payload) > device.DataLimit {
		return true, nil
	}
	if _, ok := Parse(p.Topic); !ok {
		return true, nil
	}
	// Never block the MQTT reader on application work, including outgoing PUBACKs.
	// Overflow produces no business reply or side effect.
	select {
	case s.frames <- Frame{p.Topic, p.Payload}:
	default:
	}
	return true, nil
}
func (s *Session) ID() string            { return s.id }
func (s *Session) Frames() <-chan Frame  { return s.frames }
func (s *Session) Done() <-chan struct{} { return s.client.Done() }
func (s *Session) Close() error {
	s.once.Do(func() { _ = s.conn.Close(); <-s.client.Done() })
	return nil
}

// Subscribe refuses a QoS downgrade and suppresses stored messages. Preserve
// the retain flag even on live publishes so both sides can reject them.
func (s *Session) Subscribe(ctx context.Context, topics ...string) error {
	if len(topics) == 0 {
		return device.ErrInvalid
	}
	sub := &paho.Subscribe{}
	for _, topic := range topics {
		sub.Subscriptions = append(sub.Subscriptions, paho.SubscribeOptions{Topic: topic, QoS: 1, RetainHandling: 2, RetainAsPublished: true, NoLocal: true})
	}
	ctx, cancel := context.WithTimeout(ctx, device.RequestTimeout)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { s.conn.Close() })
	defer stop()
	ack, err := s.client.Subscribe(ctx, sub)
	if ack == nil {
		return ErrClosed
	}
	if err != nil || len(ack.Reasons) != len(topics) {
		return ErrRefused
	}
	for _, v := range ack.Reasons {
		if v != 1 {
			return ErrRefused
		}
	}
	return nil
}

func (s *Session) Publish(ctx context.Context, f Frame) error {
	if _, ok := Parse(f.Topic); !ok || len(f.Payload) == 0 || len(f.Payload) > device.DataLimit {
		return device.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, device.RequestTimeout)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { s.conn.Close() })
	defer stop()
	expiry := uint32(device.RequestTimeout.Seconds())
	ack, err := s.client.Publish(ctx, &paho.Publish{Topic: f.Topic, Payload: f.Payload, QoS: 1, Retain: false, Properties: &paho.PublishProperties{MessageExpiry: &expiry}})
	if ack != nil && ack.ReasonCode >= 0x80 {
		return ErrRefused
	}
	if err != nil || ack == nil || ack.ReasonCode != 0 {
		return ErrClosed
	}
	return nil
}
