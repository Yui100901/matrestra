// Command terminal-client reads one device invocation on a private pipe.
// It uses exactly one selected transport and prints only public references.
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/protocol/mqtt5"
	"github.com/Yui100901/matrestra/sdk/terminal"
	"github.com/Yui100901/matrestra/sdk/terminal/mqtt"
	"github.com/Yui100901/matrestra/sdk/terminal/wss"
)

type input struct {
	Channel    string              `json:"channel"`
	URL        string              `json:"url"`
	CA         string              `json:"ca"`
	Username   string              `json:"username"`
	Password   string              `json:"password"`
	Seed       string              `json:"seed"`
	DeviceID   string              `json:"deviceId"`
	KeyVersion int64               `json:"keyVersion"`
	Capability int64               `json:"capability"`
	Enroll     *device.Enrollment  `json:"enroll,omitempty"`
	Property   *device.Observation `json:"property,omitempty"`
}

func (v input) transport(ctx context.Context) (terminal.Transport, io.Closer, error) {
	var roots *x509.CertPool
	if v.CA != "" {
		pem, err := os.ReadFile(v.CA)
		roots = x509.NewCertPool()
		if err != nil || !roots.AppendCertsFromPEM(pem) {
			return nil, nil, device.ErrInvalid
		}
	}
	switch v.Channel {
	case "https":
		send, err := terminal.NewHTTPS(v.URL, roots)
		return send, nil, err
	case "wss":
		c, err := wss.Dial(ctx, v.URL, roots)
		if err != nil {
			return nil, nil, err
		}
		return c.Exchange, c, nil
	case "mqtt":
		pass := []byte(v.Password)
		defer clear(pass)
		c, err := mqtt.Dial(ctx, mqtt5.Config{URL: v.URL, Username: v.Username, Password: pass, Roots: roots})
		if err != nil {
			return nil, nil, err
		}
		return c.Exchange, c, nil
	}
	return nil, nil, device.ErrInvalid
}
func run(ctx context.Context, in io.Reader, out io.Writer) error {
	var v input
	raw, err := io.ReadAll(io.LimitReader(in, device.DataLimit+1))
	defer clear(raw)
	if err != nil || device.Decode(raw, &v) != nil || (v.DeviceID == "") == (v.Enroll == nil) || v.KeyVersion < 1 || v.Capability < 1 ||
		v.Channel != "mqtt" && (v.Username != "" || v.Password != "") {
		return device.ErrInvalid
	}
	seed, err := base64.RawURLEncoding.Strict().DecodeString(v.Seed)
	defer clear(seed)
	if err != nil || len(seed) != ed25519.SeedSize {
		return device.ErrInvalid
	}
	private := ed25519.NewKeyFromSeed(seed)
	defer clear(private)
	send, closer, err := v.transport(ctx)
	if err != nil {
		return err
	}
	if closer != nil {
		defer closer.Close()
	}
	c, err := terminal.New(terminal.Identity{ID: v.DeviceID, Capability: v.Capability, KeyVersion: v.KeyVersion}, private, send, nil)
	if err != nil {
		return err
	}
	encode := json.NewEncoder(out)
	if v.Enroll != nil {
		state, err := c.Enroll(ctx, *v.Enroll)
		if err != nil {
			return err
		}
		if err := encode.Encode(map[string]string{"deviceId": c.Identity().ID, "state": state}); err != nil {
			return err
		}
		if state != "active" {
			return nil
		}
	}
	if err := c.Connect(ctx); err != nil {
		return err
	}
	if v.Property != nil {
		saved, err := c.ReportProperty(ctx, *v.Property)
		if err != nil {
			return err
		}
		if err := encode.Encode(saved); err != nil {
			return err
		}
	}
	if err := c.Disconnect(ctx); err != nil {
		return err
	}
	return encode.Encode(map[string]string{"deviceId": c.Identity().ID, "state": "disconnected"})
}
func main() {
	if run(context.Background(), os.Stdin, os.Stdout) != nil {
		fmt.Fprintln(os.Stderr, "device exchange failed")
		os.Exit(1)
	}
}
