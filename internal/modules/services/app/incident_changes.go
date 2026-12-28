package app

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const incidentPageSize = 25

// A cursor is only a time/key boundary on the already authorized result.
// It names no private record and never substitutes for rechecking grants.
type incidentCursor struct {
	Incident       string
	Anchor, To, At int64
	Minutes        int
	Host           bool
	Key            string
}

func (s *Incidents) Changes(ctx context.Context, in api.ServiceIncidentQuery) (api.ServiceIncidentChanges, error) {
	out := api.ServiceIncidentChanges{Items: []api.ServiceIncidentActivity{}}
	err := s.LocalRead(ctx, "services.incident_changes", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if !slices.Contains([]int{10, 30, 120, 1440}, in.Minutes) || len(in.Cursor) > 1024 {
			return access.ErrInvalid
		}
		e, err := s.episode(ctx, tx, a, in.ServiceIncidentRef)
		if err != nil {
			return err
		}
		if in.Host && !e.CanHost {
			return access.ErrDenied
		}
		anchor := e.incident.OpenedAt
		if in.EventAt != 0 {
			// Resolve a real event of this exact episode before using its timestamp.
			var found bool
			err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM service_events
 WHERE space_id=? AND service_id=? AND json_extract(CAST(event AS TEXT),'$.incidentId')=?
 AND json_extract(CAST(event AS TEXT),'$.at')=?)`, a.Space, in.ServiceID, in.IncidentID, in.EventAt).Scan(&found)
			if err != nil {
				return err
			}
			if !found {
				return access.ErrInvalid
			}
			anchor = in.EventAt
		}
		delta := int64(in.Minutes) * time.Minute.Milliseconds()
		out.From, out.To = max(1, anchor-delta), min(s.Bus.Now().UnixMilli(), anchor+delta)
		var cursor incidentCursor
		if in.Cursor != "" {
			raw, err := base64.RawURLEncoding.DecodeString(in.Cursor)
			if err != nil || json.Unmarshal(raw, &cursor) != nil || cursor.Incident != in.IncidentID || cursor.Anchor != anchor ||
				cursor.Minutes != in.Minutes || cursor.Host != in.Host || cursor.To > out.To || cursor.At < out.From ||
				cursor.At > cursor.To || cursor.Key == "" {
				return access.ErrInvalid
			}
			out.To = cursor.To
		}

		items := make(map[string]api.ServiceIncidentActivity)
		add := func(v api.ServiceIncidentActivity) {
			switch {
			case v.FinishedAt >= out.From && v.FinishedAt <= out.To:
				v.At = v.FinishedAt
			case v.StartedAt >= out.From && v.StartedAt <= out.To:
				v.At = v.StartedAt
			default:
				return
			}
			k := activityKey(v)
			if in.Cursor != "" && (v.At > cursor.At || v.At == cursor.At && k >= cursor.Key) {
				return
			}
			if _, ok := items[k]; !ok {
				items[k] = v
			}
		}
		// An explicit, still visible response takes precedence over an inferred match.
		seen := map[api.ServiceIncidentTask]bool{}
		for _, h := range e.entries {
			if h.task.ID == "" || seen[h.task] {
				continue
			}
			seen[h.task] = true
			v, err := s.linked(ctx, tx, a, e, h.task)
			if errors.Is(err, access.ErrDenied) {
				continue
			}
			if err != nil {
				return err
			}
			add(*v)
		}
		audit := s.Check(ctx, tx, "platform.audit") == nil
		for _, key := range e.nearby {
			source := s.Sources[key]
			if e.location.ID == "" {
				continue
			}
			events, err := source.Nearby(ctx, tx, a, e.location, in.Host, out.From, out.To)
			if errors.Is(err, access.ErrDenied) {
				continue
			}
			if err != nil {
				return err
			}
			for _, v := range events {
				if v.Relation != "address" && v.Relation != "instance" && !(in.Host && v.Relation == "host") {
					continue
				}
				// A related flow is a separate authorization boundary, even
				// when the matching deployment belongs to a visible project.
				if v.Source != "" && v.Source != key {
					related, err := s.linked(ctx, tx, a, e, v.ServiceIncidentTask)
					if errors.Is(err, access.ErrDenied) {
						continue
					}
					if err != nil {
						return err
					}
					related.Relation = v.Relation
					add(*related)
					continue
				}
				v.Source, v.Actor = key, e.label(v.Actor)
				if !audit || v.Evidence == nil {
					v.Evidence = []api.ServiceIncidentEvidence{}
				}
				add(v)
			}
		}

		if audit {
			entries, err := s.Bus.TargetAudit(ctx, tx, a.Space, []string{in.ServiceID}, out.From, out.To)
			if err != nil {
				return err
			}
			for _, r := range entries {
				if r.Action != "services.save" || r.Outcome != "ok" {
					continue
				}
				add(api.ServiceIncidentActivity{
					ServiceIncidentTask: api.ServiceIncidentTask{Source: "services", ID: r.ID},
					Object:              in.ServiceID, Kind: "policy", Name: "服务探测策略", Relation: "service", Origin: "manual",
					Status: r.Outcome, Actor: e.label(r.Subject), StartedAt: r.At, FinishedAt: r.At,
					Evidence: []api.ServiceIncidentEvidence{{At: r.At, Action: r.Action, Outcome: r.Outcome}},
				})
			}
		}
		for _, v := range items {
			out.Items = append(out.Items, v)
		}
		slices.SortFunc(out.Items, func(x, y api.ServiceIncidentActivity) int {
			if n := cmp.Compare(y.At, x.At); n != 0 {
				return n
			}
			return cmp.Compare(activityKey(y), activityKey(x))
		})
		if len(out.Items) > incidentPageSize {
			out.Items = out.Items[:incidentPageSize]
			last := out.Items[len(out.Items)-1]
			data, err := json.Marshal(incidentCursor{Incident: in.IncidentID, Anchor: anchor, To: out.To, Minutes: in.Minutes, Host: in.Host, At: last.At, Key: activityKey(last)})
			if err != nil {
				return err
			}
			out.Next = base64.RawURLEncoding.EncodeToString(data)
		}
		if !audit {
			return nil
		}
		var ids []string
		for _, v := range out.Items {
			if v.Source != "services" {
				ids = append(ids, v.ID)
			}
		}
		evidence, err := s.Bus.TargetAudit(ctx, tx, a.Space, ids, out.From, out.To)
		if err != nil {
			return err
		}
		for i, v := range out.Items {
			if v.Source == "services" {
				continue
			}
			module, _, _ := strings.Cut(s.Sources[v.Source].Point, ".")
			for _, r := range evidence {
				if r.Target == v.ID && strings.HasPrefix(r.Action, module+".") {
					out.Items[i].Evidence = append(out.Items[i].Evidence, api.ServiceIncidentEvidence{At: r.At, Action: r.Action, Outcome: r.Outcome})
				}
			}
		}
		return nil
	})
	if err != nil {
		return api.ServiceIncidentChanges{}, err
	}
	return out, nil
}

func activityKey(v api.ServiceIncidentActivity) string { return v.Source + "/" + v.ID }
