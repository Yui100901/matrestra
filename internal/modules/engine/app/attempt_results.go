package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Only durable automatic sources produce subscription events. A manual
// retry or a nested call started from an interactive run stays manual.
func automaticAttempt(ctx context.Context, tx *sql.Tx, space, source, parent string) (bool, error) {
	seen := map[string]bool{}
	for source == "FLOW_CALL" {
		if parent == "" || seen[parent] {
			return false, nil
		}
		seen[parent] = true
		if err := tx.QueryRowContext(ctx, `SELECT source,parent FROM engine_runs WHERE space_id=? AND id=?`, space, parent).Scan(&source, &parent); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return false, nil
			}
			return false, err
		}
	}
	switch source {
	case "API", "WEBHOOK", "CRON", "UPSTREAM", "RESOURCE_EVENT":
		return true, nil
	}
	return false, nil
}

// Do not pass the operation inputs, log, output or operator to the hook.
// The caller has already decided whether this attempt will be retried.
func (s *Service) notifyAttempt(ctx context.Context, tx *sql.Tx, x execution, id, provider string) error {
	if s.NotifyAttempt == nil {
		return nil
	}
	space := x.ActorRecord.Space
	auto, err := automaticAttempt(ctx, tx, space, x.Source, x.Parent)
	if err != nil || !auto {
		return err
	}
	var project string
	if err := tx.QueryRowContext(ctx, `SELECT project_id FROM engine_graphs WHERE space_id=? AND id=?`, space, x.GraphID).Scan(&project); err != nil {
		return err
	}
	if project == "" {
		return nil
	}
	return s.NotifyAttempt(ctx, tx, space, project, provider, id)
}

// AutomaticAttempt resolves only the attempt's identity, in the project in
// which its graph was published. Apply the current run-detail checks to
// the recorded recipient even during a background email delivery.
func (s *Service) AutomaticAttempt(ctx context.Context, tx *sql.Tx, a access.Subject, project, provider, id string) (api.NotificationItem, string, error) {
	var v api.NotificationItem
	if err := s.Bus.Require(ctx, tx, "engine"); err != nil {
		return v, "", err
	}
	var source, parent, entry, node string
	err := tx.QueryRowContext(ctx, `SELECT r.graph_id,r.id,r.version,r.source,r.parent,r.entry,t.node,t.finished_at
 FROM engine_attempts t JOIN engine_runs r ON r.space_id=t.space_id AND r.id=t.run_id
 JOIN engine_graphs g ON g.space_id=r.space_id AND g.id=r.graph_id
 WHERE t.space_id=? AND t.job=? AND g.project_id=? AND t.finished_at>0 AND t.status!='lost'
 AND t.generation=(SELECT MAX(latest.generation) FROM engine_attempts latest WHERE latest.space_id=t.space_id AND latest.job=t.job)`, a.Space, id, project).
		Scan(&v.GraphID, &v.RunID, &v.Version, &source, &parent, &entry, &node, &v.At)
	if err != nil {
		return api.NotificationItem{}, "", err
	}
	auto, err := automaticAttempt(ctx, tx, a.Space, source, parent)
	if err != nil {
		return api.NotificationItem{}, "", err
	}
	if !auto || project == "" {
		return api.NotificationItem{}, "", access.ErrDenied
	}
	stamp, err := s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: "engine.read", Target: contract.Scope(v.GraphID)})
	if err != nil {
		return api.NotificationItem{}, "", err
	}
	p, err := s.version(ctx, tx, a.Space, api.GraphRef{ID: v.GraphID, Version: v.Version})
	if err != nil {
		return api.NotificationItem{}, "", err
	}
	if !p.Available || !slices.ContainsFunc(p.Plan.Draft.Nodes, func(n api.GraphNode) bool { return n.ID == node && n.Type == provider }) {
		return api.NotificationItem{}, "", access.ErrDenied
	}
	if _, err := s.settings(ctx, tx, a, p.Plan.Draft, entry); err != nil {
		return api.NotificationItem{}, "", err
	}
	v.Target, v.ProjectID = id, project
	return v, stamp, nil
}
