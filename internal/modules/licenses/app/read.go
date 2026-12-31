// Package app owns license terms, one-time issuance and the binding ledger.
package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/modules/licenses/contract"
	"github.com/Yui100901/matrestra/internal/modules/licenses/domain"
	products "github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

const KeyPurpose = "license-key-v1"

type Providers struct {
	Device          func(context.Context, *sql.Tx, string, string) (identity.Record, error)
	Installation    func(context.Context, *sql.Tx, string, string) (api.Installation, error)
	Supported       func(context.Context, *sql.Tx, string, string, string) (products.Software, error)
	ResolveSoftware func(context.Context, *sql.Tx, identity.Subject, string, string, bool) (products.Software, error)
	Recall          func(context.Context, *sql.Tx, contract.Recall) error
	Product         func(context.Context, *sql.Tx, string, string) (api.Product, error)
}
type Service struct {
	access.Runtime
	Providers
	key [32]byte
}

func New(rt access.Runtime, p Providers, key []byte) (*Service, error) {
	if len(key) != 32 || rt.Bus == nil || rt.Authority == nil || p.Product == nil || p.Installation == nil || p.Device == nil || p.ResolveSoftware == nil || p.Supported == nil {
		return nil, access.ErrInvalid
	}
	return &Service{rt, p, [32]byte(key)}, nil
}

func read(row interface{ Scan(...any) error }, now int64) (api.License, error) {
	var v api.License
	var terms []byte
	err := row.Scan(&v.ID, &v.ProductID, &v.Revision, &v.Generation, &v.State, &v.KeyVersion, &v.Hint, &v.IssuedAt, &v.ChangedAt, &v.ActivatedAt,
		&v.ExpiresAt, &v.ArchivedAt, &v.Terms.DurationSeconds, &v.Terms.DurationMonths, &v.MonthAnchorDay,
		&v.Terms.BindingLimit, &v.Terms.SeatLimit, &terms)
	if errors.Is(err, sql.ErrNoRows) {
		return api.License{}, access.ErrDenied
	}
	if err != nil {
		return api.License{}, err
	}
	if err := json.Unmarshal(terms, &v.Terms.Entitlements); err != nil {
		return api.License{}, err
	}
	v.State = domain.State(v, now)
	return v, nil
}
func load(ctx context.Context, tx *sql.Tx, space string, ref api.LicenseRef, now int64) (api.License, error) {
	return read(store.Repeated(tx).QueryRowContext(ctx, `SELECT id,product_id,revision,generation,status,key_version,hint,issued_at,changed_at,activated_at,
 expires_at,archived_at,duration_seconds,duration_months,month_anchor_day,binding_limit,seat_limit,entitlements
 FROM license_registry
 WHERE space_id=? AND product_id=? AND id=? AND status!='cleaned'`,
		space, ref.ProductID, ref.ID), now)
}

