package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const networkAction = "services.networks_apply"

type networkPlan struct {
	Subject   access.Subject
	Revision  int64
	Installed []netip.Prefix
	Stamp     string
	Impact    api.ServiceNetworkImpact
}

func affectedLocation(p api.ServicePolicy, a api.ServiceAddress, current, next, installed []netip.Prefix) (api.ServiceNetworkLocation, bool) {
	if a.Source != "http" && a.Source != "https" {
		return api.ServiceNetworkLocation{}, false
	}
	u, err := url.Parse(a.Target)
	if err != nil || u.Hostname() == "" {
		return api.ServiceNetworkLocation{}, false
	}
	v := api.ServiceNetworkLocation{ID: p.ID, Service: p.Name, Revision: p.Revision, AddressID: a.ID, Label: a.Label, Host: u.Hostname()}
	ip, err := netip.ParseAddr(v.Host)
	if err != nil {
		// No DNS queries in a read-only preview. A later resolution can
		// differ, so a host name is never presented as a definite change.
		v.Effect = "resolve"
		return v, true
	}
	matches := func(prefix netip.Prefix) bool { return prefix.Contains(ip.Unmap()) }
	before, after := slices.ContainsFunc(current, matches), slices.ContainsFunc(next, matches)
	if before == after {
		return v, false
	}
	switch {
	case slices.ContainsFunc(installed, matches):
		v.Effect = "preset"
	case after:
		v.Effect = "allow"
	default:
		v.Effect = "deny"
	}
	return v, true
}

func (s *Service) networkPlan(ctx context.Context, tx *sql.Tx, a access.Subject, in api.ServiceNetworkChange) (networkPlan, error) {
	plan := networkPlan{Subject: a, Revision: in.Revision, Installed: s.Direct.Allowed}
	if s.Bus.Require(ctx, tx, "services") != nil {
		return plan, access.ErrDenied
	}
	current, err := s.networkPolicy(ctx, tx, a.Space)
	if err != nil {
		return plan, err
	}
	if current.Revision != in.Revision {
		return plan, access.ErrConflict
	}
	old, err := approvedNetworks(current.Networks)
	if err != nil {
		return plan, err
	}
	next, err := approvedNetworks(in.Networks)
	if err != nil {
		return plan, err
	}
	impact := api.ServiceNetworkImpact{Added: []string{}, Removed: []string{}, Overlaps: []string{}, Networks: []string{}, Locations: []api.ServiceNetworkLocation{}}
	for _, n := range next {
		impact.Networks = append(impact.Networks, n.String())
		if !slices.Contains(old, n) {
			impact.Added = append(impact.Added, n.String())
		}
		if slices.ContainsFunc(plan.Installed, n.Overlaps) {
			impact.Overlaps = append(impact.Overlaps, n.String())
		}
	}
	for _, n := range old {
		if !slices.Contains(next, n) {
			impact.Removed = append(impact.Removed, n.String())
		}
	}
	if len(impact.Added)+len(impact.Removed) == 0 {
		return plan, access.ErrInvalid
	}
	plan.Impact = impact
	plan.Stamp, err = s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: "platform.modules"})
	if err != nil {
		return plan, err
	}
	allow, err := s.ScopeFilter(ctx, tx, "services.read")
	if errors.Is(err, access.ErrDenied) {
		return plan, nil
	}
	if err != nil {
		return plan, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT policy FROM service_records WHERE space_id=? ORDER BY id", a.Space)
	if err != nil {
		return plan, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var service api.ServicePolicy
		if err = rows.Scan(&raw); err != nil {
			return plan, err
		}
		if err = json.Unmarshal(raw, &service); err != nil {
			return plan, err
		}
		if !allow(contract.Scope(service.ID)) {
			continue
		}
		for _, address := range service.Addresses {
			if item, ok := affectedLocation(service, address, old, next, plan.Installed); ok {
				plan.Impact.Locations = append(plan.Impact.Locations, item)
			}
		}
	}
	return plan, rows.Err()
}

func (s *Service) PreviewNetworks(ctx context.Context, in api.ServiceNetworkChange) (api.ServiceNetworkImpact, error) {
	var out api.ServiceNetworkImpact
	ticket, err := s.Acknowledge(ctx, networkAction, "platform.modules", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		plan, err := s.networkPlan(ctx, tx, a, in)
		if err != nil {
			return nil, err
		}
		out = plan.Impact
		return plan, nil
	})
	if err != nil {
		return api.ServiceNetworkImpact{}, err
	}
	out.Token = ticket.Token
	return out, nil
}
