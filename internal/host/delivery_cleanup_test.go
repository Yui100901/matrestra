package host

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestArtifactCleanupSelection(t *testing.T) {
	h := newDelivery(t, "delivery.artifacts", "delivery.prune")
	h.svc.Graph = graphService(t, h.roleLab)
	me, err := h.s.Me(h.actor)
	if err != nil {
		t.Fatal(err)
	}
	project := h.set.ProjectID
	key := api.ArtifactRetentionScope{ProjectID: project}
	fresh := h.seedArtifact(t, me.Space.ID, 1)
	last := h.seedArtifact(t, me.Space.ID, 2)
	old := h.seedArtifact(t, me.Space.ID, 35)
	page := func() api.ArtifactCleanupPage {
		t.Helper()
		p, err := h.svc.CleanupPage(h.actor, api.ArtifactQuery{ProjectID: project})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := page()
	if p.Protected != 2 || p.More || len(p.Items) != 1 || p.Items[0].ID != old.ID || p.Items[0].Reason != "days" {
		t.Fatal("default policy", p)
	}
	current, err := h.svc.RetentionPolicy(h.actor, key)
	if err != nil || !current.Editable || current.Effective.MaxBuilds != 20 || current.Effective.MaxDays != 30 {
		t.Fatal(current, err)
	}
	q := api.ArtifactRetentionChange{ArtifactRetentionScope: key, Stamp: current.Stamp, Values: api.RetentionValues{MaxBuilds: 1, MaxDays: 30}}
	changed, err := h.svc.SaveRetentionPolicy(h.actor, q)
	if err != nil || changed.Values != q.Values || current.Stamp == changed.Stamp {
		t.Fatal(changed, err)
	}
	if _, err = h.svc.SaveRetentionPolicy(h.actor, q); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale", err)
	}
	p = page()
	if p.Protected != 1 || len(p.Items) != 2 || p.Items[0].Reason != "both" || p.Items[1].Reason != "count" || p.Items[1].ID != last.ID || p.Items[1].Rank != 2 {
		t.Fatal(p)
	}
	selectIDs := api.ArtifactSelection{ProjectID: project}
	for _, v := range p.Items {
		selectIDs.Items = append(selectIDs.Items, api.ArtifactCleanupItem{ID: v.ID, Digest: v.Digest})
	}
	bad := api.ArtifactSelection{ProjectID: project, Items: []api.ArtifactCleanupItem{selectIDs.Items[0], selectIDs.Items[0]}}
	if _, err = h.svc.ReviewCleanup(h.actor, bad); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("duplicate", err)
	}
	bad.Items[1].ID = fresh.ID
	if _, err = h.svc.ReviewCleanup(h.actor, bad); !errors.Is(err, access.ErrConflict) {
		t.Fatal("young", err)
	}
	review := func() api.ArtifactCleanupApply {
		t.Helper()
		ticket, err := h.svc.ReviewCleanup(h.actor, selectIDs)
		if err != nil {
			t.Fatal(err)
		}
		return api.ArtifactCleanupApply{Selection: selectIDs, Token: ticket.Token}
	}
	before := review()
	keep := func(on bool) {
		t.Helper()
		if err := h.svc.KeepArtifact(h.actor, api.ArtifactKeep{ArtifactRef: last, Keep: on}); err != nil {
			t.Fatal(err)
		}
	}
	keep(true)
	if err = h.svc.Cleanup(h.actor, before); !errors.Is(err, access.ErrConflict) {
		t.Fatal("late hold", err)
	}
	list, err := h.svc.Artifacts(h.actor, api.ArtifactQuery{ProjectID: project})
	if err != nil || len(list.Items) != 3 || !slices.Equal(list.Kept, []string{last.ID}) {
		t.Fatal("partial cleanup", list, err)
	}
	if _, err = h.svc.ReviewPrune(h.actor, api.ArtifactReview{Ref: last}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("single cleanup ignored hold", err)
	}
	if p = page(); len(p.Items) != 1 || p.Protected != 2 {
		t.Fatal("manual hold", p)
	}
	keep(false)
	if err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO delivery_holds(space_id,artifact_id,consumer) VALUES(?,?,'release-test')", me.Space.ID, last.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	keep(true)
	keep(false)
	if p = page(); len(p.Items) != 1 || p.Items[0].ID != old.ID {
		t.Fatal("cleared a different consumer", p)
	}
	if err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM delivery_holds WHERE space_id=? AND artifact_id=? AND consumer='release-test'", me.Space.ID, last.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	saved := review()
	reset, err := h.svc.SaveRetentionPolicy(h.actor, api.ArtifactRetentionChange{ArtifactRetentionScope: key, Stamp: changed.Stamp})
	if err != nil || reset.Effective != current.Effective {
		t.Fatal(reset, err)
	}
	if err = h.svc.Cleanup(h.actor, saved); !errors.Is(err, access.ErrConflict) {
		t.Fatal("later rule", err)
	}
	q.Stamp = reset.Stamp
	if _, err = h.svc.SaveRetentionPolicy(h.actor, q); err != nil {
		t.Fatal(err)
	}
	tampered := review()
	tampered.Selection.Items = slices.Clone(tampered.Selection.Items[:1])
	if err = h.svc.Cleanup(h.actor, tampered); err == nil {
		t.Fatal("changed selection accepted")
	}
	if err = h.svc.Cleanup(h.actor, review()); err != nil {
		t.Fatal(err)
	}
	if p = page(); len(p.Items) != 0 || p.Protected != 1 {
		t.Fatal("after cleanup", p)
	}
	list, err = h.svc.Artifacts(h.actor, api.ArtifactQuery{ProjectID: project})
	if err != nil || len(list.Items) != 1 || list.Items[0].ID != fresh.ID {
		t.Fatal("lost retained build", list, err)
	}
}

