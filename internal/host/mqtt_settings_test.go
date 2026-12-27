//go:build iot || rooms || mqtt || complete

package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions"
	"github.com/Yui100901/matrestra/internal/modules/mqtt"
	mqttapp "github.com/Yui100901/matrestra/internal/modules/mqtt/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func runMQTTSettings(t *testing.T, s *mqttapp.Service) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); s.RunBridge(ctx) }()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			t.Fatal("broker controller did not stop")
		}
	}
	t.Cleanup(stop)
	return stop
}

func waitMQTTState(t *testing.T, s *mqttapp.Service, actor context.Context, state string) api.MQTTStatus {
	t.Helper()
	timeout := time.After(15 * time.Second)
	for {
		v, err := s.Status(actor)
		if err != nil {
			t.Fatal(err)
		}
		if v.State == state {
			return v
		}
		select {
		case <-timeout:
			t.Fatalf("MQTT state %s, expected %s", v.State, state)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func TestMQTTConsoleHandover(t *testing.T) {
	first, second := new(brokerLab), new(brokerLab)
	var service *mqttapp.Service
	var root context.Context
	h := transportFixture(t, mqtt.Bundle, func(t *testing.T, h *roleLab, admission api.DeviceResult) (terminal.Transport, func()) {
		first.listen(t, admission)
		second.listen(t, admission)
		if err := h.s.InstallRoot(t.Context(), testSecret, true); err != nil {
			t.Fatal(err)
		}
		root = mustLogin(t, h.s, "east", "root", testSecret)
		var err error
		service, err = brokerService(t.Context(), first.cfg, h.runtime(), h.key)
		if err != nil {
			t.Fatal(err)
		}
		stop := runMQTTSettings(t, service)
		first.wait(t)
		first.first = first.dial(t, false)
		return first.first.Exchange, stop
	}, actions.Bundle)
	ctx := t.Context()
	v := waitMQTTState(t, service, root, "connected")
	if !v.CanManage || v.Affected != 1 || v.Current.Source != "host" || v.Current.URL != first.cfg.MQTTURL || v.ReceivedAt == 0 {
		t.Fatal("missing active endpoint or session impact", v)
	}
	_, ordinary, _ := h.operator(t, "mqttManager", "mqtt.read", "mqtt.manage")
	if _, err := service.Status(h.viewer); !errors.Is(err, access.ErrDenied) {
		t.Fatal("viewer read broker", err)
	}
	if m, err := service.Status(ordinary); err != nil || m.CanManage || m.Current.URL != "" || m.Affected != 0 || m.ReceivedAt != 0 {
		t.Fatal("ordinary role exposed installation settings", m, err)
	}
	if _, err := service.Test(ordinary, api.MQTTChange{Action: "disable"}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("space role changed installation", err)
	}

	ca, err := os.ReadFile(second.cfg.MQTTCA)
	if err != nil {
		t.Fatal(err)
	}
	input := api.MQTTChange{Action: "replace", URL: second.cfg.MQTTURL, Username: second.cfg.MQTTUser, Password: second.acl.serverPass, CA: string(ca)}
	bad := input
	bad.CA = ""
	if test, err := service.Test(root, bad); err != nil || test.Trial != "certificate" || test.Token != "" {
		t.Fatal("untrusted CA", test.Trial, err)
	}
	bad = input
	bad.Password = "incorrect"
	if test, err := service.Test(root, bad); err != nil || test.Trial != "authentication" || test.Token != "" {
		t.Fatal("bad password", test.Trial, err)
	}
	if err := h.client.Renew(ctx); err != nil {
		t.Fatal("failed probe disconnected active device", err)
	}
	_, actor, _ := h.operator(t, "controller", "actions.read", "actions.run")
	op := submitAction(t, controls(t, h.roleLab), actor, dim(h.node))
	poll(t, h, op.ID)
	test, err := service.Test(root, input)
	if err != nil || test.Trial != "verified" || test.Token == "" || test.Affected != 1 || test.Candidate == nil || test.Candidate.PasswordRef == "" {
		t.Fatal("successful probe", test.Trial, err)
	}
	if b, _ := json.Marshal(test); bytes.Contains(b, []byte(input.Password)) || bytes.Contains(b, []byte("BEGIN CERTIFICATE")) {
		t.Fatal("probe echoed credential material")
	}
	change := api.MQTTChange{Token: test.Token}
	if _, err := service.Apply(ordinary, change); !errors.Is(err, access.ErrDenied) {
		t.Fatal("cross-actor apply", err)
	}
	v, err = service.Apply(root, change)
	if err != nil || v.Current.Source != "console" || v.Revision != 1 || v.Previous == nil || v.Previous.Source != "host" || v.Current.PasswordRef != test.Candidate.PasswordRef {
		t.Fatal("activation", v, err)
	}
	if _, err := service.Apply(root, change); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale activation", err)
	}
	waitMQTTState(t, service, root, "connected")
	h.redirect(second.dial(t, false).Exchange)
	if err := h.client.Connect(ctx); err != nil {
		t.Fatal("connect to new broker", err)
	}
	poll(t, h, "")
	if result, err := h.client.QueryAction(ctx, op.ID); err != nil || result.State != "sent" {
		t.Fatal("switch replayed a command", result, err)
	}
	first.acl.waitCommands(t, 1)
	second.acl.waitCommands(t, 1)
	var raw []byte
	if err := h.db.Read().QueryRowContext(ctx, "SELECT current_value FROM mqtt_broker_settings WHERE singleton=1").Scan(&raw); err != nil || bytes.Contains(raw, []byte(input.Password)) {
		t.Fatal("stored unsealed settings", err)
	}
	h.stop()
	restored, err := brokerService(ctx, first.cfg, h.runtime(), h.key)
	if err != nil {
		t.Fatal(err)
	}
	stop := runMQTTSettings(t, restored)
	again := waitMQTTState(t, restored, root, "connected")
	if again.Current.URL != input.URL || again.Current.PasswordRef != v.Current.PasswordRef {
		t.Fatal("restart lost console override")
	}
	rollback, err := restored.Test(root, api.MQTTChange{Revision: 1, Action: "rollback"})
	if err != nil || rollback.Trial != "verified" {
		t.Fatal("rollback probe", rollback.Trial, err)
	}
	if changed, err := restored.Apply(root, api.MQTTChange{Revision: 1, Token: rollback.Token}); err != nil || changed.Current.Source != "host" || changed.Revision != 2 {
		t.Fatal("rollback", err)
	}
	waitMQTTState(t, restored, root, "connected")
	h.redirect(first.dial(t, false).Exchange)
	if err := h.client.Connect(ctx); err != nil {
		t.Fatal("reconnect after rollback", err)
	}
	poll(t, h, "")
	first.acl.waitCommands(t, 2)
	disabled, err := restored.Test(root, api.MQTTChange{Revision: 2, Action: "disable"})
	if err != nil || disabled.Token == "" {
		t.Fatal("disable preview", err)
	}
	if changed, err := restored.Apply(root, api.MQTTChange{Revision: 2, Token: disabled.Token}); err != nil || changed.State != "disabled" || restored.Configured() {
		t.Fatal("disable", err)
	}
	stop()
	blank, err := brokerService(ctx, config.Config{}, h.runtime(), h.key)
	if err != nil || blank.Configured() {
		t.Fatal("disabled override restored provider", err)
	}
}
