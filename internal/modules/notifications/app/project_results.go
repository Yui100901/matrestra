package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type projectReceipt struct {
	id, provider, operation, stamp string
	at                             int64
	ref                            api.NotificationProjectStage
}

func missingProjectResult(err error) bool {
	return unavailable(err) || errors.Is(err, sql.ErrNoRows) || errors.Is(err, access.ErrInvalid)
}

// A receipt never substitutes for live project, graph, machine or service
// authorization. Only these projected fields reach the inbox or the queue.
func (s *Service) projectNotice(ctx context.Context, tx *sql.Tx, a access.Subject, r projectReceipt, minimum string) (api.NotificationItem, string, error) {
	var empty api.NotificationItem
	if err := s.BackgroundSpace(ctx, tx, a, receive); err != nil {
		return empty, "", err
	}
	v, stamp, err := s.ProjectTask(ctx, tx, a, r.ref.ProjectID, r.ref.Stage, r.provider, r.operation)
	if err != nil {
		return empty, "", err
	}
	if v.Target != r.operation || v.ProjectID != r.ref.ProjectID || v.Stage != r.ref.Stage || v.At <= 0 || stamp == "" ||
		severity(minimum) == 0 || severity(v.Level) < severity(minimum) {
		return empty, "", access.ErrDenied
	}
	stamp += "." + v.Kind + "." + v.Level + "." + strconv.FormatInt(v.At, 10)
	if r.stamp != "" && (stamp != r.stamp || v.At != r.at) {
		return empty, "", access.ErrDenied
	}
	v.Source, v.ID = "projects", r.id
	return v, stamp, nil
}

// Called in the result transaction. No SMTP operation is performed here.
// A revoked, stale or missing recipient must never stop the producing job.
func (s *Service) ProjectResult(ctx context.Context, tx *sql.Tx, space, project, provider, operation string) error {
	if !s.hasProjects() || project == "" || operation == "" {
		return nil
	}
	if err := s.Bus.Require(ctx, tx, moduleID); err != nil {
		if unavailable(err) {
			return nil
		}
		return err
	}
	if err := s.Bus.RequireSpace(ctx, tx, space); err != nil {
		if unavailable(err) {
			return nil
		}
		return err
	}
	ctx = s.WithGrantReads(ctx, tx)
	rows, err := tx.QueryContext(ctx, `SELECT p.member_id,p.actor,p.stage,s.minimum
 FROM notification_project_selections p JOIN notification_subscriptions s
 ON p.space_id=s.space_id AND p.member_id=s.member_id
 WHERE p.space_id=? AND p.project_id=?`, space, project)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var member, stage, minimum string
		var raw []byte
		var a access.Subject
		if err := rows.Scan(&member, &raw, &stage, &minimum); err != nil {
			return err
		}
		if json.Unmarshal(raw, &a) != nil || a.Space != space || a.Member != member {
			continue
		}
		r := projectReceipt{id: rand.Text(), provider: provider, operation: operation, ref: api.NotificationProjectStage{ProjectID: project, Stage: stage}}
		if err := s.recordProjectResult(ctx, tx, a, r, minimum); err != nil && !missingProjectResult(err) {
			return err
		}
	}
	return rows.Err()
}

func (s *Service) recordProjectResult(ctx context.Context, tx *sql.Tx, a access.Subject, r projectReceipt, minimum string) error {
	v, stamp, err := s.projectNotice(ctx, tx, a, r, minimum)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO notification_project_results(id,space_id,member_id,project_id,stage,provider,operation,at,stamp)
 VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(space_id,member_id,provider,operation,stage) DO NOTHING`,
		r.id, a.Space, a.Member, r.ref.ProjectID, r.ref.Stage, r.provider, r.operation, v.At, stamp)
	if err != nil {
		return err
	}
	if changed, err := res.RowsAffected(); err != nil || changed != 1 {
		return err
	}
	p, err := personal(ctx, tx, a)
	if err != nil || !p.ProjectResults || len(p.Verified) == 0 {
		return err
	}
	channel, err := readChannel(ctx, tx, a.Space)
	if err != nil || !channel.Settings.Enabled {
		return err
	}
	_, err = s.enqueue(ctx, tx, p, channel.Settings.Revision, "project", r.id, r.ref.ProjectID)
	return err
}

// Include the exact subscription revision in the queued grant. Toggling a
// selection off and on cannot revive an earlier message awaiting dispatch.
func (s *Service) projectMailStamp(ctx context.Context, tx *sql.Tx, a access.Subject, project, id string) (string, error) {
	var r projectReceipt
	var raw []byte
	var minimum string
	var revision int64
	err := tx.QueryRowContext(ctx, `SELECT r.id,r.project_id,r.stage,r.provider,r.operation,r.at,r.stamp,p.actor,s.minimum,s.revision
 FROM notification_project_results r
 JOIN notification_project_selections p USING(space_id,member_id,project_id,stage)
 JOIN notification_subscriptions s USING(space_id,member_id)
 WHERE r.id=? AND r.space_id=? AND r.member_id=? AND r.project_id=?`, id, a.Space, a.Member, project).
		Scan(&r.id, &r.ref.ProjectID, &r.ref.Stage, &r.provider, &r.operation, &r.at, &r.stamp, &raw, &minimum, &revision)
	var actor access.Subject
	if errors.Is(err, sql.ErrNoRows) {
		return "", access.ErrDenied
	}
	if err != nil {
		return "", err
	}
	if json.Unmarshal(raw, &actor) != nil || actor != a {
		return "", access.ErrDenied
	}
	_, stamp, err := s.projectNotice(ctx, tx, a, r, minimum)
	if missingProjectResult(err) {
		return "", access.ErrDenied
	}
	if err != nil {
		return "", err
	}
	return stamp + "." + strconv.FormatInt(revision, 10), nil
}
