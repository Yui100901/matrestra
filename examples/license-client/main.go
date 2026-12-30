// Command license-client is an ephemeral software installation for the
// license center walkthrough. One process owns one key, session and binding.
// Use a private pipe for requests. Never place credentials on the command line.
package main

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func main() {
	origin := flag.String("origin", "", "device HTTPS origin")
	ca := flag.String("ca", "", "optional trusted PEM root file")
	grace := flag.Bool("grace", false, "opt in to restricted local grace")
	flag.Parse()
	var roots *x509.CertPool
	if *ca != "" {
		pem, err := os.ReadFile(*ca)
		roots = x509.NewCertPool()
		if err != nil || !roots.AppendCertsFromPEM(pem) {
			fmt.Fprintln(os.Stderr, "invalid root certificate")
			os.Exit(2)
		}
	}
	send, err := terminal.NewHTTPS(*origin, roots)
	if err != nil || flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "expected --origin https://host:port [--ca FILE] [--grace]")
		os.Exit(2)
	}
	if err := run(os.Stdin, os.Stdout, send, *grace); err != nil {
		fmt.Fprintln(os.Stderr, "client stopped")
		os.Exit(1)
	}
}

type command struct {
	Op         string             `json:"op"`
	Enrollment *device.Enrollment `json:"enrollment,omitempty"`
	Key        string             `json:"key,omitempty"`
	RequestID  string             `json:"requestId,omitempty"`
	Feature    device.Feature     `json:"feature,omitempty"`
}

// Explicit public projection. Never serialize a command, packet, private
// key, raw protocol response, session handle or underlying error.
type result struct {
	Code         string               `json:"code"`
	PublicKey    string               `json:"publicKey,omitempty"`
	State        string               `json:"state,omitempty"`
	BindingID    string               `json:"bindingId,omitempty"`
	Generation   int64                `json:"bindingGeneration,omitempty"`
	IdleUntil    int64                `json:"idleUntil,omitempty"`
	LicenseUntil int64                `json:"licenseUntil,omitempty"`
	StartedAt    int64                `json:"startedAt,omitempty"`
	RefreshedAt  int64                `json:"refreshedAt,omitempty"`
	SeatUntil    int64                `json:"seatUntil,omitempty"`
	GraceUntil   int64                `json:"graceUntil,omitempty"`
	Allowed      *bool                `json:"allowed,omitempty"`
	Subscription *device.Subscription `json:"subscription,omitempty"`
}

type installation struct {
	client   *terminal.Client
	software device.SoftwareRef
	binding  device.Binding
}

func (x *installation) execute(ctx context.Context, in command) (result, error) {
	c := x.client
	var out result
	switch in.Op {
	case "enroll":
		if in.Enrollment == nil || in.Enrollment.Software == nil || c.Identity().ID != "" {
			return out, device.ErrInvalid
		}
		state, err := c.Enroll(ctx, *in.Enrollment)
		if err != nil {
			return out, err
		}
		x.software = *in.Enrollment.Software
		out.State = state
	case "connect":
		return out, c.Connect(ctx)
	case "activate":
		a, err := c.Activate(ctx, device.Activation{SoftwareRef: x.software, Key: in.Key, RequestID: in.RequestID})
		if err != nil {
			return out, err
		}
		x.binding = a.Binding(x.software)
		out.BindingID, out.Generation, out.LicenseUntil = a.BindingID, a.Generation, a.ExpiresAt
	case "subscription":
		if in.Key != "" || in.RequestID != "" || in.Enrollment != nil || in.Feature != (device.Feature{}) {
			return out, device.ErrInvalid
		}
		v, err := c.Subscription(ctx, x.software)
		if err != nil {
			return out, err
		}
		x.binding, out.Subscription = v.Binding, &v
	case "heartbeat":
		l, err := c.Heartbeat(ctx, x.binding)
		if err != nil {
			return out, err
		}
		out.BindingID, out.Generation = l.BindingID, l.BindingGeneration
		out.StartedAt, out.RefreshedAt = l.StartedAt, l.RefreshedAt
		out.SeatUntil, out.LicenseUntil, out.GraceUntil = l.ExpiresAt, l.LicenseUntil, l.GraceUntil
	case "authorize":
		return out, c.Authorize(ctx, x.binding, in.Feature)
	case "authorizeFree":
		// The server still checks the installation, release and declared feature.
		// An expired or moved commercial binding must not shadow a free feature.
		return out, c.Authorize(ctx, device.Binding{SoftwareRef: x.software}, in.Feature)
	case "offline":
		allowed := c.OfflineAllowed(x.binding, in.Feature)
		out.Allowed = &allowed
	case "renew":
		return out, c.Renew(ctx)
	case "disconnect":
		return out, c.Disconnect(ctx)
	default:
		return out, device.ErrInvalid
	}
	return out, nil
}

func code(err error) string {
	var rejection terminal.Rejection
	switch {
	case err == nil:
		return "ok"
	case errors.As(err, &rejection):
		return string(rejection.Code)
	case errors.Is(err, terminal.ErrSession):
		return "session_required"
	case errors.Is(err, terminal.ErrTransport):
		return "unreachable"
	default:
		return "invalid_message"
	}
}

func run(input io.Reader, output io.Writer, send terminal.Transport, grace bool) error {
	_, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		return err
	}
	c, err := terminal.New(terminal.Identity{KeyVersion: 1, Capability: 1}, private, send, nil)
	clear(private)
	if err != nil {
		return err
	}
	c.SetOfflineGrace(grace)
	x := installation{client: c}
	encoder := json.NewEncoder(output)
	if err := encoder.Encode(result{Code: "ok", PublicKey: c.PublicKey()}); err != nil {
		return err
	}
	reader := bufio.NewScanner(input)
	reader.Buffer(make([]byte, device.ControlLimit), device.ControlLimit)
	for reader.Scan() {
		var in command
		var out result
		err := device.Decode(reader.Bytes(), &in)
		clear(reader.Bytes())
		if err == nil {
			out, err = x.execute(context.Background(), in)
		}
		if err != nil {
			out = result{}
		} else {
			out.IdleUntil = c.SessionDeadline()
		}
		out.Code = code(err)
		if err := encoder.Encode(out); err != nil {
			return err
		}
	}
	return reader.Err()
}
