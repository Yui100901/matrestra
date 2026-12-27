package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/modules/products/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type decision struct {
	Change  api.ProductChange
	Impact  api.ProductImpact
	Install api.Installation
}

// A draft cannot publish, schedule or change an installation. Other actions
// still need a ticket even when no installations currently exist.
func (x decision) directSave() bool {
	return len(x.Impact.Affected) == 0 && slices.Contains([]string{"create", "rename", "draft"}, x.Change.Action)
}

func permission(action string) string {
	switch action {
	case "create":
		return "products.create"
	case "draft", "schedule", "cancel", "publish", "disable", "restore", "deprecate":
		return "products.publish"
	case "rename", "policy", "minimum", "pause", "resume":
		return "products.policy"
	case "install", "upgrade", "uninstall":
		return "products.install"
	}
	return ""
}

func validChange(c api.ProductChange) bool {
	if permission(c.Action) == "" || c.Revision < 0 {
		return false
	}
	if c.Action == "create" {
		if c.ID != "" || c.Revision != 0 {
			return false
		}
	} else if c.ID == "" || c.Revision < 1 {
		return false
	}
	if c.Action == "create" || c.Action == "rename" {
		if !domain.Name(c.Name) {
			return false
		}
	} else if c.Name != "" {
		return false
	}
	if c.Action == "policy" {
		if !domain.Features(c.Features) {
			return false
		}
	} else if len(c.Features) != 0 || c.Grace {
		return false
	}
	if c.Action == "draft" {
		if !domain.Name(c.Label) {
			return false
		}
	} else if c.Label != "" {
		return false
	}
	if (c.Action == "schedule") != (c.ScheduledAt != 0) || (c.Action == "install") != (c.DeviceID != "") ||
		(c.Action == "upgrade" || c.Action == "uninstall") != (c.InstallationID != "") {
		return false
	}
	needsRelease := slices.Contains([]string{"publish", "schedule", "cancel", "disable", "restore", "deprecate", "install", "upgrade"}, c.Action)
	return c.Action == "minimum" || needsRelease == (c.ReleaseID != "")
}

func version(d api.ProductDetail, id string) api.Release {
	for _, v := range d.Releases {
		if v.ID == id {
			return v
		}
	}
	return api.Release{}
}

// Check after authorization so an unauthorized caller cannot probe names.
// The unique constraint and guarded writes remain authoritative at commit.
func checkName(ctx context.Context, tx *sql.Tx, space, name string) error {
	var taken bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM product_registry WHERE space_id=? AND name=?)", space, name).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return access.ErrConflict
	}
	return nil
}

func (s *Service) inspect(ctx context.Context, tx *sql.Tx, a access.Subject, c api.ProductChange) (decision, error) {
	x := decision{Change: c, Impact: api.ProductImpact{Affected: []string{}, NextRevision: c.Revision + 1}}
	if !validChange(c) {
		return x, access.ErrInvalid
	}
	point := permission(c.Action)
	if c.Action == "create" {
		if err := s.Check(ctx, tx, point); err != nil {
			return x, err
		}
		return x, checkName(ctx, tx, a.Space, c.Name)
	}
	if err := s.Demand(ctx, tx, point, contract.Scope(c.ID)); err != nil {
		return x, err
	}
	d, err := detail(ctx, tx, a.Space, c.ID)
	if err != nil {
		return x, err
	}
	p := d.Product
	if c.Revision != p.Revision {
		return x, access.ErrConflict
	}
	x.Impact.Current = &p
	now := s.Bus.Now().UnixMilli()
	v := version(d, c.ReleaseID)
	if c.ReleaseID != "" && v.ID == "" {
		return x, access.ErrDenied
	}
	switch c.Action {
	case "rename":
		if err := checkName(ctx, tx, a.Space, c.Name); err != nil {
			return x, err
		}
	case "pause":
		if p.State != "active" {
			return x, access.ErrConflict
		}
	case "resume":
		if p.State != "paused" {
			return x, access.ErrConflict
		}
	case "policy":
		x.Impact.RequiresProof = domain.ExpandsAccess(p, c.Features, c.Grace)
		if slices.Equal(p.Features, c.Features) && p.Grace == c.Grace {
			return x, access.ErrConflict
		}
	case "minimum":
		if p.Minimum == c.ReleaseID || c.ReleaseID != "" && v.State != "published" {
			return x, access.ErrConflict
		}
	case "draft":
		for _, r := range d.Releases {
			if r.Label == c.Label {
				return x, access.ErrConflict
			}
		}
	case "schedule":
		if v.State != "draft" || p.State != "active" || c.ScheduledAt <= now || c.ScheduledAt > 253402300799999 {
			return x, access.ErrConflict
		}
	case "cancel":
		if v.State != "scheduled" {
			return x, access.ErrConflict
		}
	case "publish":
		if (v.State != "draft" && v.State != "scheduled") || p.State != "active" {
			return x, access.ErrConflict
		}
	case "disable":
		if v.State != "published" {
			return x, access.ErrConflict
		}
	case "restore":
		if v.State != "disabled" {
			return x, access.ErrConflict
		}
	case "deprecate":
		if v.State != "published" && v.State != "disabled" {
			return x, access.ErrConflict
		}
	case "install", "upgrade", "uninstall":
		err := s.validateInstallation(ctx, tx, a.Space, &x, d, v, now)
		return x, err
	}
	// Only project installation identifiers. The list is deterministic and
	// becomes part of the confirmation together with the product revision.
	for _, i := range d.Installations {
		if i.State != "active" {
			continue
		}
		switch c.Action {
		case "pause", "resume", "policy":
		case "minimum":
			after := p
			after.Minimum = c.ReleaseID
			installed := version(d, i.ReleaseID)
			before := domain.Supported(p, installed, version(d, p.Minimum))
			if domain.Supported(after, installed, v) {
				// Restored installations must not be sent to the invalidator.
				if !before {
					x.Impact.Restored = append(x.Impact.Restored, i.ID)
				}
				continue
			}
			if !before {
				continue
			}
		case "disable", "restore", "deprecate":
			if i.ReleaseID != v.ID {
				continue
			}
		default:
			continue
		}
		x.Impact.Affected = append(x.Impact.Affected, i.ID)
	}
	return x, nil
}

