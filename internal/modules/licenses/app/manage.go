package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/licenses/domain"
	products "github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

var requestID = regexp.MustCompile(`^[a-zA-Z0-9_-]{12,96}$`)

func permission(action string) string {
	switch action {
	case "issue", "renew", "shorten", "revoke", "ban", "archive", "cleanup", "transfer", "limits", "entitlements", "reconfirm":
		return "licenses." + action
	case "unbind":
		return "licenses.transfer"
	case "restore":
		return "licenses.revoke"
	case "unban":
		return "licenses.ban"
	case "unarchive", "archive_batch":
		return "licenses.archive"
	}
	return ""
}
func valid(c api.LicenseChange) bool {
	if permission(c.Action) == "" || !requestID.MatchString(c.RequestID) || c.ProductID == "" {
		return false
	}
	if c.Cutover != nil && (c.Action != "issue" || c.Count != 1 || c.Terms == nil || c.Terms.DurationSeconds != 0 || c.Terms.DurationMonths != 0) {
		return false
	}
	if c.Action != "renew" && c.Action != "shorten" && (c.Seconds != 0 || c.Months != 0) {
		return false
	}
	if (c.Action == "entitlements") != (c.Entitlements != nil) || c.Action == "entitlements" && (len(c.Entitlements) == 0 || len(c.Entitlements) > 128) {
		return false
	}
	if (c.Action == "limits") != (c.Limits != nil) || (c.Action == "transfer" || c.Action == "unbind") != (c.BindingID != "") || (c.Action == "transfer") != (c.Destination != "") {
		return false
	}
	if c.Action == "archive_batch" {
		return c.ID == "" && c.Revision == 0 && c.Count == 0 && c.Terms == nil && c.Before > 0 &&
			(c.ArchiveBatch == nil || len(c.ArchiveBatch.Entries) > 0 && len(c.ArchiveBatch.Entries) <= archiveLimit)
	}
	if c.IncludeRevoked || c.ArchiveBatch != nil {
		return false
	}
	if c.Action == "issue" {
		return c.ID == "" && c.Revision == 0 && c.Count >= 1 && c.Count <= 1000 && c.Terms != nil && c.Before == 0
	}
	if c.ID == "" || c.Revision < 1 || c.Count != 0 || c.Terms != nil {
		return false
	}
	switch c.Action {
	case "renew", "shorten":
		return domain.ValidDuration(c.Seconds, c.Months) && c.Before == 0
	case "cleanup":
		return c.Before > 0
	default:
		return c.Before == 0
	}
}

// Never bind a confirmation to a preview's wall clock. The command, current
// state (including expiry class), revisions and affected references are stable
// across review and apply. The actual deadline uses the commit transaction.
type decision struct {
	bindingPlan
	Change          api.LicenseChange
	Current         *api.License
	ProductRevision int64
	NextState       string
	// An expired term restarts at commit. A new local day can change the
	// calendar anniversary and the actual length of the purchased months.
	RenewalDay int `json:",omitempty"`
}
type operation struct {
	decision
	batch            *api.LicenseArchiveBatch
	archives         []operation
	terms            api.LicenseTerms
	next             *api.License
	now              int64
	request, command [32]byte
	receipt          *api.LicenseResult
}

