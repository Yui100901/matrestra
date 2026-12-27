package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestGraphProjectDirectory(t *testing.T) {
	h := newProjectLab(t, engine.Bundle)
	project := h.workspace(t, "交付")
	_, editor, _ := h.operator(t, "editor", "engine.create", "engine.edit", "engine.read", "projects.read", "projects.manage")
	_, viewer, _ := h.operator(t, "viewer", "engine.create", "engine.read", "projects.read")
	_, other, _ := h.operator(t, "other", "engine.create", "engine.read")
	g := graphService(t, h.roleLab)
	in := api.SaveGraph{Name: "构建服务", Draft: graphExample(), ProjectID: project.ProjectID}
	if _, err := g.Save(editor, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("missing project adapter", err)
	}
	g.CheckProject = h.service.CheckGraphProject
	if _, err := g.Save(viewer, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read-only project", err)
	}
	v, err := g.Save(editor, in)
	if err != nil || v.ProjectID != in.ProjectID {
		t.Fatal("create", err)
	}
	in.ID, in.Revision = v.ID, v.Revision
	if _, err = g.Save(editor, in); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("refuse reparenting", err)
	}
	in.ProjectID = ""
	if _, err = g.Save(editor, in); err != nil {
		t.Fatal("legacy edit", err)
	}
	account, err := h.s.Me(editor)
	if err != nil {
		t.Fatal(err)
	}
	err = h.db.Write(editor, func(ctx context.Context, tx *sql.Tx) error {
		if err := g.CheckProjectScope(ctx, tx, account.Space.ID, v.ID, "unrelated"); !errors.Is(err, access.ErrDenied) {
			t.Error("cross-project delivery accepted", err)
		}
		return g.CheckProjectScope(ctx, tx, account.Space.ID, v.ID, project.ProjectID)
	})
	if err != nil {
		t.Fatal("same project", err)
	}
	for _, c := range []struct {
		visible bool
		want    string
	}{{true, project.ProjectID}, {false, ""}} {
		ctx := other
		if c.visible {
			ctx = viewer
		}
		list, err := g.List(ctx)
		if err != nil || len(list) != 1 || list[0].ProjectID != c.want {
			t.Fatal("list", err)
		}
		d, err := g.Detail(ctx, api.GraphRef{ID: v.ID})
		if err != nil || d.ProjectID != c.want {
			t.Fatal("detail", err)
		}
	}
}
