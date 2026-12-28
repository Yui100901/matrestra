package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/calendar"
)

type externalRecord struct {
	api.ExternalJob
	space  string
	actor  access.Subject
	digest []byte
}

func validExternalText(v string, max int) bool {
	return utf8.ValidString(v) && utf8.RuneCountInString(v) <= max && strings.IndexFunc(v, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Cf)
	}) < 0
}

func externalNext(cron, zone string, grace int, after int64) (int64, error) {
	if grace < 0 || grace > 10080 {
		return 0, access.ErrInvalid
	}
	next, err := calendar.NextTick(cron, zone, time.UnixMilli(after))
	if err != nil {
		return 0, access.ErrInvalid
	}
	return next, nil
}

func (s *Service) externalAccess(ctx context.Context, tx *sql.Tx, a access.Subject, k api.ExternalJobScope, manage bool) error {
	if !domain.Alias(k.Service) || k.ServiceRevision <= 0 {
		return access.ErrInvalid
	}
	p, err := s.authorize(ctx, tx, a, k.ProjectID, "delivery.artifacts")
	if err != nil {
		return err
	}
	if p.Retired {
		return access.ErrDenied
	}
	if manage {
		if err = s.Background(ctx, tx, a, "delivery.targets", projects.Scope(k.ProjectID)); err != nil {
			return err
		}
	}
	var revision int64
	err = tx.QueryRowContext(ctx, `SELECT revision FROM delivery_services WHERE space_id=? AND project_id=? AND service=? AND removed=0`, a.Space, k.ProjectID, k.Service).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) || err == nil && revision != k.ServiceRevision {
		return access.ErrConflict
	}
	return err
}

func (s *Service) ExternalJobPreview(ctx context.Context, in api.ExternalJobDraft) (api.ExternalJobTimes, error) {
	out := api.ExternalJobTimes{Slots: []int64{}}
	err := s.Run(ctx, "delivery.external.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.externalAccess(ctx, tx, a, in.ExternalJobScope, true); err != nil {
			return err
		}
		at := s.Bus.Now().UnixMilli()
		for range 3 {
			next, err := externalNext(in.Cron, in.TimeZone, in.GraceMinutes, at)
			if err != nil {
				return err
			}
			out.Slots = append(out.Slots, next)
			at = next
		}
		return nil
	})
	if err != nil {
		return api.ExternalJobTimes{}, err
	}
	return out, nil
}

// Project service keys can be reused after removal. Retire the whole original
// registration within the removal transaction, including still-valid tokens.
func retireExternalJobs(ctx context.Context, tx *sql.Tx, space, project, service string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE delivery_external_cycles SET state='paused' WHERE state='waiting' AND job_id IN
 (SELECT id FROM delivery_external_jobs WHERE space_id=? AND project_id=? AND service=? AND retired=0)`, space, project, service); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE delivery_external_jobs SET retired=1,enabled=0,digest=NULL,next_due=0,wake_at=0,revision=revision+1
 WHERE space_id=? AND project_id=? AND service=? AND retired=0`, space, project, service)
	return err
}

func externalRecordByID(ctx context.Context, tx *sql.Tx, id, member string) (externalRecord, error) {
	var j externalRecord
	var actor []byte
	err := tx.QueryRowContext(ctx, `SELECT j.space_id,j.project_id,j.service,d.revision,j.id,j.revision,j.name,j.cron,j.zone,j.grace,j.enabled,
 j.next_due,j.last_received,j.last_success,j.digest,j.actor,
 EXISTS(SELECT 1 FROM delivery_external_subscriptions s WHERE s.job_id=j.id AND s.member_id=?),
 coalesce((SELECT c.state FROM delivery_external_cycles c WHERE c.job_id=j.id ORDER BY c.due DESC LIMIT 1),'waiting'),
 coalesce((SELECT min(c.deadline) FROM delivery_external_cycles c WHERE c.job_id=j.id AND c.state='waiting'),0)
 FROM delivery_external_jobs j JOIN delivery_services d ON d.space_id=j.space_id AND d.project_id=j.project_id AND d.service=j.service
 WHERE j.id=? AND j.retired=0 AND d.removed=0`, member, id).Scan(&j.space, &j.ProjectID, &j.Service, &j.ServiceRevision, &j.ID, &j.Revision,
		&j.Name, &j.Cron, &j.TimeZone, &j.GraceMinutes, &j.Enabled, &j.NextDue, &j.LastReceived, &j.LastSuccess, &j.digest, &actor,
		&j.Subscribed, &j.Status, &j.PendingDeadline)
	if errors.Is(err, sql.ErrNoRows) {
		return j, access.ErrDenied
	}
	if err != nil {
		return j, err
	}
	if err = json.Unmarshal(actor, &j.actor); err != nil {
		return j, err
	}
	if j.actor.Space != j.space {
		return j, access.ErrDenied
	}
	j.HasToken = len(j.digest) > 0
	if !j.Enabled {
		j.Status = "paused"
	} else if j.Status == "paused" {
		// A resumed job never reopens a cycle cancelled by the pause.
		j.Status = "waiting"
	}
	return j, nil
}

