//go:build iot || rooms || complete

package host

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestSceneRebindDistinctDevicesAcrossProjectEntries(t *testing.T) {
	h := roomDevices(t, nil)
	def := h.deviceType(t, sensorDefinition())
	role := api.SceneRole{Key: "lamp", TypeID: def.ID, Capability: def.Version, Count: 2, Fields: []string{"property.brightness"}}
	layout := h.layout(t, []api.SceneRole{role}, nil, nil)
	nodes := nodeService(h.roleLab)
	a := h.link(t, addNode(t, nodes, h.ctx, def, "甲灯"), role)
	b := h.link(t, addNode(t, nodes, h.ctx, def, "乙灯"), role)

	// A different entry is a valid project reference, but not a second lamp.
	link := h.area
	link.Target, link.TargetRevision, link.Fields, link.Entry = a.Target, a.TargetRevision, role.Fields, "panel"
	h.area.Revision = h.changeProject(t, link).Revision
	project := api.ProjectRef{ID: h.area.ProjectID}
	detail, err := h.service.Detail(h.ctx, project)
	if err != nil {
		t.Fatal(err)
	}
	alternate := a
	alternate.Entry = link.Entry
	for _, ref := range detail.References {
		if ref.Resource.ID == a.Target && ref.Entry == link.Entry {
			alternate.Reference = ref.ID
		}
	}
	if alternate.Reference == a.Reference || alternate.Reference == "" {
		t.Fatal("missing second reference to the same lamp")
	}

	original := h.room(t, layout, "甲室", a, b)
	checkStored := func(want api.SceneInstance) {
		t.Helper()
		catalog, err := h.ops.Catalog(h.ctx, project)
		if err != nil || !reflect.DeepEqual(catalog.Instances, []api.SceneInstance{want}) {
			t.Fatal("unexpected persisted instance at revision", want.Revision, err)
		}
		// Project removal consults the reference index independently of the catalog.
		for _, ref := range []api.SceneBinding{a, alternate, b} {
			unlink := api.ProjectChange{Action: "unlink", ProjectID: project.ID, Revision: h.area.Revision, Reference: ref.Reference}
			impact, err := h.service.Preview(h.ctx, unlink)
			if err != nil || impact.Blocked != slices.Contains(want.Bindings, ref) {
				t.Fatal("unexpected project dependency at revision", want.Revision, ref.Entry, err)
			}
		}
	}
	reject := func(in api.SceneApply, want error) {
		t.Helper()
		if impact, err := h.ops.Preview(h.ctx, in.Change); !errors.Is(err, want) || impact.Next.Instance != nil {
			t.Fatal("unexpected preview", err)
		}
		if ticket, err := h.ops.Review(h.ctx, api.SceneReview{Change: in.Change}); !errors.Is(err, want) || ticket.Token != "" {
			t.Fatal("unexpected review", err)
		}
		if result, err := h.ops.Apply(h.ctx, in); !errors.Is(err, want) || result.Instance != nil {
			t.Fatal("unexpected apply", err)
		}
	}

	swap := original
	swap.Bindings = []api.SceneBinding{alternate, b}
	want := swap
	want.Bindings = slices.Clone(swap.Bindings)
	want.Revision++
	impact, approved := h.inspect(t, api.SceneChange{Action: "bind", Instance: &swap})
	if !impact.Confirmation || !reflect.DeepEqual(impact.Next.Instance, &want) ||
		!slices.Equal(impact.Removed, []api.SceneBinding{a}) || !slices.Equal(impact.Added, []api.SceneBinding{alternate}) {
		t.Fatal("changing the entry must affect only the first lamp")
	}
	duplicate := original
	duplicate.Bindings = []api.SceneBinding{a, alternate}
	reject(api.SceneApply{Change: api.SceneChange{Action: "bind", Instance: &duplicate}, Token: approved.Token}, access.ErrInvalid)
	checkStored(original)

	other := swap
	other.Bindings = slices.Clone(swap.Bindings)
	other.Name = "另一草稿"
	_, stale := h.inspect(t, api.SceneChange{Action: "bind", Instance: &other})
	result, err := h.ops.Apply(h.ctx, approved)
	if err != nil || !reflect.DeepEqual(result.Instance, &want) {
		t.Fatal("approved entry change", err)
	}
	reject(stale, access.ErrConflict)
	checkStored(want)
}
