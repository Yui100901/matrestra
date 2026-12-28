package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestPinnedSetEnvironment(t *testing.T) {
	machine := api.ProjectUse{ProjectID: "project", Environment: "prod"}
	var actor access.Subject
	actor.Member = "operator"
	ctx := context.Background()
	ref := api.SettingRef{ID: "link", Version: 1}
	setting := api.Setting{
		SettingRef: ref, SettingScope: api.SettingScope{ProjectID: machine.ProjectID, SetID: "canary"},
		Name: "APP_CHANNEL", Kind: "text", Value: "trial-version",
	}
	base := []api.Setting{
		{Name: "APP_CHANNEL", Value: "prod", SettingRef: api.SettingRef{ID: "channel", Version: 4}},
		{Name: "APP_PORT", Value: "8080", SettingRef: api.SettingRef{ID: "port", Version: 3}},
	}
	pins := pinnedVariables([]api.GraphPort{{Name: "unbound"}, {Name: "APP_CHANNEL", Setting: &ref}})
	var failure error
	s := &Service{
		Variables: func(_ context.Context, _ *sql.Tx, a access.Subject, scope api.SettingScope) ([]api.Setting, error) {
			if a != actor || scope != (api.SettingScope{ProjectID: "project", Environment: "prod"}) {
				t.Fatal("incorrect scope")
			}
			return base, nil
		},
		ResolveSetting: func(_ context.Context, _ *sql.Tx, a access.Subject, id api.SettingRef) (api.Setting, error) {
			if id != ref || a != actor {
				t.Fatal("incorrect pin")
			}
			return setting, failure
		},
	}
	resolve := func(wantErr error) environment {
		t.Helper()
		env, err := s.environment(ctx, nil, actor, machine, pins...)
		if !errors.Is(err, wantErr) {
			t.Fatalf("got %v, want %v", err, wantErr)
		}
		return env
	}
	env := resolve(nil)
	expected := map[string]string{"APP_CHANNEL": "trial-version", "APP_PORT": "8080"}
	body, _ := domain.EnvironmentFile(expected)
	if !maps.Equal(env.values, expected) || env.stamp.Content != domain.EnvironmentDigest([]byte(body)) {
		t.Fatal("set did not override machine variable")
	}
	data, err := json.Marshal(deployment{Pins: pins, Variables: env.stamp})
	if err != nil || strings.Contains(string(data), "trial-version") || !strings.Contains(string(data), ref.ID) {
		t.Fatal("durable plan contains values or lost pins")
	}
	if env.stamp != resolve(nil).stamp {
		t.Fatal("stamp drift")
	}
	pins[0].Name = "OTHER"
	if env := resolve(nil); env.values["APP_CHANNEL"] != "prod" || len(env.values) != 2 {
		t.Fatal("renamed parameter injected")
	}
	pins[0].Name = setting.Name
	setting.SetID = ""
	if env := resolve(nil); env.values["APP_CHANNEL"] != "prod" {
		t.Fatal("plain parameter injected")
	}
	setting.SetID = "canary"
	base = nil
	if env := resolve(nil); env.values["APP_CHANNEL"] != "trial-version" || len(env.values) != 1 {
		t.Fatal("set requires base variables")
	}
	failure = access.ErrDenied
	resolve(access.ErrDenied)
	failure = nil
	setting.ProjectID = "unrelated"
	resolve(access.ErrDenied)
	setting.ProjectID = machine.ProjectID
	setting.Version++
	resolve(access.ErrConflict)
	setting.Version--
	setting.Name = "PATH"
	pins[0].Name = setting.Name
	resolve(access.ErrInvalid)
	s.ResolveSetting = nil
	resolve(access.ErrDenied)
}
