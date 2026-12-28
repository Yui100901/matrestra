//go:build iot || rooms || mqtt || complete

package host

import (
	"bytes"
	"context"
	"crypto/x509"
	"database/sql"
	"errors"
	"os"

	"github.com/Yui100901/matrestra/api"
	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	mqttapp "github.com/Yui100901/matrestra/internal/modules/mqtt/app"
	"github.com/Yui100901/matrestra/internal/modules/mqtt/bridge"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/Yui100901/matrestra/internal/platform/tlsport"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/protocol/mqtt5"
)

func openBroker(ctx context.Context, c config.Config, rt access.Runtime, master []byte, opts ...brokerOptions) (func(context.Context), error) {
	service, err := brokerService(ctx, c, rt, master)
	if err != nil {
		return nil, err
	}
	for _, o := range opts {
		if o.routes != nil {
			o.routes.Get(api.Path("mqttStatus"), httpx.Get(service.Status))
			o.routes.Post(api.Path("mqttTest"), httpx.Post(service.Test))
			o.routes.Post(api.Path("mqttApply"), httpx.Post(service.Apply))
		}
		if o.checks != nil {
			o.checks["mqtt"] = func() []api.ModuleCheck {
				return []api.ModuleCheck{{Code: "broker_config", Ready: service.Configured()}}
			}
		}
	}
	return service.RunBridge, nil
}

func brokerService(ctx context.Context, c config.Config, rt access.Runtime, master []byte) (*mqttapp.Service, error) {
	root, ok := rt.Authority.(interface {
		IsInstallationRoot(context.Context, *sql.Tx, access.Subject) (bool, error)
	})
	if !ok {
		return nil, access.ErrDenied
	}
	key, err := rt.Bus.DB.Subkey(ctx, master, mqttapp.KeyPurpose)
	if err != nil {
		return nil, err
	}
	defer clear(key)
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
	if c.MQTTURL != "" {
		pass, err := tlsport.Secret(c, c.MQTTPasswordFile)
		cfg.Password = bytes.TrimSuffix(bytes.TrimSuffix(pass, []byte("\n")), []byte("\r"))
		if err != nil || !cfg.Valid() {
			clear(pass)
			return nil, invalid
		}
	}
	if err := ids.Detach(ctx, "mqtt", ""); err != nil {
		clear(cfg.Password)
		return nil, err
	}
	b := bridge.Bridge{
		Active: func(ctx context.Context) bool { return ids.StreamReady(ctx, "mqtt", "") },
		Detach: func(ctx context.Context) error { return ids.Detach(ctx, "mqtt", "") },
		Exchange: func(ctx context.Context, packet []byte, route mqtt5.Route, id string) (device.Response, error) {
			return ids.ExchangeStream(ctx, packet, effect, devices.Link{Channel: "mqtt", ID: id, Match: func(q device.Request) bool { return mqtt5.Lane(q) == route.Lane }})
		},
	}
	service, err := mqttapp.New(ctx, rt, key, mqttapp.Dependencies{Preset: cfg, Bridge: b, Root: root.IsInstallationRoot, Affected: ids.MQTTConnections})
	if err != nil {
		clear(cfg.Password)
	}
	return service, err
}
