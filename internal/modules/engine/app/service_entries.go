package app

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Project cards can lead to one of several independent entry paths. Index
// only literal targets and defaults of the entry that reaches the deployment.
// A setting, computed result or disconnected draft node is not a stable pin.
func walkServicePins(d api.GraphDraft, only string, found func(api.GraphNode, string, string)) {
	next := map[string][]string{}
	steps := map[string]api.GraphNode{}
	for _, edge := range d.Edges {
		next[edge.From] = append(next[edge.From], edge.To)
	}
	for _, node := range d.Nodes {
		steps[node.ID] = node
	}
	for _, entry := range d.Nodes {
		if entry.Type != "engine.start" || only != "" && only != entry.ID {
			continue
		}
		defaults := map[string]string{}
		for _, p := range entry.Parameters {
			if p.Kind == "text" && p.Setting == nil && p.Default != nil {
				defaults[p.Name] = *p.Default
			}
		}
		order := []string{entry.ID}
		seen := map[string]bool{entry.ID: true}
		for i := 0; i < len(order); i++ {
			id := order[i]
			for _, to := range next[id] {
				if !seen[to] && steps[to].Type != "engine.start" {
					order = append(order, to)
					seen[to] = true
				}
			}
			n := steps[id]
			if n.Type != "delivery.deploy" {
				continue
			}
			for _, input := range n.Inputs {
				if input.Name != "target" {
					continue
				}
				if input.Value != nil && input.From == "" {
					found(entry, *input.Value, "")
				} else if input.From == entry.ID && defaults[input.Port] != "" {
					found(entry, defaults[input.Port], input.Port)
				}
			}
		}
	}
}

func servicePins(d api.GraphDraft) map[string][]api.GraphServiceEntry {
	pins := map[string][]api.GraphServiceEntry{}
	walkServicePins(d, "", func(entry api.GraphNode, pin, _ string) {
		id, revision, ok := strings.Cut(pin, "@")
		v, err := strconv.ParseInt(revision, 10, 64)
		if !ok || err != nil || v < 1 || revision != strconv.FormatInt(v, 10) {
			return
		}
		list := pins[id]
		if len(list) == 0 || list[len(list)-1].ID != entry.ID {
			pins[id] = append(list, api.GraphServiceEntry{ID: entry.ID, Label: entry.Label})
		}
	})
	return pins
}

func matchesServiceStart(d api.GraphDraft, entry string, v api.GraphServiceStart, inputs []api.GraphValue) bool {
	match, changed := false, false
	pin := v.TargetID + "@" + strconv.FormatInt(v.Revision, 10)
	walkServicePins(d, entry, func(_ api.GraphNode, target, port string) {
		if target != pin {
			return
		}
		match = true
		for _, value := range inputs {
			if port != "" && value.Name == port && value.Value != pin {
				changed = true
			}
		}
	})
	return match && !changed
}

func (s *Service) checkServiceStart(ctx context.Context, tx *sql.Tx, a access.Subject, d api.GraphDraft, in api.StartGraph, inputs []api.GraphValue) error {
	v := *in.Service
	if in.Artifact != nil || !runKey.MatchString(v.ProjectID) || !runKey.MatchString(v.TargetID) || v.Revision < 1 {
		return access.ErrInvalid
	}
	if s.CheckProject == nil || s.CheckServiceStart == nil {
		return access.ErrDenied
	}
	if err := s.Demand(ctx, tx, "engine.read", contract.Scope(in.ID)); err != nil {
		return err
	}
	if err := s.CheckProject(ctx, tx, a, v.ProjectID, false); err != nil {
		return err
	}
	var project string
	if err := tx.QueryRowContext(ctx, "SELECT project_id FROM engine_graphs WHERE space_id=? AND id=?", a.Space, in.ID).Scan(&project); err != nil {
		return checked(err)
	}
	if v.ProjectID != project || !matchesServiceStart(d, in.Entry, v, inputs) {
		return access.ErrConflict
	}
	return s.CheckServiceStart(ctx, tx, a, in.GraphRef, v)
}
