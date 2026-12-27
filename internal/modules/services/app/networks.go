package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/services/probe"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// The console extends the HTTP monitor only to private IPv4 destinations.
// Requiring an explicit network address avoids silently widening a host entry.
func approvedNetworks(raw []string) ([]netip.Prefix, error) {
	if raw == nil || len(raw) > 128 {
		return nil, access.ErrInvalid
	}
	out := make([]netip.Prefix, 0, len(raw))
	for _, item := range raw {
		item = strings.TrimSpace(item)
		if !strings.Contains(item, "/") {
			item += "/32"
		}
		p, err := netip.ParsePrefix(item)
		if err != nil || p.Masked() != p || !p.Addr().Is4() || !p.Addr().IsPrivate() {
			return nil, access.ErrInvalid
		}
		// A base inside RFC 1918 does not by itself guarantee that every
		// member of the proposed range is private.
		a := p.Addr().As4()
		minBits := map[byte]int{10: 8, 172: 12, 192: 16}[a[0]]
		if minBits == 0 || p.Bits() < minBits || slices.ContainsFunc(out, p.Overlaps) {
			return nil, access.ErrInvalid
		}
		out = append(out, p)
	}
	return out, nil
}

func (s *Service) networkPolicy(ctx context.Context, tx *sql.Tx, space string) (api.ServiceNetworks, error) {
	p := api.ServiceNetworks{Networks: []string{}, Installed: len(s.Direct.Allowed)}
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT revision,networks FROM service_networks WHERE space_id=?", space).Scan(&p.Revision, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	err = json.Unmarshal(raw, &p.Networks)
	return p, err
}

// NetworkCount backs module diagnostics even when the feature is disabled.
func (s *Service) NetworkCount(ctx context.Context, tx *sql.Tx, space string) (int, error) {
	p, err := s.networkPolicy(ctx, tx, space)
	return len(p.Networks) + p.Installed, err
}

func (s *Service) Networks(ctx context.Context) (api.ServiceNetworks, error) {
	var out api.ServiceNetworks
	err := s.Run(ctx, "services.networks", "platform.modules", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if s.Bus.Require(ctx, tx, "services") != nil {
			return access.ErrDenied
		}
		var err error
		out, err = s.networkPolicy(ctx, tx, a.Space)
		return err
	})
	return out, err
}

func (s *Service) ApplyNetworks(ctx context.Context, in api.ServiceNetworkChange) (api.ServiceNetworks, error) {
	var out api.ServiceNetworks
	err := s.Run(ctx, "services.networks_apply", "platform.modules", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if s.Bus.Require(ctx, tx, "services") != nil {
			return access.ErrDenied
		}
		current, err := s.networkPolicy(ctx, tx, a.Space)
		if err != nil {
			return err
		}
		if current.Revision != in.Revision {
			return access.ErrConflict
		}
		prefixes, err := approvedNetworks(in.Networks)
		if err != nil {
			return err
		}
		out = api.ServiceNetworks{Networks: []string{}, Revision: current.Revision + 1, Installed: current.Installed}
		for _, p := range prefixes {
			out.Networks = append(out.Networks, p.String())
		}
		raw, err := json.Marshal(out.Networks)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO service_networks(space_id, revision, networks) VALUES(?,?,?)
 ON CONFLICT(space_id) DO UPDATE SET revision=excluded.revision, networks=excluded.networks`, a.Space, out.Revision, raw); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "services.networks_apply", strconv.FormatInt(out.Revision, 10))
	})
	return out, err
}

func (s *Service) directForSpace(ctx context.Context, tx *sql.Tx, space string) (probe.HTTP, int64, error) {
	p, err := s.networkPolicy(ctx, tx, space)
	if err != nil {
		return probe.HTTP{}, 0, err
	}
	prefixes, err := approvedNetworks(p.Networks)
	if err != nil {
		return probe.HTTP{}, 0, err
	}
	h := s.Direct
	h.Allowed = slices.Concat(h.Allowed, prefixes)
	return h, p.Revision, nil
}
