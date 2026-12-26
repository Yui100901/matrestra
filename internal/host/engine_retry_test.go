package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/delivery"
	spec "github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/modules/projects"
	sshmod "github.com/Yui100901/matrestra/internal/modules/ssh"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func retryNode() api.GraphNode {
	profile := "AAAAAAAAAAAAAAAAAAAAAAAAAA@1"
	return api.GraphNode{ID: "check", Type: "delivery.shell", Version: 1, RetryExit75: true,
		Inputs: []api.GraphInput{{Name: "profile", Value: &profile}}}
}

func TestBuildRetryPolicy(t *testing.T) {
	r, err := domain.NewRegistry(spec.Shell(), spec.Deploy())
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*api.GraphNode){
		func(n *api.GraphNode) { n.Continue = true },
		func(n *api.GraphNode) { n.Repeat = 2 },
		func(n *api.GraphNode) { n.Inputs[0].Value = nil },
		func(n *api.GraphNode) {
			n.Inputs = append(n.Inputs, api.GraphInput{Name: "credential", Value: n.Inputs[0].Value})
		},
		func(n *api.GraphNode) { n.Type = "delivery.deploy" },
		func(n *api.GraphNode) { n.Type = "engine.wait" },
	} {
		n := retryNode()
		change(&n)
		_, issues := r.Compile(graphSequence(n))
		if len(issues) == 0 || issues[0].Field != "retryExit75" {
			t.Fatalf("accepted bad retry %+v: %v", n, issues)
		}
	}
}

type retryBuild struct {
	send, lookup int
	revoke, lost bool
	status       string
}

func (a *retryBuild) Authorize(_ context.Context, _ *sql.Tx, op graphs.Operation) error {
	if a.revoke || !op.RetryExit75 {
		return access.ErrDenied
	}
	return nil
}
func (a *retryBuild) Execute(_ context.Context, op graphs.Operation) (domain.Result, error) {
	a.send++
	if a.lost {
		return domain.Result{}, errors.New("no receipt")
	}
	if a.status == "success" {
		return domain.Result{Status: "success", Outputs: []api.GraphValue{{Name: "build", Value: op.Job.ID}, {Name: "exit", Value: "0"}}}, nil
	}
	return domain.Result{Status: a.status, TemporaryFailure: true}, nil
}
func (a *retryBuild) Lookup(context.Context, graphs.Operation) (domain.Result, error) {
	a.lookup++
	return domain.Result{Status: "failed", TemporaryFailure: true}, nil
}

func TestBuildRetryRestartAndStop(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, projects.Bundle, nodes.Bundle, vault.Bundle, sshmod.Bundle, engine.Bundle, delivery.Bundle)
	ctx, _ := runner(t, h)
	var s *graphs.Service
	var w *work.Worker
	var a retryBuild
	mount := func() {
		s = graphService(t, h)
		if err := s.Install(graphs.Provider{Spec: spec.Shell(), Handler: &a}); err != nil {
			t.Fatal(err)
		}
		w = work.NewWorker(h.bus)
		s.Register(w)
		w.OnError = func(err error) { t.Error(err) }
	}
	mount()
	ref := publishGraph(t, s, ctx, graphSequence(retryNode()))
	for _, scenario := range []string{"restart", "exhaust", "cancel", "revoke", "timeout", "review", "lookup", "lease"} {
		t.Run(scenario, func(t *testing.T) {
			a = retryBuild{status: "failed", lost: scenario == "lookup"}
			if scenario == "timeout" || scenario == "review" {
				a.status = scenario
			}
			run, err := s.Start(ctx, api.StartGraph{GraphRef: ref, Entry: "entry", Key: scenario})
			if err != nil {
				t.Fatal(err)
			}
			id := api.RunRef{ID: run.ID}
			read := func() api.RunDetail {
				p, err := s.Progress(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				return p
			}
			if scenario == "lease" {
				j, err := h.bus.Claim(ctx, "old", time.Second)
				if err != nil {
					t.Fatal(err)
				}
				late, err := w.Handlers[work.Route{Module: "engine", Name: "step"}](ctx, j)
				if err != nil {
					t.Fatal(err)
				}
				h.now = h.now.Add(time.Second)
				w.Cycle(ctx)
				if !errors.Is(h.bus.Finish(ctx, j, late), work.ErrLease) || a.send != 1 || a.lookup != 1 || read().Run.Status != "failed" {
					t.Fatal(a, read())
				}
				return
			}
			w.Cycle(ctx)
			if scenario == "timeout" || scenario == "review" || scenario == "lookup" {
				p := read()
				want := "failed"
				if scenario == "review" {
					want = "review"
				}
				if p.Run.Status != want || p.Steps[1].Status != a.status || len(p.Attempts) != 1 || a.send != 1 || a.lost && a.lookup != 1 {
					t.Fatal(a, p)
				}
				return
			}
			for i, delay := range []int{1, 2, 4} {
				due := h.now.Add(time.Duration(delay) * time.Second)
				if scenario == "restart" && i == 0 {
					h.reopen()
					h.s = newAccounts(t, h.lab)
					mount()
				}
				h.now = due.Add(-time.Millisecond)
				w.Cycle(ctx)
				p := read()
				st := p.Steps[1]
				if a.send != i+1 || p.Run.Status != "running" || st.Status != "waiting" || st.Reason != "retry_exit_75" || st.DueAt != due.UnixMilli() || st.Iteration != i+2 ||
					len(p.Attempts) != i+2 || p.Attempts[i].Status != "failed" || p.Attempts[i+1].Status != "queued" || p.Attempts[i].Operation == p.Attempts[i+1].Operation ||
					p.Steps[2].Iteration != 0 {
					t.Fatal(a, p)
				}
				if scenario == "cancel" {
					if err := s.Cancel(ctx, id); err != nil {
						t.Fatal(err)
					}
				}
				a.revoke = scenario == "revoke"
				if i == 2 && scenario == "restart" {
					a.status = "success"
				}
				h.now = due
				w.Cycle(ctx)
				if scenario == "cancel" || a.revoke {
					if a.send != 1 || read().Run.Status != "cancelled" {
						t.Fatal(a, read())
					}
					return
				}
			}
			p := read()
			if a.send != 4 || len(p.Attempts) != 4 || p.Run.Status != a.status || p.Steps[1].DueAt != 0 || (p.Steps[2].Status == "success") != (a.status == "success") {
				t.Fatal(a, p)
			}
		})
	}
}