func (s *Service) validateInstallation(ctx context.Context, tx *sql.Tx, space string, x *decision, d api.ProductDetail, v api.Release, now int64) error {
	c := x.Change
	i := api.Installation{DeviceID: c.DeviceID, ProductID: c.ID}
	if c.Action != "install" {
		i, err := Installation(ctx, tx, space, c.InstallationID)
		if err != nil {
			return err
		}
		if i.ProductID != c.ID {
			return access.ErrDenied
		}
		if i.State == "disabled" && c.Action == "uninstall" || i.State == "active" && c.ReleaseID == i.ReleaseID {
			return access.ErrConflict
		}
		x.Install = i
		x.Impact.Affected = []string{i.ID}
	} else {
		x.Install = i
	}
	device, err := s.Device(ctx, tx, space, x.Install.DeviceID)
	if err != nil {
		return err
	}
	n, err := s.Resolve(ctx, tx, space, device.NodeID)
	if err != nil {
		return err
	}
	if err := s.Demand(ctx, tx, "identity.read", nodes.Scope(n.Node)); err != nil {
		return err
	}
	if x.Install.ID != "" && x.Install.NodeID != device.NodeID {
		return access.ErrDenied
	}
	x.Install.NodeID = device.NodeID
	x.Impact.DeviceRevision = device.Revision
	// Only the selected device, after the same identity.read check as the
	// enrollment picker. Bind node renames to both preview and consumption.
	if c.Action == "install" {
		x.Impact.DeviceName = n.Name
		x.Impact.DeviceNodeRevision = n.Revision
	}
	if c.Action == "uninstall" {
		return nil
	}
	if n.TypeID != device.TypeID || n.Version != device.Capability || device.State != "active" &&
		((device.State != "invited" && device.State != "pending") || device.InviteUntil <= now) {
		return access.ErrDenied
	}
	if !domain.Supported(d.Product, v, version(d, d.Product.Minimum)) {
		return access.ErrDenied
	}
	if c.Action == "install" {
		for _, old := range d.Installations {
			if old.DeviceID == device.DeviceID {
				return access.ErrConflict
			}
		}
	}
	return nil
}

func (s *Service) Preview(ctx context.Context, c api.ProductChange) (api.ProductImpact, error) {
	var out api.ProductImpact
	err := s.Run(ctx, "products.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		x, err := s.inspect(ctx, tx, a, c)
		if err == nil {
			out = x.Impact
		}
		return err
	})
	return out, err
}
func (s *Service) Review(ctx context.Context, in api.ProductReview) (api.Ticket, error) {
	impact, err := s.Preview(ctx, in.Change)
	if err != nil {
		return api.Ticket{}, err
	}
	// Older clients still submit ordinary edits for identity verification.
	// Decide the policy branch from current rights, never a client flag.
	op := "products." + in.Change.Action
	current := decision{Change: in.Change, Impact: impact}
	identity := current.directSave() || impact.RequiresProof
	inspect := func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		x, err := s.inspect(ctx, tx, a, in.Change)
		if err != nil {
			return nil, err
		}
		if identity != (x.directSave() || x.Impact.RequiresProof) {
			return nil, access.ErrConflict
		}
		return x, nil
	}
	if identity {
		return s.Confirm(ctx, in.Proof, op, "", inspect)
	}
	return s.Acknowledge(ctx, op, "", inspect)
}
func (s *Service) Apply(ctx context.Context, in api.ApplyProduct) (api.Product, error) {
	var out api.Product
	err := s.Run(ctx, "products.apply", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		x, err := s.inspect(ctx, tx, a, in.Change)
		if err != nil {
			return err
		}
		op := "products." + in.Change.Action
		// Older clients can still review ordinary changes. Never ignore a
		// supplied ticket or allow it to remain valid after a successful write.
		if !x.directSave() && !x.Impact.RequiresProof {
			if err := s.ConsumeImpact(ctx, tx, in.Token, op, x); err != nil {
				return err
			}
		} else if in.Token != "" || x.Impact.RequiresProof {
			if err := s.Consume(ctx, tx, in.Token, op, x); err != nil {
				return err
			}
		}
		id, target, err := s.apply(ctx, tx, a, x)
		if err != nil {
			return err
		}
		if s.InvalidateInstallations != nil && len(x.Impact.Affected) > 0 {
			switch in.Change.Action {
			case "pause", "minimum", "deprecate", "disable", "upgrade", "uninstall":
				if err := s.InvalidateInstallations(ctx, tx, a.Space, x.Impact.Affected); err != nil {
					return err
				}
			}
		}
		if err := s.Audit(ctx, tx, a, op, target); err != nil {
			return err
		}
		out, err = Product(ctx, tx, a.Space, id)
		return err
	})
	if err != nil {
		return api.Product{}, err
	}
	return out, nil
}
