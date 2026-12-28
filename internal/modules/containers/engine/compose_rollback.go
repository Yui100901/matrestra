package engine

import (
	"context"
	"errors"
	"slices"
)

// A stopped previous container must still be the original process generation.
// Only a stop and rename performed as part of this switch may have changed it.
func (r *composeRun) before(ctx context.Context, s *composeSwitch, name string) (composeView, error) {
	v, err := r.observe(ctx, s, s.old.ID)
	if err != nil || v.ID != s.old.ID || v.Name != name || v.fixed != s.old.fixed || v.State.Status != "exited" ||
		v.State.StartedAt != s.old.State.StartedAt || v.RestartCount != s.old.RestartCount ||
		name == s.backup && s.stopped != "" && v.revision != s.stopped {
		return composeView{}, ErrProcessChanged
	}
	return v, nil
}

// All callers pass an already verified, stopped container. Use its complete
// immutable ID, never force removal, and never request volume removal.
func (r *composeRun) remove(ctx context.Context, s *composeSwitch, v composeView) error {
	if v.ID == "" || v.State.Status != "created" && v.State.Status != "exited" {
		return ErrConflict
	}
	current, err := r.observe(ctx, s, v.ID)
	if err != nil || current.revision != v.revision || current.ID != v.ID {
		return ErrProcessChanged
	}
	if err = r.client.change(ctx, "DELETE", "/containers/"+v.ID, nil, nil); err != nil {
		return err
	}
	if !r.client.available(ctx, v.ID) {
		return ErrReply
	}
	return nil
}

func (r *composeRun) discard(ctx context.Context, s *composeSwitch) error {
	if s.id == "" {
		return nil
	}
	if s.fixed == "" {
		return ErrComposeUncertain
	}
	v, err := r.candidate(ctx, s)
	if err != nil || s.active != "" && s.active != v.revision {
		return ErrProcessChanged
	}
	if v.State.Status == "running" {
		if err = r.client.ensureStopped(ctx, v.container); err != nil {
			return err
		}
		stopped, err := r.candidate(ctx, s)
		if err != nil || stopped.State.Status != "exited" || stopped.Name != v.Name || stopped.RestartCount != v.RestartCount ||
			stopped.State.StartedAt != v.State.StartedAt {
			return ErrProcessChanged
		}
		v = stopped
	}
	return r.remove(ctx, s, v)
}

func (r *composeRun) restoreName(ctx context.Context, s *composeSwitch) error {
	if !s.touched {
		return nil
	}
	v, err := r.observe(ctx, s, s.old.ID)
	if err != nil || v.fixed != s.old.fixed {
		return ErrConflict
	}
	if v.Name == s.name {
		if v.instance() == s.previous {
			return nil
		}
		_, err = r.before(ctx, s, s.name)
		return err
	}
	if _, err = r.before(ctx, s, s.backup); err != nil {
		return err
	}
	return r.client.rename(ctx, s.old.ID, s.name)
}

func (r *composeRun) restart(ctx context.Context, s *composeSwitch) (ComposeInstance, error) {
	v, err := r.observe(ctx, s, s.old.ID)
	if err != nil || v.fixed != s.old.fixed || v.Name != s.name {
		return ComposeInstance{}, ErrConflict
	}
	if v.instance() == s.previous {
		return s.previous, nil
	}
	if !s.touched {
		return ComposeInstance{}, ErrProcessChanged
	}
	v, err = r.before(ctx, s, s.name)
	if err != nil {
		return ComposeInstance{}, err
	}
	if err = r.start(ctx, v); err != nil {
		return ComposeInstance{}, err
	}
	live, err := r.observe(ctx, s, s.old.ID)
	if err != nil || live.fixed != s.old.fixed || live.Name != s.name || live.health() != s.previous.Health {
		return ComposeInstance{}, ErrHealth
	}
	return live.instance(), nil
}

// Restore names and discard only our own candidates in reverse order, then
// restart the previous instances in their original dependency order. Never
// bypass cancellation or lost authority to complete a rollback.
func (r *composeRun) rollback(ctx context.Context, cause error) (ComposeReceipt, error) {
	failed := errors.Is(cause, ErrComposeUncertain)
	for _, s := range slices.Backward(r.steps) {
		if r.discard(ctx, s) != nil {
			failed = true
		}
		if r.restoreName(ctx, s) != nil {
			failed = true
		}
	}
	old := make(map[string]*composeSwitch)
	for _, s := range r.steps {
		if s.previous.ID != "" {
			old[s.previous.ID] = s
		}
	}
	ids := map[string]bool{}
	var out ComposeReceipt
	for _, previous := range r.plan.Previous {
		s := old[previous.ID]
		v, err := r.restart(ctx, s)
		if err != nil {
			failed = true
			continue
		}
		out.Instances = append(out.Instances, v)
		ids[v.ID] = true
	}
	if failed || r.members(ctx, ids) != nil || r.check(ctx) != nil {
		return ComposeReceipt{}, ErrComposeUncertain
	}
	for _, s := range r.steps {
		if !r.client.available(ctx, s.next) || !r.client.available(ctx, s.backup) || s.old.ID == "" && !r.client.available(ctx, s.name) {
			return ComposeReceipt{}, ErrComposeUncertain
		}
	}
	for _, v := range out.Instances {
		actual, err := r.observe(ctx, old[v.ID], v.ID)
		if err != nil || actual.instance() != v {
			return ComposeReceipt{}, ErrComposeUncertain
		}
	}
	if err := r.check(ctx); err != nil {
		return ComposeReceipt{}, ErrComposeUncertain
	}
	return out, ErrRestored
}
