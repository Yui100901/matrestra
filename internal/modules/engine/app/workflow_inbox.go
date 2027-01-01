package app

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

// projects contains only readable, active workspaces. Resolve directory
// membership again on every poll and mark-read, including project-wide rules.
func (s *Service) WorkflowInbox(ctx context.Context, tx *sql.Tx, a access.Subject, projects map[string]string, pref api.NotificationSubscription, choices bool, limit int, emit func(api.NotificationItem)) ([]api.NotificationWorkflowRule, []api.NotificationWorkflowOption, error) {
	allow, err := s.ScopeFilter(ctx, tx, "engine.read")
	if err != nil {
		return nil, nil, err
	}
	type target struct{ project, graph string }
	modes := map[target]string{}
	for _, r := range pref.Workflows {
		modes[target{r.ProjectID, r.GraphID}] = r.Mode
	}
	rows, err := tx.QueryContext(ctx, `SELECT project_id,id,name FROM engine_graphs
 WHERE space_id=? AND project_id<>'' ORDER BY name,id`, a.Space)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	visible := map[target]bool{}
	var options []api.NotificationWorkflowOption
	var selected []api.NotificationWorkflowRule
	for rows.Next() {
		var v api.NotificationWorkflowOption
		if err := rows.Scan(&v.ProjectID, &v.GraphID, &v.GraphName); err != nil {
			return nil, nil, err
		}
		name, ok := projects[v.ProjectID]
		if !ok || !allow(contract.Scope(v.GraphID)) {
			continue
		}
		if choices {
			v.ProjectName, v.GraphName = sanitize.Redact(name), sanitize.Redact(v.GraphName)
			options = append(options, v)
		}
		project, graph := target{v.ProjectID, ""}, target{v.ProjectID, v.GraphID}
		visible[project], visible[graph] = true, true
		mode := modes[graph]
		if mode == "" {
			mode = modes[project]
		}
		if mode != "" {
			selected = append(selected, api.NotificationWorkflowRule{ProjectID: v.ProjectID, GraphID: v.GraphID, Mode: mode})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	var rules []api.NotificationWorkflowRule
	for _, r := range pref.Workflows {
		if visible[target{r.ProjectID, r.GraphID}] {
			rules = append(rules, r)
		}
	}
	for _, r := range selected {
		if err := workflowOutcomes(ctx, tx, a.Space, projects[r.ProjectID], r, pref.Minimum, limit, emit); err != nil {
			return nil, nil, err
		}
	}
	return rules, options, nil
}

func workflowLevel(kind string) string {
	switch kind {
	case "success", "recovered":
		return "normal"
	case "cancelled":
		return "warning"
	case "failed", "partial", "timeout", "review":
		return "failure"
	}
	return ""
}

// Do not fan out manual executions, retries or nested calls. The parent
// outcome already covers its nested computation.
func automaticNotice(source string) bool {
	switch source {
	case "CRON", "UPSTREAM", "RESOURCE_EVENT", "WEBHOOK", "APP", "API":
		return true
	}
	return false
}

// Only a success immediately after a failed outcome on the same graph and
// entry is a recovery. Cancellation and in-flight runs do not resolve it.
// WorkflowResult reads a single local result without copying a name, actor
// or payload into a mail intent. The host also checks the project and grants.
func (s *Service) WorkflowResult(ctx context.Context, tx *sql.Tx, space, run string) (api.NotificationItem, error) {
	var v api.NotificationItem
	var source string
	const lookup = `SELECT t.graph_id,g.project_id,t.source,t.updated_at,
 CASE WHEN t.status='success' AND (SELECT p.status FROM engine_runs p
    WHERE p.space_id=t.space_id AND p.graph_id=t.graph_id AND p.entry=t.entry
      AND p.status IN ('failed','partial','timeout','review','success')
      AND (p.updated_at,p.rowid)<(t.updated_at,t.rowid)
    ORDER BY p.updated_at DESC,p.rowid DESC LIMIT 1) IN ('failed','partial','timeout','review')
    THEN 'recovered' ELSE t.status END
 FROM engine_runs t JOIN engine_graphs g ON g.space_id=t.space_id AND g.id=t.graph_id
 WHERE t.space_id=? AND t.id=? AND g.project_id<>''`
	err := tx.QueryRowContext(ctx, lookup, space, run).
		Scan(&v.GraphID, &v.ProjectID, &source, &v.At, &v.Kind)
	if errors.Is(err, sql.ErrNoRows) {
		return v, access.ErrDenied
	}
	if err != nil {
		return v, err
	}
	v.Level = workflowLevel(v.Kind)
	if !automaticNotice(source) || v.Level == "" {
		return v, access.ErrDenied
	}
	return v, nil
}

// Apply both filters before the per-graph limit so a long stretch of normal
// runs cannot hide a subscribed failure. Never read inputs, actors or output.
func workflowOutcomes(ctx context.Context, tx *sql.Tx, space, project string, r api.NotificationWorkflowRule, minimum string, limit int, emit func(api.NotificationItem)) error {
	const outcomes = `SELECT id,version,updated_at,name,kind FROM (
 SELECT t.id,t.version,t.updated_at,v.name,
 CASE WHEN t.status='success' AND (SELECT p.status FROM engine_runs p
    WHERE p.space_id=t.space_id AND p.graph_id=t.graph_id AND p.entry=t.entry
      AND p.status IN ('failed','partial','timeout','review','success')
      AND (p.updated_at,p.rowid)<(t.updated_at,t.rowid)
    ORDER BY p.updated_at DESC,p.rowid DESC LIMIT 1) IN ('failed','partial','timeout','review')
    THEN 'recovered' ELSE t.status END AS kind,t.rowid AS position
 FROM engine_runs t JOIN engine_versions v ON v.space_id=t.space_id AND v.graph_id=t.graph_id AND v.version=t.version
 WHERE t.space_id=? AND t.graph_id=? AND t.status IN ('failed','partial','timeout','review','success','cancelled')
   AND (t.status<>'success' OR ?) AND (t.status<>'cancelled' OR ?)
 )
 WHERE kind<>'success' OR ?
 ORDER BY updated_at DESC,position DESC LIMIT ?`
	rows, err := tx.QueryContext(ctx, outcomes, space, r.GraphID,
		r.Mode != "failure" && minimum == "normal", r.Mode == "all" && minimum != "failure", r.Mode == "all", limit)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		item := api.NotificationItem{ProjectID: r.ProjectID, GraphID: r.GraphID, Source: "workflows"}
		var version int64
		var name string
		if err := rows.Scan(&item.Target, &version, &item.At, &name, &item.Kind); err != nil {
			return err
		}
		item.Name = sanitize.Redact(project) + " · " + sanitize.Redact(name) + " · v" + strconv.FormatInt(version, 10)
		item.ID = strconv.FormatInt(item.At, 10)
		item.Level = workflowLevel(item.Kind)
		emit(item)
	}
	return rows.Err()
}