func (s *Service) externalJob(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ExternalJobRef, manage bool) (externalRecord, error) {
	if err := s.externalAccess(ctx, tx, a, ref.ExternalJobScope, manage); err != nil {
		return externalRecord{}, err
	}
	j, err := externalRecordByID(ctx, tx, ref.ID, a.Member)
	if err != nil {
		return externalRecord{}, err
	}
	if j.space != a.Space || j.ExternalJobScope != ref.ExternalJobScope {
		return externalRecord{}, access.ErrDenied
	}
	if j.Revision != ref.Revision {
		return externalRecord{}, access.ErrConflict
	}
	return j, nil
}

func (s *Service) ExternalJobs(ctx context.Context, in api.ExternalJobScope) (api.ExternalJobPage, error) {
	out := api.ExternalJobPage{Items: []api.ExternalJob{}, Notices: []api.ExternalJobNotice{}}
	err := s.LocalRead(ctx, "delivery.external.list", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.externalAccess(ctx, tx, a, in, false); err != nil {
			return err
		}
		out.CanManage = s.Background(ctx, tx, a, "delivery.targets", projects.Scope(in.ProjectID)) == nil
		rows, err := tx.QueryContext(ctx, `SELECT id FROM delivery_external_jobs WHERE space_id=? AND project_id=? AND service=? AND retired=0 ORDER BY name,id`,
			a.Space, in.ProjectID, in.Service)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			j, err := externalRecordByID(ctx, tx, id, a.Member)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, j.ExternalJob)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		notices, err := tx.QueryContext(ctx, `SELECT n.job_id,n.due,n.kind,n.at FROM delivery_external_notices n
 JOIN delivery_external_jobs j ON j.id=n.job_id
 WHERE j.space_id=? AND j.project_id=? AND j.service=? AND j.retired=0 AND n.member_id=?
 ORDER BY n.at DESC,n.due DESC,n.recovery DESC,n.job_id LIMIT 50`, a.Space, in.ProjectID, in.Service, a.Member)
		if err != nil {
			return err
		}
		defer notices.Close()
		for notices.Next() {
			var v api.ExternalJobNotice
			if err := notices.Scan(&v.JobID, &v.Due, &v.Kind, &v.At); err != nil {
				return err
			}
			out.Notices = append(out.Notices, v)
		}
		return notices.Err()
	})
	if err != nil {
		return api.ExternalJobPage{}, err
	}
	return out, nil
}

func (s *Service) ExternalJobHistory(ctx context.Context, ref api.ExternalJobRef) (api.ExternalJobHistory, error) {
	out := api.ExternalJobHistory{Cycles: []api.ExternalJobCycle{}, Receipts: []api.ExternalJobReceipt{}}
	err := s.LocalRead(ctx, "delivery.external.history", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.externalJob(ctx, tx, a, ref, false); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT due,deadline,state,abnormal_at,recovered_at FROM delivery_external_cycles
 WHERE job_id=? ORDER BY due DESC LIMIT 50`, ref.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c api.ExternalJobCycle
			if err := rows.Scan(&c.Due, &c.Deadline, &c.State, &c.AbnormalAt, &c.RecoveredAt); err != nil {
				return err
			}
			out.Cycles = append(out.Cycles, c)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		receipts, err := tx.QueryContext(ctx, `SELECT id,run_label,result,planned_at,due,summary,received_at FROM delivery_external_receipts
 WHERE job_id=? ORDER BY received_at DESC,id LIMIT 50`, ref.ID)
		if err != nil {
			return err
		}
		defer receipts.Close()
		for receipts.Next() {
			var v api.ExternalJobReceipt
			if err := receipts.Scan(&v.ID, &v.RunID, &v.Result, &v.PlannedAt, &v.Due, &v.Summary, &v.ReceivedAt); err != nil {
				return err
			}
			out.Receipts = append(out.Receipts, v)
		}
		return receipts.Err()
	})
	if err != nil {
		return api.ExternalJobHistory{}, err
	}
	return out, nil
}

func externalSubscription(ctx context.Context, tx *sql.Tx, id string, a access.Subject, enabled bool) error {
	if enabled {
		raw, err := json.Marshal(a)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO delivery_external_subscriptions(job_id,member_id,actor) VALUES(?,?,?)
 ON CONFLICT(job_id,member_id) DO UPDATE SET actor=excluded.actor`, id, a.Member, raw)
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM delivery_external_subscriptions WHERE job_id=? AND member_id=?`, id, a.Member)
	return err
}

func (s *Service) ExternalJobSubscribe(ctx context.Context, in api.ExternalJobSubscription) (api.ExternalJob, error) {
	var out api.ExternalJob
	err := s.Run(ctx, "delivery.external.subscribe", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		j, err := s.externalJob(ctx, tx, a, in.ExternalJobRef, false)
		if err != nil {
			return err
		}
		if err = externalSubscription(ctx, tx, j.ID, a, in.Enabled); err != nil {
			return err
		}
		j.Subscribed = in.Enabled
		out = j.ExternalJob
		return s.Audit(ctx, tx, a, "delivery.external.subscribe", j.ID)
	})
	if err != nil {
		return api.ExternalJob{}, err
	}
	return out, nil
}
