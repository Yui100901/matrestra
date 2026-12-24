//go:build iot || rooms || mqtt || complete

package host

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"os"

	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	"github.com/Yui100901/matrestra/internal/modules/mqtt/bridge"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/tlsport"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/protocol/mqtt5"
)

func openBroker(ctx context.Context, c config.Config, rt access.Runtime, master []byte) (func(context.Context), error) {
	ids, err := deviceService(ctx, rt, master)
	if err != nil {
		return nil, err
	}
	effect, err := deviceOperations(ctx, rt, master, ids)
	if err != nil {
		return nil, err
	}
	cfg := mqtt5.Config{URL: c.MQTTURL, Username: c.MQTTUser}
	invalid := errors.New("invalid broker configuration or credentials file")
	if c.MQTTCA != "" {
		pem, err := os.ReadFile(c.MQTTCA)
		cfg.Roots = x509.NewCertPool()
		if err != nil || len(pem) > 1<<20 || !cfg.Roots.AppendCertsFromPEM(pem) {
			return nil, invalid
		}
	}
	pass, err := tlsport.Secret(c, c.MQTTPasswordFile)
	cfg.Password = bytes.TrimSuffix(bytes.TrimSuffix(pass, []byte("\n")), []byte("\r"))
	if err != nil || !cfg.Valid() {
		clear(pass)
		return nil, invalid
	}
	if err := ids.Detach(ctx, "mqtt", ""); err != nil {
		clear(pass)
		return nil, err
	}
	b := &bridge.Bridge{Config: cfg,
		Active: func(ctx context.Context) bool { return ids.StreamReady(ctx, "mqtt", "") },
		Detach: func(ctx context.Context) error { return ids.Detach(ctx, "mqtt", "") },
		Exchange: func(ctx context.Context, packet []byte, route mqtt5.Route, id string) (device.Response, error) {
			return ids.ExchangeStream(ctx, packet, effect, devices.Link{Channel: "mqtt", ID: id, Match: func(q device.Request) bool { return mqtt5.Lane(q) == route.Lane }})
		},
	}
	return func(ctx context.Context) { defer clear(pass); b.Run(ctx) }, nil
}
