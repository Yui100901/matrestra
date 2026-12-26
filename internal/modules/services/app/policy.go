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

type change struct {
	Before, After api.ServicePolicy
}

func (s *Service) inspect(ctx context.Context, tx *sql.Tx, a access.Subject, p api.ServicePolicy) (change, error) {
	d := change{After: p}
	if p.ID == "" {
		if err := s.Check(ctx, tx, "services.create"); err != nil {
			return d, err
		}
		if p.Revision != 0 {
			return d, access.ErrInvalid
		}
	} else {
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
		d.Before = r.policy
	}
	if !domain.Valid(p, d.Before, func(k string) bool { _, ok := s.Optional[k]; return ok }) {
		return d, access.ErrInvalid
	}
	d.After.Addresses = slices.Clone(p.Addresses)
	for i, v := range p.Addresses {
		if v.Source == "http" || v.Source == "https" {
			continue
		}
		if v.ID != "" {
			prior := slices.IndexFunc(d.Before.Addresses, func(old api.ServiceAddress) bool { return old.ID == v.ID })
			if prior >= 0 && d.Before.Addresses[prior] == v {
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
		d.After.Addresses[i].SourceRevision = rev
	}
	return d, nil
}

func (s *Service) Review(ctx context.Context, in api.ServiceReview) (api.Ticket, error) {
	return s.Confirm(ctx, in.Proof, "services.save", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspect(ctx, tx, a, in.Policy)
	})
}

func (s *Service) Apply(ctx context.Context, in api.ServiceApply) (api.ServicePolicy, error) {
	var p api.ServicePolicy
	err := s.Run(ctx, "services.save", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		d, err := s.inspect(ctx, tx, a, in.Policy)
		if err != nil {
			return err
		}
		if err = s.Consume(ctx, tx, in.Token, "services.save", d); err != nil {
			return err
		}
		p = d.After
		if p.ID == "" {
			p.ID = rand.Text()
		}
		p.Revision++
		now := s.Bus.Now().UnixMilli()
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
		_, err = tx.ExecContext(ctx, `INSERT INTO service_records(space_id,id,revision,name,policy,actor,next_at,boundary)
  VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(space_id,id) DO UPDATE SET revision=excluded.revision,name=excluded.name,policy=excluded.policy,
  actor=excluded.actor,next_at=excluded.next_at,boundary=excluded.boundary,job='',generation=generation+1`, a.Space, p.ID, p.Revision, p.Name, raw, actor, next, boundary(p, now))
		if err != nil {
			return err
		}
		if err = s.Index(ctx, tx, a.Space, api.Resource{Object: object(p), Name: p.Name, Owner: "services", Kind: "service", UpdatedAt: s.Bus.Now().UnixMilli()}); err != nil {
			return err
		}
		for _, old := range d.Before.Addresses {
			removed := !slices.ContainsFunc(p.Addresses, func(v api.ServiceAddress) bool { return old.ID == v.ID })
			if err = s.advance(ctx, tx, a.Space, p, old.ID, nil, now, removed); err != nil {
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
