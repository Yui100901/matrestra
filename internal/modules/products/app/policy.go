package app

import (
	"slices"

	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/modules/products/domain"
)

// allows runs only after the identity and release checks. A grant is a
// server-side projection from one live binding, never a union or client input.
func allows(d identity.Subject, x contract.Software, key string, version, now int64, grant *contract.Grant) bool {
	p, i := x.Product, x.Installation
	if d.DeviceID == "" || d.Space == "" || d.SessionID == "" || d.Generation < 1 || d.KeyVersion < 1 || now >= d.IdleUntil ||
		p.ID == "" || p.State != "active" || i.State != "active" || i.ID == "" || i.ProductID != p.ID || i.DeviceID != d.DeviceID || i.NodeID != d.NodeID ||
		x.Release.ID != i.ReleaseID || x.Release.State != "published" || x.Release.ProductID != p.ID || !domain.Features(p.Features) {
		return false
	}
	for _, f := range p.Features {
		if f.Key != key || f.Capability != version {
			continue
		}
		if f.Access == "free" {
			return true
		}
		return grant != nil && grant.Space == d.Space && grant.ProductID == p.ID && grant.InstallationID == i.ID && grant.DeviceID == d.DeviceID &&
			grant.Generation == d.Generation && grant.KeyVersion == d.KeyVersion && grant.ReleaseID == i.ReleaseID && grant.InstallationRevision == i.Revision &&
			now < grant.ExpiresAt && slices.Contains(grant.Entitlements, f.Entitlement) && (f.SeatMode == "binding" || now < grant.SeatUntil)
	}
	return false
}
