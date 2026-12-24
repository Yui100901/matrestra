package host

import (
	"context"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai"
	"github.com/Yui100901/matrestra/internal/modules/ai/agent"
	assistant "github.com/Yui100901/matrestra/internal/modules/ai/app"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol"
)

type checkedAgent struct {
	count  int
	during func()
}

func (d *checkedAgent) Available() error { return nil }
func (d *checkedAgent) Probe(context.Context) error {
	d.count++
	if d.during != nil {
		d.during()
	}
	return nil
}
func (d *checkedAgent) Run(context.Context, agent.Input, agent.Model) (agent.Result, error) {
	panic("unexpected model")
}

func TestAssistantModuleGate(t *testing.T) {
	h := featureFixture(t, vault.Bundle, ai.Bundle)
	_, user, _ := h.operator(t, "operator", "ai.use")
	driver := &checkedAgent{}
	s := &assistant.Service{Runtime: h.runtime(), Driver: driver}
	check := api.AssistantCheck{Protocol: protocol.AgentVersion}
	if _, err := s.Check(h.admin, check); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
	if status, err := s.Status(user); err != nil || status.State != "unchecked" || driver.count != 0 {
		t.Fatal(status, err)
	}
	if status, err := s.Check(user, check); err != nil || status.State != "ready" || driver.count != 1 {
		t.Fatal(status, err)
	}
	driver.during = func() { h.activate(t, "ai", false) }
	if status, err := s.Check(user, check); !errors.Is(err, access.ErrDenied) || status.State != "" || driver.count != 2 {
		t.Fatal(status, err)
	}
	if _, err := s.Check(user, check); !errors.Is(err, access.ErrDenied) || driver.count != 2 {
		t.Fatal("disabled call", err)
	}
	h.activate(t, "ai", true)
	driver.during = func() { h.activate(t, "ai", false); h.activate(t, "ai", true) }
	if status, err := s.Check(user, check); !errors.Is(err, access.ErrConflict) || status.State != "" || driver.count != 3 {
		t.Fatal("generation change", status, err)
	}
}
