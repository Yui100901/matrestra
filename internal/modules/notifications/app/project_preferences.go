package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) hasProjects() bool {
	return s.ProjectChoices != nil && s.ProjectTask != nil
}

// The list of permitted choices is rebuilt even on writes. A former grant
// must never reveal a project name, selection or count after revocation.
func (s *Service) projectPreferences(ctx context.Context, tx *sql.Tx, a access.Subject, out *api.NotificationInboxPage, change *api.NotificationSubscription) error {
	if !s.hasProjects() {
		if change != nil && len(change.ProjectStages) > 0 {
			return access.ErrDenied
		}
		return nil
	}
	choices, err := s.ProjectChoices(ctx, tx, a)
	if unavailable(err) {
		choices = nil
	} else if err != nil {
		return err
	}
	allowed := map[api.NotificationProjectStage]bool{}
	for _, project := range choices {
		for _, stage := range project.Stages {
			allowed[api.NotificationProjectStage{ProjectID: project.ID, Stage: stage}] = true
		}
	}
	out.Projects = choices
	if len(allowed) > 0 {
		out.Sources = append(out.Sources, "projects")
	}
	// A client without the project control does not erase these selections.
	if change != nil && change.ProjectStages != nil {
		seen := map[api.NotificationProjectStage]bool{}
		for _, ref := range change.ProjectStages {
			if !allowed[ref] {
				return access.ErrDenied
			}
			if seen[ref] {
				return access.ErrInvalid
			}
			seen[ref] = true
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM notification_project_selections WHERE space_id=? AND member_id=?`, a.Space, a.Member); err != nil {
			return err
		}
		actor, err := json.Marshal(a)
		if err != nil {
			return err
		}
		for _, ref := range change.ProjectStages {
			if _, err := tx.ExecContext(ctx, `INSERT INTO notification_project_selections(space_id,member_id,project_id,stage,actor) VALUES(?,?,?,?,?)`,
				a.Space, a.Member, ref.ProjectID, ref.Stage, actor); err != nil {
				return err
			}
		}
	}
	out.Subscription.ProjectStages = nil
	if len(allowed) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT project_id,stage,actor FROM notification_project_selections
 WHERE space_id=? AND member_id=? ORDER BY project_id,stage`, a.Space, a.Member)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var ref api.NotificationProjectStage
		var raw []byte
		var actor access.Subject
		if err := rows.Scan(&ref.ProjectID, &ref.Stage, &raw); err != nil {
			return err
		}
		if allowed[ref] && json.Unmarshal(raw, &actor) == nil && actor == a {
			out.Subscription.ProjectStages = append(out.Subscription.ProjectStages, ref)
		}
	}
	return rows.Err()
}

func (s *Service) projectInbox(ctx context.Context, tx *sql.Tx, a access.Subject, page *api.NotificationInboxPage) error {
	if !s.hasProjects() || len(page.Subscription.ProjectStages) == 0 {
		return nil
	}
	ctx = s.WithGrantReads(ctx, tx)
	selected := make(map[api.NotificationProjectStage]bool, len(page.Subscription.ProjectStages))
	for _, ref := range page.Subscription.ProjectStages {
		selected[ref] = true
	}
	rows, err := tx.QueryContext(ctx, `SELECT r.id,r.project_id,r.stage,r.provider,r.operation,r.at,r.stamp FROM notification_project_results r
 JOIN notification_project_selections p USING(space_id,member_id,project_id,stage)
 WHERE space_id=? AND member_id=? ORDER BY at DESC,id DESC`, a.Space, a.Member)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r projectReceipt
		if err := rows.Scan(&r.id, &r.ref.ProjectID, &r.ref.Stage, &r.provider, &r.operation, &r.at, &r.stamp); err != nil {
			return err
		}
		if len(page.Items) >= inboxLimit && page.Items[inboxLimit-1].At > r.at {
			break
		}
		if !selected[r.ref] {
			continue
		}
		item, _, err := s.projectNotice(ctx, tx, a, r, page.Subscription.Minimum)
		if missingProjectResult(err) {
			continue
		}
		if err != nil {
			return err
		}
		page.Items = include(page.Items, item)
	}
	return rows.Err()
}