func (s *Service) Search(ctx context.Context, q api.LicenseQuery) (api.LicensePage, error) {
	out := api.LicensePage{Items: []api.License{}}
	q.Match = strings.TrimSpace(q.Match)
	if (q.ProductID == "") != q.AllProducts || q.Overview && q.Archived || len(q.Match) > 64 || q.Limit < 1 || q.Limit > 100 || q.Offset < 0 ||
		!slices.Contains([]string{"", "inactive", "active", "expired", "revoked", "banned"}, q.State) {
		return out, access.ErrInvalid
	}
	// Read the list and any expanded totals from the same snapshot, without
	// blocking the writer used by incoming heartbeats. Keep the space gate.
	err := s.LocalRead(ctx, "licenses.search", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Bus.RequireSpace(ctx, tx, a.Space); err != nil {
			return err
		}
		var allow access.Filter
		if q.AllProducts {
			var err error
			allow, err = s.ScopeFilter(ctx, tx, "licenses.read")
			if err != nil {
				return err
			}
		} else if err := s.Demand(ctx, tx, "licenses.read", products.Scope(q.ProductID)); err != nil {
			return err
		}
		now := s.Bus.Now().UnixMilli()
		out.AsOf = now
		rows, err := tx.QueryContext(ctx, `SELECT id,product_id,revision,generation,status,key_version,hint,issued_at,changed_at,activated_at,
 expires_at,archived_at,duration_seconds,duration_months,month_anchor_day,binding_limit,seat_limit,entitlements
 FROM license_registry
 WHERE space_id=? AND (? OR product_id=?) AND status!='cleaned' AND (archived_at>0)=?
 AND (instr(id,?)>0 OR instr(hint,?)>0) ORDER BY issued_at DESC,id`, a.Space, q.AllProducts, q.ProductID, q.Archived, q.Match, q.Match)
		if err != nil {
			return err
		}
		defer rows.Close()
		var batch []api.License
		var nodes map[string]struct{}
		if q.Overview {
			out.Overview = &api.LicenseOccupancy{}
			nodes = map[string]struct{}{}
		}
		flush := func() error {
			if err := s.usage(ctx, tx, a.Space, batch, now, nodes); err != nil {
				return err
			}
			for i, v := range batch {
				out.Overview.Bound += v.Bound
				out.Overview.Occupied += v.Occupied
				if v.State == "active" && v.Terms.SeatLimit > 0 && v.Occupied >= v.Terms.SeatLimit {
					out.Overview.Full++
				}
				if out.Total-len(batch)+i >= q.Offset && len(out.Items) < q.Limit {
					out.Items = append(out.Items, v)
				}
			}
			batch = batch[:0]
			return nil
		}
		for rows.Next() {
			v, err := read(rows, now)
			if err != nil {
				return err
			}
			if q.AllProducts && (allow == nil || !allow(products.Scope(v.ProductID))) {
				continue
			}
			if q.State != "" && v.State != q.State {
				continue
			}
			out.Total++
			if q.Overview {
				batch = append(batch, v)
				if len(batch) == 128 {
					if err := flush(); err != nil {
						return err
					}
				}
			} else if out.Total > q.Offset && len(out.Items) < q.Limit {
				out.Items = append(out.Items, v)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if q.Overview {
			if err := flush(); err != nil {
				return err
			}
			out.Overview.Nodes = len(nodes)
			return nil
		}
		return s.usage(ctx, tx, a.Space, out.Items, now, nil)
	})
	if err != nil {
		return api.LicensePage{}, err
	}
	return out, nil
}
func (s *Service) Detail(ctx context.Context, ref api.LicenseRef) (api.LicenseDetail, error) {
	var out api.LicenseDetail
	err := s.Run(ctx, "licenses.detail", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Demand(ctx, tx, "licenses.read", products.Scope(ref.ProductID)); err != nil {
			return err
		}
		out.AsOf = s.Bus.Now().UnixMilli()
		v, err := load(ctx, tx, a.Space, ref, out.AsOf)
		if err != nil {
			return err
		}
		out.License = v
		// Only active, stopped grants with all three denials confirmed can
		// create this immutable inventory receipt.
		old := api.LicenseCutover{PreviousState: "active", RegistrationDenied: true, HeartbeatDenied: true, RenewalDenied: true}
		// Read the original event independently of the most recent 100.
		// A missing event must not hide the legacy record or let a renewal
		// stand in for the first deadline.
		// Legacy SQLite tables are not STRICT. An unreadable numeric value
		// must suppress the receipt, not break the entire detail page. Use
		// the same check if that first event is still in the recent list.
		var issued api.LicenseEvent
		err = tx.QueryRowContext(ctx, `SELECT c.reference,c.stopped_at,c.offline_until,c.expires_at,
 COALESCE(e.at,0),COALESCE(e.expires_at,0),COALESCE(e.duration_seconds,0),COALESCE(e.duration_months,0)
 FROM license_cutovers c LEFT JOIN license_events e
 ON e.space_id=c.space_id AND e.license_id=c.license_id AND e.revision=1 AND e.action='licenses.issue'
 AND typeof(e.at)='integer' AND typeof(e.expires_at)='integer' AND typeof(e.duration_seconds)='integer' AND typeof(e.duration_months)='integer'
 WHERE c.space_id=? AND c.license_id=?`, a.Space, v.ID).
			Scan(&old.Reference, &old.StoppedAt, &old.OfflineUntil, &old.ExpiresAt, &issued.At, &issued.ExpiresAt, &issued.DurationSeconds, &issued.DurationMonths)
		if err == nil {
			out.Cutover = &old
			out.CutoverReceipt = domain.CutoverReceipt(old, v.IssuedAt, issued)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		out.Bindings, err = s.bindingView(ctx, tx, a.Space, v.ID, out.AsOf)
		if err != nil {
			return err
		}
		for _, b := range out.Bindings {
			if b.SeatUntil > out.AsOf {
				out.Occupied++
			}
		}
		product, err := s.Product(ctx, tx, a.Space, v.ProductID)
		if err != nil {
			return err
		}
		out.GraceEnabled = product.Grace
		recent, err := history(ctx, tx, a.Space, api.LicenseHistoryQuery{LicenseRef: ref, Limit: 100})
		if err != nil {
			return err
		}
		out.Events = recent.Events
		for _, event := range out.Events {
			if event.Action == "licenses.activate" {
				out.ActivationMonths = event.DurationMonths
			}
		}
		if recent.Next != 0 && v.ActivatedAt != 0 && out.ActivationMonths == 0 && out.Cutover == nil {
			// A long renewal history must not hide the initial calendar term.
			err = tx.QueryRowContext(ctx, `SELECT duration_months FROM license_events
 WHERE space_id=? AND license_id=? AND action='licenses.activate'
 AND typeof(duration_months)='integer' ORDER BY revision LIMIT 1`, a.Space, v.ID).Scan(&out.ActivationMonths)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return api.LicenseDetail{}, err
	}
	return out, nil
}
