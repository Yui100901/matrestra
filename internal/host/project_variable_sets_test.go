package host

import (
	"context"
	"database/sql"
	"errors"
	"github.com/Yui100901/matrestra/api"
	projectapp "github.com/Yui100901/matrestra/internal/modules/projects/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"testing"
)

func TestProjectVariableSets(t *testing.T) {
	h := newProjectLab(t)
	actor, _ := settingEditor(t, h)
	_, reader, _ := h.operator(t, "reader", "projects.read", "projects.settings")
	_, other, _ := h.operator(t, "other", "projects.read")
	p := h.workspace(t, "网站")
	b := h.workspace(t, "其他")
	ref := api.ProjectRef{ID: p.ProjectID}
	input := api.VariableSetChange{Action: "create", ProjectID: p.ProjectID, Name: "演练", Description: "发布演练参数"}
	if _, err := h.service.ChangeVariableSet(reader, input); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reader wrote collection", err)
	}
	if _, err := h.service.VariableSets(other, ref); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read set metadata without permission", err)
	}
	set, err := h.service.ChangeVariableSet(actor, input)
	if err != nil || set.ID == "" || set.Revision != 1 {
		t.Fatal(set, err)
	}
	if _, err = h.service.ChangeVariableSet(actor, input); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate", err)
	}
	scope := api.SettingScope{SetID: set.ID, ProjectID: p.ProjectID}
	for _, bad := range []api.SettingScope{{SetID: set.ID}, {ProjectID: b.ProjectID, SetID: set.ID}, {ProjectID: p.ProjectID, SetID: set.ID, Environment: p.Environment}, {ProjectID: p.ProjectID, Environment: "set:" + set.ID}} {
		if _, err := h.service.Settings(actor, bad); err == nil {
			t.Fatal("ambiguous scope", bad)
		}
	}
	local := api.SettingScope{ProjectID: p.ProjectID}
	parent := publishSetting(t, h, actor, api.SettingChange{SettingScope: local, Name: "APP_NAME", Kind: "text", Value: "stable", Change: "project"})
	active := api.SettingScope{ProjectID: p.ProjectID, Environment: p.Environment}
	publishSetting(t, h, actor, api.SettingChange{SettingScope: active, Name: "APP_NAME", Kind: "text", Value: "staging", Change: "environment", Base: parent.SettingRef})
	initial, err := h.service.Settings(actor, scope)
	if err != nil || initial.Set == nil || *initial.Set != set || !initial.Editable || len(initial.Values) != 1 || initial.Values[0].Value != "stable" {
		t.Fatal(initial, err)
	}
	batch := api.VariableBatch{SettingScope: scope, Change: "导入文件", Items: []api.VariableEdit{
		{Name: "APP_NAME", Kind: "text", Value: "canary", Base: parent.SettingRef},
		{Name: "APP_CHANNEL", Kind: "text", Value: "预发布"},
	}}
	plan, err := h.service.PreviewVariables(actor, batch)
	if err != nil || len(plan.Impacts) != 2 || plan.Impacts[0].SetRevision != 1 {
		t.Fatal(plan, err)
	}
	ticket, err := h.service.ReviewVariables(actor, api.VariableReview{Batch: batch, Stamp: plan.Stamp})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.service.ApplyVariables(actor, api.VariableApply{Batch: batch, Token: ticket.Token}); err != nil {
		t.Fatal(err)
	}
	sets, err := h.service.VariableSets(reader, ref)
	if err != nil || sets.Editable || len(sets.Items) != 1 || sets.Items[0].Count != 2 || sets.Items[0].Revision != 2 {
		t.Fatal(sets, err)
	}
	view, err := h.service.Settings(actor, scope)
	if err != nil || len(view.Values) != 2 || view.Values[1].Value != "canary" || view.Values[1].SetID != set.ID || view.Values[1].Environment != "" {
		t.Fatal(view, err)
	}
	first := view.Values[1]
	proposal := api.SettingChange{SettingScope: scope, Name: first.Name, Kind: first.Kind, Value: "next", Change: "next", Base: first.SettingRef}
	preview, err := h.service.PreviewSetting(actor, proposal)
	if err != nil {
		t.Fatal(err)
	}
	change := api.VariableSetChange{Action: "edit", ProjectID: p.ProjectID, ID: set.ID, Name: "分批发布", Revision: 2}
	set, err = h.service.ChangeVariableSet(actor, change)
	if err != nil || set.Revision != 3 {
		t.Fatal(set, err)
	}
	if _, err := h.service.ReviewSetting(actor, api.SettingReview{Change: proposal, Stamp: preview.Stamp}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale set", err)
	}
	publishSetting(t, h, actor, proposal)
	archive := api.VariableSetChange{Action: "archive", ID: set.ID, ProjectID: p.ProjectID, Revision: 3}
	if _, err = h.service.ChangeVariableSet(actor, archive); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale archive", err)
	}
	archive.Revision++
	archived, err := h.service.ChangeVariableSet(actor, archive)
	if err != nil || !archived.Archived {
		t.Fatal(archived, err)
	}
	view, err = h.service.Settings(actor, scope)
	if err != nil || view.Editable || view.Set == nil || !view.Set.Archived {
		t.Fatal(view, err)
	}
	if _, err = h.service.PreviewSetting(actor, proposal); !errors.Is(err, access.ErrDenied) {
		t.Fatal("edit archived set", err)
	}
	pins, err := h.service.SettingPins(reader, api.SettingPinQuery{Refs: []api.SettingRef{first.SettingRef}})
	if err != nil || len(pins.Items) != 1 || pins.Items[0].Value != "canary" || pins.Items[0].LatestValue != "next" || pins.Items[0].EnvironmentName != "变量集合 · 分批发布" {
		t.Fatal(pins, err)
	}
	me, err := h.s.Me(actor)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.db.View(actor, func(ctx context.Context, tx *sql.Tx) error {
		subject := access.Subject{Space: me.Space.ID, Member: me.Member.ID}
		if _, err := h.service.DeliveryVariables(ctx, tx, subject, scope); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("mistook set for environment", err)
		}
		if err := projectapp.Environment(ctx, tx, me.Space.ID, p.ProjectID, set.ID); err == nil {
			t.Fatal("set accepted as deployment environment")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if env, err := h.service.Settings(actor, active); err != nil || len(env.Values) != 1 || env.Values[0].Value != "staging" {
		t.Fatal(env, err)
	}
	archive.Action, archive.Revision = "restore", archived.Revision
	if row, err := h.service.ChangeVariableSet(actor, archive); err != nil || row.Archived || row.Revision != 6 {
		t.Fatal(row, err)
	}
}
