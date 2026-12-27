package host

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (f *dockerFixture) PreviewLaunch(_ context.Context, t engine.Target, v engine.Launch) (string, error) {
	if t.Name != "orders" || len(v.Environment) != 1 || v.Environment[0] != "REGION=west-2" {
		return "", access.ErrDenied
	}
	return "preview", nil
}
func (f *dockerFixture) Launch(ctx context.Context, t engine.Target, v engine.Launch, stamp string, lookup bool) (string, error) {
	expected, err := f.PreviewLaunch(ctx, t, v)
	if err != nil || stamp != expected {
		return "", access.ErrDenied
	}
	return strings.Repeat("c", 64), nil
}

func TestContainerLaunchAndScopedStart(t *testing.T) {
	h := newContainerLab(t, "test")
	s := h.service
	request := api.ContainerPreview{Kind: "create", Name: "orders", Reason: "start service", Target: h.source,
		Image: fixtureImage().Pin("linux/amd64").ID, Create: &api.ContainerCreate{Start: true, Ports: []string{"8080:80/tcp"}, Environment: []string{"REGION=west-2"}}}
	if _, err := s.Preview(h.actor, request); err == nil {
		t.Fatal("start without control")
	}
	request.Create.Start = false
	op, err := s.Preview(h.actor, request)
	if err != nil {
		t.Fatal("preview", err)
	}
	data, _ := json.Marshal(op)
	if bytes.Contains(data, []byte("west-2")) || !bytes.Contains(data, []byte("REGION")) {
		t.Fatal("preview must only return keys")
	}
	var raw []byte
	if err = h.db.Read().QueryRowContext(h.actor, "SELECT snapshot FROM containers_operations WHERE id=?", op.ID).Scan(&raw); err != nil || bytes.Contains(raw, []byte("west-2")) {
		t.Fatal("plaintext in snapshot", err)
	}
	h.apply(t, op, h.actor, "execute")
	h.worker.Cycle(t.Context())
	if done := h.get(t, op.ID); done.State != "success" || done.AfterState != "created" {
		t.Fatal("create", done.State, done.Outcome)
	}

	grant := h.bind(t, h.user, h.create(t, "control grant", "containers.read", "containers.control"), domain.Whole)
	request.Create.Start = true
	op, err = s.Preview(h.actor, request)
	if err != nil {
		t.Fatal("launch preview", err)
	}
	h.apply(t, op, h.actor, "execute")
	if err = h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	h.worker.Cycle(t.Context())
	if done := h.get(t, op.ID); done.State != "failed" || done.Outcome != "stale_or_denied" {
		t.Fatal("withdrawn start still allowed", done.State, done.Outcome)
	}
}