func TestArtifactServicePolicy(t *testing.T) {
	h := newTransfers(t, "test", "delivery.configure", "delivery.prune")
	h.svc.CheckEnvironment = projects.Environment
	id := h.target.ProjectID
	root := api.ArtifactRetentionScope{}
	read := func(a context.Context, key api.ArtifactRetentionScope) api.ArtifactRetentionPolicy {
		t.Helper()
		p, err := h.svc.RetentionPolicy(a, key)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	apply := func(a context.Context, v api.ArtifactRetentionPolicy, builds, days int64) (api.ArtifactRetentionPolicy, error) {
		t.Helper()
		return h.svc.SaveRetentionPolicy(a, api.ArtifactRetentionChange{ArtifactRetentionScope: v.ArtifactRetentionScope, Stamp: v.Stamp, Values: api.RetentionValues{MaxBuilds: builds, MaxDays: days}})
	}
	if _, err := h.svc.RetentionPolicy(h.actor, root); !errors.Is(err, access.ErrDenied) {
		t.Fatal("global defaults", err)
	}
	project := api.ArtifactRetentionScope{ProjectID: id}
	before := read(h.actor, project)
	if _, err := apply(h.admin, read(h.admin, root), 25, 90); err != nil {
		t.Fatal(err)
	}
	if _, err := apply(h.actor, before, 3, 3); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale inherited policy", err)
	}
	cur := read(h.actor, project)
	if cur.Inherited.MaxDays != 90 || cur.Effective.MaxBuilds != 25 {
		t.Fatal(cur)
	}
	for _, v := range []api.RetentionValues{{MaxBuilds: 1}, {MaxDays: 1}, {MaxBuilds: 1001, MaxDays: 1}, {MaxBuilds: 1, MaxDays: -1}} {
		if _, err := apply(h.actor, cur, v.MaxBuilds, v.MaxDays); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("invalid policy", v, err)
		}
	}
	if _, err := apply(h.actor, cur, 3, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.ApplyProductDefinition(h.actor, api.ProductDefinition{ProjectID: id, Product: api.BuildProduct{Name: "app", Kind: "file", Path: "app"}}); err != nil {
		t.Fatal(err)
	}
	service := project
	service.Service = "retained_app"
	if _, err := h.svc.ApplyProjectService(h.actor, api.ProjectServiceChange{ProjectService: api.ProjectService{ProjectID: id, Name: "service", Service: service.Service, Products: []string{"app"}}}); err != nil {
		t.Fatal(err)
	}
	if child, err := apply(h.actor, read(h.actor, service), 9, 45); err != nil || child.Inherited.MaxDays != 3 || child.Effective.MaxDays != 45 {
		t.Fatal(child, err)
	}
	env := service
	h.changeProject(t, api.ProjectChange{Action: "environment", Name: "demo", ProjectID: id, Revision: 1})
	detail, err := h.service.Detail(h.ctx, api.ProjectRef{ID: id})
	if err != nil || len(detail.Environments) != 1 {
		t.Fatal("environment", err)
	}
	env.Environment = detail.Environments[0].ID
	if child, err := apply(h.actor, read(h.actor, env), 12, 20); err != nil || child.Inherited.MaxDays != 45 || child.Effective.MaxDays != 20 {
		t.Fatal(child, err)
	}
	env.Environment = "unrelated"
	if _, err := h.svc.RetentionPolicy(h.actor, env); err == nil {
		t.Fatal("expected environment check")
	}
}

func TestArtifactRetentionDoesNotGrantPrune(t *testing.T) {
	h := newDelivery(t, "delivery.artifacts")
	key := api.ArtifactRetentionScope{ProjectID: h.set.ProjectID}
	p, err := h.svc.RetentionPolicy(h.actor, key)
	if err != nil || p.Editable {
		t.Fatal(p, err)
	}
	if _, err = h.svc.SaveRetentionPolicy(h.actor, api.ArtifactRetentionChange{ArtifactRetentionScope: key, Stamp: p.Stamp}); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
	if _, err = h.svc.CleanupPage(h.actor, api.ArtifactQuery{ProjectID: key.ProjectID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
	if err = h.svc.KeepArtifact(h.actor, api.ArtifactKeep{ArtifactRef: api.ArtifactRef{ProjectID: key.ProjectID, ID: "foreign"}, Keep: true}); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
}
