package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
)

func diagnosticOutput(r device.DiagnosticResult) string {
	if r.Status != "success" {
		return ""
	}
	if r.Seconds != nil {
		return fmt.Sprintf("运行时间 %d 秒", *r.Seconds)
	}
	if r.Percent != nil {
		return fmt.Sprintf("系统盘已使用 %.2f%%", *r.Percent)
	}
	return r.System + " " + r.Release
}

// The HTTPS gateway supplies every identity coordinate after validating
// the signature and live session. None are chosen by the request body.
func (s *Service) DiagnosticDevice(ctx context.Context, tx *sql.Tx, space, node, identity string, keyVersion, generation int64, raw json.RawMessage) (json.RawMessage, device.Code, error) {
	var q device.DiagnosticRequest
	if len(raw) > 1024 || device.Decode(raw, &q) != nil || !q.Valid() {
		return nil, device.Invalid, nil
	}
	if err := s.Bus.Require(ctx, tx, "ops"); err != nil {
		if errors.Is(err, work.ErrUnavailable) || errors.Is(err, work.ErrFrozen) {
			return nil, device.BusinessDenied, nil
		}
		return nil, "", err
	}
	reply := func(r device.DiagnosticReply) (json.RawMessage, device.Code, error) {
		body, err := json.Marshal(r)
		return body, device.OK, err
	}
	var d diagnostic
	var err error
	if q.Mode == "pull" {
		d, err = scanDiagnostic(tx.QueryRowContext(ctx, `SELECT snapshot,status,reason,output,created_at,deadline FROM ops_diagnostics WHERE space_id=? AND node_id=? AND channel='agent' AND status='queued'`, space, node))
		if errors.Is(err, sql.ErrNoRows) {
			return reply(device.DiagnosticReply{Status: "idle"})
		}
	} else {
		d, err = findDiagnostic(ctx, tx, space, q.ID, node)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, device.BusinessDenied, nil
		}
	}
	if err != nil {
		return nil, "", err
	}
	p := d.Plan
	if p.Target.Channel != "agent" || p.Actor.Space != space || p.Target.NodeID != node || p.Agent.DeviceID != identity || p.Agent.KeyVersion != keyVersion {
		return nil, device.BusinessDenied, nil
	}
	now := s.Bus.Now().UnixMilli()
	if err = s.expire(ctx, tx, &d, now); err != nil {
		return nil, "", err
	}
	switch q.Mode {
	case "pull", "start":
		// A repeated start is never a second authorization, including after
		// the first response was lost. Only a matching fresh offer may start.
		if q.Mode == "start" && d.Status != "offered" {
			return nil, device.BusinessDenied, nil
		}
		if d.Status == "queued" || d.Status == "offered" {
			if p.Agent.Generation != generation || s.recheckDiagnostic(ctx, tx, p) != nil {
				err = s.transition(ctx, tx, &d, "rejected", "changed", "")
			} else if q.Mode == "pull" {
				d.Deadline = min(d.Deadline, now+10000)
				err = s.transition(ctx, tx, &d, "offered", "", "")
			} else {
				d.Deadline = now + 15000
				err = s.transition(ctx, tx, &d, "running", "", "")
			}
		}
	case "query":
		// Read-only receipt reconciliation can cross a new challenge for
		// the same key. It never returns an executable offer.
		return reply(device.DiagnosticReply{ID: p.ID, Status: d.Status})
	case "result":
		r := *q.Result
		if !r.Valid(p.Command) || r.Percent != nil && math.Abs(*r.Percent*100-math.Round(*r.Percent*100)) > 1e-8 {
			return nil, device.Invalid, nil
		}
		output := diagnosticOutput(r)
		switch d.Status {
		case "running", "unknown":
			err = s.transition(ctx, tx, &d, r.Status, "", output)
		default:
			if d.Status != r.Status || d.Output != output || d.Reason != "" {
				return nil, device.BusinessDenied, nil
			}
		}
	}
	if err != nil {
		return nil, "", err
	}
	r := device.DiagnosticReply{ID: p.ID, Status: d.Status}
	if d.Status == "offered" || d.Status == "running" {
		r.Command = p.Command
		r.Deadline = d.Deadline
	}
	return reply(r)
}
