package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/modules/services/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) inspect(ctx context.Context, tx *sql.Tx, a access.Subject, p api.ServicePolicy, requestID string, now int64) (api.ServiceImpact, error) {
	d := api.ServiceImpact{After: p, Incidents: []api.ServiceIncidentChange{}}
	var old api.ServicePolicy
	if p.ID == "" {
		if err := s.Check(ctx, tx, "services.create"); err != nil {
			return d, err
		}
		if p.Revision != 0 {
			return d, access.ErrInvalid
		}
		if requestID != "" {
			id, err := access.CreationID(a, "services.save", requestID)
			if err != nil {
				return d, err
			}
			d.After.ID = id
		}
	} else {
		if requestID != "" {
			return d, access.ErrInvalid
		}
		if err := s.Demand(ctx, tx, "services.manage", contract.Scope(p.ID)); err != nil {
			return d, err
		}
		r, err := get(ctx, tx, a.Space, p.ID)
		if err != nil {
			return d, err
		}
		if r.policy.Revision != p.Revision {
			return d, access.ErrConflict
		}
		old = r.policy
		d.Before = &old
	}
	if !domain.Valid(p, old, func(k string) bool { _, ok := s.Optional[k]; return ok }) {
		return d, access.ErrInvalid
	}
	if p.Enabled {
		id := d.After.ID
		if id == "" {
			// Preview and legacy clients have no creation key. Check a fresh
			// object here, then the actual assigned ID before insertion.
			id = rand.Text()
		}
		if err := s.Demand(ctx, tx, "services.probe", contract.Scope(id)); err != nil {
			return d, err
		}
	}
	d.After.Addresses = slices.Clone(p.Addresses)
	for i, v := range p.Addresses {
		if v.Source == "http" || v.Source == "https" {
			continue
		}
		if v.ID != "" {
			prior := slices.IndexFunc(old.Addresses, func(x api.ServiceAddress) bool { return x.ID == v.ID })
			if prior < 0 || old.Addresses[prior].SourceRevision != v.SourceRevision {
				return d, access.ErrConflict
			}
			// Turning off a schedule must work even after its credential or
			// provider becomes unavailable. Never refresh an old pin implicitly.
			if old.Enabled && !p.Enabled && old.Addresses[prior] == v {
				continue
			}
		}
		c, ok := s.Optional[v.Source]
		if !ok || c.Revision == nil {
			return d, access.ErrDenied
		}
		rev, err := c.Revision(ctx, tx, a, v.Target)
		if err != nil {
			return d, err
		}
		if v.ID != "" && rev != v.SourceRevision || v.ID == "" && v.SourceRevision != 0 {
			return d, access.ErrConflict
		}
		d.After.Addresses[i].SourceRevision = rev
	}
	window := (p.WindowStart != old.WindowStart || p.WindowEnd != old.WindowEnd) && (p.WindowEnd > now || old.WindowEnd > now)
	for _, addr := range old.Addresses {
		current, err := currentIncident(ctx, tx, a.Space, p.ID, addr.ID)
		if err != nil {
			return d, err
		}
		if current.Count == 0 {
			continue
		}
		removed := !slices.ContainsFunc(p.Addresses, func(v api.ServiceAddress) bool { return v.ID == addr.ID })
		next, event, notify := nextIncident(p, current, nil, now, removed)
		if event != "" || window {
			d.Incidents = append(d.Incidents, api.ServiceIncidentChange{Current: current, Next: next.State, Notify: notify && s.Notify != nil, WindowChanged: window && !removed})
		}
	}
	d.RequiresConfirmation = old.Enabled || p.Enabled || len(d.Incidents) != 0
	return d, nil
}

func (s *Service) Preview(ctx context.Context, p api.ServicePolicy) (api.ServiceImpact, error) {
	var out api.ServiceImpact
	err := s.Run(ctx, "services.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		d, err := s.inspect(ctx, tx, a, p, "", s.Bus.Now().UnixMilli())
		if err == nil {
			out = d
		}
		return err
	})
	return out, err
}

func (s *Service) Review(ctx context.Context, in api.ServiceReview) (api.Ticket, error) {
	return s.Acknowledge(ctx, "services.save", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspect(ctx, tx, a, in.Policy, in.RequestID, s.Bus.Now().UnixMilli())
	})
}

func (s *Service) Apply(ctx context.Context, in api.ServiceApply) (api.ServicePolicy, error) {
	var p api.ServicePolicy
	err := s.Run(ctx, "services.save", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		now := s.Bus.Now().UnixMilli()
		d, err := s.inspect(ctx, tx, a, in.Policy, in.RequestID, now)
		if err != nil {
			return err
		}
		if d.RequiresConfirmation || in.Token != "" {
			if err = s.ConsumeImpact(ctx, tx, in.Token, "services.save", d); err != nil {
				return err
			}
		}
		p = d.After
		if p.ID == "" {
			p.ID = rand.Text()
		}
		p.Revision++
		next := int64(0)
		if p.Enabled {
			if err = s.Demand(ctx, tx, "services.probe", contract.Scope(p.ID)); err != nil {
				return err
			}
			next = now
		}
		for i := range p.Addresses {
			if p.Addresses[i].ID == "" {
				p.Addresses[i].ID = rand.Text()
			}
		}
		raw, err := json.Marshal(p)
		if err != nil {
			return err
		}
		actor, err := json.Marshal(a)
		if err != nil {
			return err
		}
		var res sql.Result
		if d.Before == nil {
			res, err = tx.ExecContext(ctx, `INSERT INTO service_records(space_id,id,revision,name,policy,actor,next_at,boundary)
 VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(space_id,id) DO NOTHING`, a.Space, p.ID, p.Revision, p.Name, raw, actor, next, boundary(p, now))
		} else {
			res, err = tx.ExecContext(ctx, `UPDATE service_records SET revision=?,name=?,policy=?,actor=?,next_at=?,boundary=?,job='',generation=generation+1
 WHERE space_id=? AND id=? AND revision=?`, p.Revision, p.Name, raw, actor, next, boundary(p, now), a.Space, p.ID, d.Before.Revision)
		}
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			return access.ErrConflict
		}
		if err = s.Index(ctx, tx, a.Space, api.Resource{Object: object(p), Name: p.Name, Owner: "services", Kind: "service", UpdatedAt: now}); err != nil {
			return err
		}
		for _, x := range d.Incidents {
			if err = s.advance(ctx, tx, a.Space, p, x.Current.Target, nil, now, x.Next == "retired"); err != nil {
				return err
			}
		}
		return s.Audit(ctx, tx, a, "services.save", p.ID)
	})
	if err != nil {
		return api.ServicePolicy{}, err
	}
	return p, nil
}
