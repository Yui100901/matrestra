package host

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func settingEditor(t *testing.T, h *projectLab, extra ...string) (context.Context, api.Binding) {
	t.Helper()
	_, ctx, b := h.operator(t, "maintainer", append([]string{"projects.defaults", "projects.defaults_edit", "projects.read", "projects.settings", "projects.settings_edit"}, extra...)...)
	return ctx, b
}

func publishSetting(t *testing.T, h *projectLab, ctx context.Context, c api.SettingChange) api.Setting {
	t.Helper()
	v, err := h.service.PreviewSetting(ctx, c)
	if err != nil {
		t.Fatal(c.Name, "preview", err)
	}
	ticket, err := h.service.ReviewSetting(ctx, api.SettingReview{Change: c, Stamp: v.Stamp, Proof: operatorProof()})
	if err != nil {
		t.Fatal(c.Name, "review", err)
	}
	saved, err := h.service.ApplySetting(ctx, api.SettingApply{Change: c, Token: ticket.Token})
	if err != nil || saved.Version != v.Version || saved.Value != v.Value {
		t.Fatal(c.Name, "apply", err)
	}
	return saved
}

func TestProjectSettingsInheritanceAndImpact(t *testing.T) {
	h := newProjectLab(t)
	editor, _ := settingEditor(t, h)
	p := h.workspace(t, "北楼")
	h.changeProject(t, api.ProjectChange{Action: "environment", Name: "生产", ProjectID: p.ProjectID, Revision: p.Revision})
	detail, err := h.service.Detail(h.ctx, api.ProjectRef{ID: p.ProjectID})
	if err != nil || len(detail.Environments) != 2 {
		t.Fatal(err)
	}
	project := api.SettingScope{ProjectID: p.ProjectID}
	qa := api.SettingScope{ProjectID: p.ProjectID, Environment: p.Environment}
	prod := qa
	for _, env := range detail.Environments {
		if env.Name == "生产" {
			prod.Environment = env.ID
		}
	}
	if prod == qa {
		t.Fatal("missing environment")
	}
	c := api.SettingChange{Name: "timeout", Kind: "number", Value: "30", Change: "空间超时"}
	impact, err := h.service.PreviewSetting(editor, c)
	if err != nil || len(impact.Inheriting) != 3 || impact.Before != nil {
		t.Fatal(impact, err)
	}
	global := publishSetting(t, h, editor, c)
	if _, err := h.service.ApplySetting(editor, api.SettingApply{Change: c}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("submitted twice", err)
	}
	c.SettingScope, c.Base, c.Value, c.Change = project, global.SettingRef, "20", "项目超时"
	impact, err = h.service.PreviewSetting(editor, c)
	if err != nil || len(impact.Inheriting) != 2 || impact.Before == nil || impact.Before.ID != global.ID {
		t.Fatal(impact, err)
	}
	parent := publishSetting(t, h, editor, c)
	c.SettingScope, c.Base, c.Value, c.Change = qa, parent.SettingRef, "5", "测试更短"
	special := publishSetting(t, h, editor, c)
	for scope, expected := range map[api.SettingScope]api.Setting{{}: global, project: parent, qa: special, prod: parent} {
		page, err := h.service.Settings(editor, scope)
		if err != nil || !page.Editable || len(page.Values) != 1 || page.Values[0] != expected {
			t.Fatal("resolution", page, expected, err)
		}
	}
	c.SettingScope, c.Base, c.Value = project, parent.SettingRef, "25"
	impact, err = h.service.PreviewSetting(editor, c)
	if err != nil || len(impact.Inheriting) != 1 {
		t.Fatal("overridden environment", impact, err)
	}
	if _, err = h.service.ReviewSetting(editor, api.SettingReview{Change: c, Stamp: "stale", Proof: operatorProof()}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stamp", err)
	}
	ticket, err := h.service.ReviewSetting(editor, api.SettingReview{Change: c, Stamp: impact.Stamp, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	other := c
	other.SettingScope, other.Value = prod, "18"
	publishSetting(t, h, editor, other)
	if _, err = h.service.ApplySetting(editor, api.SettingApply{Change: c, Token: ticket.Token}); err == nil {
		t.Fatal("impact changed during review")
	}
	v := publishSetting(t, h, editor, c)
	history, err := h.service.SettingHistory(editor, v.SettingRef)
	if err != nil || len(history.Versions) != 2 || history.Versions[1] != parent || history.Versions[0].Version != 2 {
		t.Fatal(history, err)
	}
	m, viewer := h.account(t, "onlynorth")
	h.bind(t, m, h.create(t, "查看北楼配置", "projects.read", "projects.settings"), contract.Scope(project.ProjectID))
	if page, err := h.service.Settings(viewer, prod); err != nil || page.Editable || len(page.Values) != 1 || page.Values[0].Value != "18" {
		t.Fatal("viewer", page, err)
	}
	if _, err := h.service.PreviewSetting(viewer, c); !errors.Is(err, access.ErrDenied) {
		t.Fatal("write", err)
	}
	if _, err := h.service.SettingHistory(viewer, global.SettingRef); !errors.Is(err, access.ErrDenied) {
		t.Fatal("global", err)
	}
	pins, err := h.service.SettingPins(viewer, api.SettingPinQuery{Refs: []api.SettingRef{
		global.SettingRef, parent.SettingRef, special.SettingRef, {ID: parent.ID, Version: 999}, parent.SettingRef,
	}})
	if err != nil || len(pins.Items) != 2 {
		t.Fatal("pins", pins, err)
	}
	if x := pins.Items[0]; x.SettingRef != parent.SettingRef || x.ProjectName != "北楼" || x.EnvironmentName != "" || x.Value != "20" || x.LatestVersion != 2 || x.LatestValue != "25" {
		t.Fatal("parent pin", x)
	}
	if x := pins.Items[1]; x.SettingRef != special.SettingRef || x.EnvironmentName == "" || x.Value != "5" || x.LatestValue != "5" {
		t.Fatal("environment pin", x)
	}
	if _, err := h.service.SettingPins(editor, api.SettingPinQuery{Refs: make([]api.SettingRef, 33)}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("unbounded pins", err)
	}
	foreign := h.workspace(t, "南楼")
	if _, err := h.service.Settings(viewer, api.SettingScope{ProjectID: foreign.ProjectID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("other project", err)
	}
	if _, err := h.service.Settings(editor, api.SettingScope{ProjectID: foreign.ProjectID, Environment: qa.Environment}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("foreign env", err)
	}
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		if _, err := h.service.ResolveSetting(ctx, tx, access.Subject{Space: "foreign"}, v.SettingRef); !errors.Is(err, access.ErrDenied) {
			return errors.New("cross space")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var events int
	if err := h.db.Read().QueryRow("SELECT count(*) FROM audit_records WHERE action='projects.setting_publish' AND outcome='ok'").Scan(&events); err != nil || events != 5 {
		t.Fatal("audit", events, err)
	}
}

func TestProjectSettingsPinnedAliases(t *testing.T) {
	h := newProjectLab(t)
	actor, _ := settingEditor(t, h)
	base := api.SettingChange{Name: "period", Value: "0", Kind: "number", Change: "初始周期"}
	v1 := publishSetting(t, h, actor, base)
	alias := api.SettingChange{Name: "sampling", Source: &v1.SettingRef, Kind: "number", Change: "引用周期"}
	child := publishSetting(t, h, actor, alias)
	cycle := base
	cycle.Value, cycle.Source, cycle.Base = "", &child.SettingRef, v1.SettingRef
	if _, err := h.service.PreviewSetting(actor, cycle); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("cycle", err)
	}
	mismatch := alias
	mismatch.Name = "bad_type"
	mismatch.Kind = "boolean"
	if _, err := h.service.PreviewSetting(actor, mismatch); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("type", err)
	}
	hidden := alias
	hidden.Name = "cross_layer"
	hidden.ProjectID = h.workspace(t, "项目").ProjectID
	if _, err := h.service.PreviewSetting(actor, hidden); !errors.Is(err, access.ErrDenied) {
		t.Fatal("cross boundary", err)
	}
	base.Base, base.Value = v1.SettingRef, "10"
	change, err := h.service.PreviewSetting(actor, base)
	if err != nil || len(change.Users) != 1 || change.Users[0].ID != child.ID || change.Users[0].Pinned != 1 {
		t.Fatal(change, err)
	}
	publishSetting(t, h, actor, base)
	publishSetting(t, h, actor, api.SettingChange{Name: "enabled", Kind: "boolean", Value: "false", Change: "初始关闭"})
	page, err := h.service.Settings(actor, api.SettingScope{})
	if err != nil || !slices.ContainsFunc(page.Values, func(v api.Setting) bool {
		return v.ID == child.ID && v.Value == "0" && v.Source != nil && *v.Source == v1.SettingRef
	}) {
		t.Fatal("drift", page, err)
	}
	alias.Name = "stale"
	if _, err := h.service.PreviewSetting(actor, alias); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale ref", err)
	}
	for _, bad := range []api.SettingChange{
		{Name: "plain", Kind: "text", Value: "password=test", Change: "新增"},
		{Name: "daemon_token", Kind: "text", Value: "test", Change: "新增"},
		{Name: "bad", Kind: "text", Value: "${sampling}", Change: "新增"},
		{Name: "bad", Kind: "number", Value: "NaN", Change: "新增"},
		{Name: "bad", Kind: "boolean", Value: "1", Change: "新增"},
		{Name: "bad", Kind: "credential", Value: "test", Change: "新增"},
	} {
		if _, err := h.service.PreviewSetting(actor, bad); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("accepted invalid value", err)
		}
	}
}
