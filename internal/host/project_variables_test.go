package host

import (
	"errors"
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"testing"
)

func TestVariableBatchAndInheritedFallback(t *testing.T) {
	h := newProjectLab(t)
	actor, _ := settingEditor(t, h)
	p := h.workspace(t, "网站")
	global := publishSetting(t, h, actor, api.SettingChange{Name: "NODE_ENV", Kind: "text", Value: "production", Change: "全局"})
	scope := api.SettingScope{ProjectID: p.ProjectID, Environment: p.Environment}
	publish := func(in api.VariableBatch) api.VariablePreview {
		t.Helper()
		preview, err := h.service.PreviewVariables(actor, in)
		if err != nil {
			t.Fatal(err)
		}
		review, err := h.service.ReviewVariables(actor, api.VariableReview{Batch: in, Stamp: preview.Stamp})
		if err != nil {
			t.Fatal(err)
		}
		apply := api.VariableApply{Batch: in, Token: review.Token}
		if ok, err := h.service.ApplyVariables(actor, apply); err != nil || !ok.OK {
			t.Fatal(ok, err)
		}
		if _, err := h.service.ApplyVariables(actor, apply); err == nil {
			t.Fatal("ticket replay")
		}
		return preview
	}
	batch := api.VariableBatch{SettingScope: scope, Change: "导入文件", Items: []api.VariableEdit{
		{Name: "NODE_ENV", Kind: "text", Value: "staging", Base: global.SettingRef},
		{Name: "APP_LABEL", Kind: "text", Value: "Many\nlines"},
		{Name: "EMPTY", Kind: "text", Value: ""},
	}}
	for _, name := range []string{"PATH", "LD_PRELOAD", "NODE_OPTIONS", "MATRESTRA_PARAM_count", "BASH_ENV", "SECRET", "API_TOKEN", "APP_LABEL"} {
		bad := batch
		bad.Items = append(bad.Items, api.VariableEdit{Name: name, Kind: "text", Value: "val"})
		if _, err := h.service.PreviewVariables(actor, bad); !errors.Is(err, access.ErrInvalid) {
			t.Fatal(name, err)
		}
	}
	publish(batch)
	view, err := h.service.Settings(actor, scope)
	if err != nil || len(view.Values) != 3 || view.Values[0].Value != "Many\nlines" || view.Values[1].Value != "" || view.Values[2].Value != "staging" {
		t.Fatal(view, err)
	}
	local := view.Values[2]
	drop := api.VariableBatch{SettingScope: scope, Change: "恢复继承", Items: []api.VariableEdit{{Name: local.Name, Base: local.SettingRef, Kind: local.Kind, Remove: true}}}
	if v := publish(drop); v.Impacts[0].Fallback == nil || *v.Impacts[0].Fallback != global {
		t.Fatal(v)
	}
	view, err = h.service.Settings(actor, scope)
	if err != nil || view.Values[2] != global {
		t.Fatal(view, err)
	}
	if _, err := h.service.SettingHistory(actor, local.SettingRef); err != nil {
		t.Fatal("removed pin", err)
	}
	batch.Items = batch.Items[:1]
	publish(batch)
	view, err = h.service.Settings(actor, scope)
	if err != nil || view.Values[2].Version != 2 || view.Values[2].ID != local.ID {
		t.Fatal(view, err)
	}
}