func (s *Service) inspect(ctx context.Context, tx *sql.Tx, a access.Subject, c api.LicenseChange) (operation, error) {
	o := operation{decision: decision{Change: c, bindingPlan: bindingPlan{
		Affected: []string{}, OverLimit: []string{}, Occupied: []string{}, Displaced: []string{},
	}}}
	if !valid(c) {
		return o, access.ErrInvalid
	}
	if err := s.Demand(ctx, tx, permission(c.Action), products.Scope(c.ProductID)); err != nil {
		return o, err
	}
	if c.Action == "archive_batch" {
		if err := s.Demand(ctx, tx, "licenses.read", products.Scope(c.ProductID)); err != nil {
			return o, err
		}
	}
	o.now = s.Bus.Now().UnixMilli()
	raw, err := json.Marshal(c)
	if err != nil {
		return o, err
	}
	o.request = sha256.Sum256([]byte(c.RequestID))
	o.command = sha256.Sum256(raw)
	var prior, receipt []byte
	err = tx.QueryRowContext(ctx, `SELECT command_hash,receipt FROM license_operations
 WHERE space_id=? AND principal=? AND request_hash=?`, a.Space, a.Principal, o.request[:]).Scan(&prior, &receipt)
	if err == nil {
		if subtle.ConstantTimeCompare(prior, o.command[:]) != 1 {
			return o, access.ErrConflict
		}
		var r api.LicenseResult
		if err := json.Unmarshal(receipt, &r); err != nil {
			return o, err
		}
		r.Keys = nil
		r.Repeated = true
		o.receipt = &r
		return o, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return o, err
	}
	if c.Action == "archive_batch" {
		err := s.planArchives(ctx, tx, a.Space, &o)
		return o, err
	}
	if c.Action == "issue" {
		p, err := s.Product(ctx, tx, a.Space, c.ProductID)
		if err != nil {
			return o, err
		}
		// Leave the reviewed request intact. The server recomputes remaining
		// time at each stage, after checking for an idempotent receipt.
		o.terms = *c.Terms
		if old := c.Cutover; old != nil {
			o.terms.DurationSeconds = domain.Remaining(*old, o.now)
			if o.terms.DurationSeconds == 0 {
				return o, access.ErrInvalid
			}
			var exists bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM license_cutovers WHERE space_id=? AND reference=?)`, a.Space, old.Reference).Scan(&exists); err != nil {
				return o, err
			}
			if exists {
				return o, access.ErrConflict
			}
		}
		if !domain.Valid(p, o.terms, o.now) {
			return o, access.ErrInvalid
		}
		o.ProductRevision = p.Revision
		return o, nil
	}
	v, err := load(ctx, tx, a.Space, api.LicenseRef{ProductID: c.ProductID, ID: c.ID}, o.now)
	if err != nil {
		return o, err
	}
	if v.Revision != c.Revision {
		return o, access.ErrConflict
	}
	if c.Action == "entitlements" {
		p, err := s.Product(ctx, tx, a.Space, c.ProductID)
		if err != nil {
			return o, err
		}
		if !domain.ValidEntitlements(p, c.Entitlements) {
			return o, access.ErrInvalid
		}
		o.ProductRevision = p.Revision
	}
	next, ok := domain.Change(v, c, o.now)
	if !ok {
		return o, access.ErrConflict
	}
	o.Current = &v
	o.next = &next
	// A delayed shortening can cross from keeping access to immediate expiry.
	o.NextState = next.State
	if c.Months > 0 && v.State == "expired" {
		o.RenewalDay = next.MonthAnchorDay
	}
	if err := planDisplacement(ctx, tx, a.Space, &o); err != nil {
		return o, err
	}
	if err := s.planBindings(ctx, tx, a.Space, &o); err != nil {
		return o, err
	}
	return o, nil
}

func (s *Service) Preview(ctx context.Context, c api.LicenseChange) (api.LicenseImpact, error) {
	var out api.LicenseImpact
	err := s.Run(ctx, "licenses.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		o, err := s.inspect(ctx, tx, a, c)
		if err != nil {
			return err
		}
		out = api.LicenseImpact{
			ArchiveBatch: o.batch,
			Affected:     o.Affected, OverLimit: o.OverLimit, Occupied: o.Occupied, Displaced: o.Displaced,
			Current: o.Current, Next: o.next, ProductRevision: o.ProductRevision,
			AsOf: o.now, Repeated: o.receipt != nil,
		}
		if o.Destination != nil {
			out.DestinationRevision = o.Destination.Revision
			out.DeviceRevision = o.DeviceRevision
		}
		if c.Cutover != nil {
			out.CutoverSeconds = o.terms.DurationSeconds
		}
		return nil
	})
	return out, err
}

func (s *Service) Review(ctx context.Context, in api.LicenseReview) (api.Ticket, error) {
	if !valid(in.Change) || in.Change.Action == "archive_batch" && in.Change.ArchiveBatch == nil {
		return api.Ticket{}, access.ErrInvalid
	}
	op := "licenses." + in.Change.Action
	inspect := func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		o, err := s.inspect(ctx, tx, a, in.Change)
		if err != nil {
			return nil, err
		}
		if o.receipt != nil || len(o.OverLimit) > 0 {
			return nil, access.ErrConflict
		}
		return o.decision, nil
	}
	if in.Change.Action != "issue" {
		return s.Acknowledge(ctx, op, "", inspect)
	}
	// Only issuing (including a cutover) exposes a redeemable key. Reject
	// invalid terms, denied access and public receipt retries before proof.
	impact, err := s.Preview(ctx, in.Change)
	if err != nil {
		return api.Ticket{}, err
	}
	if impact.Repeated {
		return api.Ticket{}, access.ErrConflict
	}
	return s.Confirm(ctx, in.Proof, op, "", inspect)
}

func (s *Service) Apply(ctx context.Context, in api.ApplyLicense) (api.LicenseResult, error) {
	var out api.LicenseResult
	if in.Change.Action == "archive_batch" && in.Change.ArchiveBatch == nil {
		return out, access.ErrInvalid
	}
	err := s.Run(ctx, "licenses.apply", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		o, err := s.inspect(ctx, tx, a, in.Change)
		if err != nil {
			return err
		}
		// A retry still needs the current permission. A consumed token can only
		// retrieve the public receipt, never initiate another effect or reveal keys.
		if o.receipt != nil {
			out = *o.receipt
			return nil
		}
		if len(o.OverLimit) > 0 {
			return access.ErrConflict
		}
		op := "licenses." + in.Change.Action
		if in.Change.Action == "issue" {
			if err := s.Consume(ctx, tx, in.Token, op, o.decision); err != nil {
				return err
			}
			out, err = s.issue(ctx, tx, a, o)
		} else {
			if err := s.ConsumeImpact(ctx, tx, in.Token, op, o.decision); err != nil {
				return err
			}
			out, err = s.applyChanges(ctx, tx, a, o)
		}
		if err != nil {
			return err
		}
		// Serialize an allowlist so future response fields are never persisted
		// implicitly. In particular, the one-time plaintext is absent.
		receipt, err := json.Marshal(api.LicenseResult{IDs: out.IDs, Revision: out.Revision})
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO license_operations(space_id,principal,request_hash,command_hash,receipt,at)
 VALUES(?,?,?,?,?,?)`, a.Space, a.Principal, o.request[:], o.command[:], receipt, o.now)
		return err
	})
	if err != nil {
		return api.LicenseResult{}, err
	}
	return out, nil
}
