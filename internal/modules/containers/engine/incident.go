package engine

import (
	"context"
	"net/netip"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

type incidentContainer struct {
	ID    string
	Names []string
	State string
	Ports []struct {
		IP, Type                string
		PrivatePort, PublicPort int
	}
}

// IncidentCatalog reads only the summary of running containers. A port
// published by the engine is not evidence of a process listening on it.
func (c *Client) IncidentCatalog(ctx context.Context) (api.SSHIncidentDocker, error) {
	var rows []incidentContainer
	if c.guard(ctx) != nil || c.read(ctx, "/containers/json", &rows) != nil || rows == nil || c.check(ctx) != nil {
		return api.SSHIncidentDocker{}, ErrReply
	}
	return incidentCatalog(rows), nil
}

func incidentCatalog(rows []incidentContainer) api.SSHIncidentDocker {
	out := api.SSHIncidentDocker{Status: "ready", Items: []api.SSHIncidentContainer{}}
	if len(rows) > 64 {
		rows = rows[:64]
		out.Status, out.Limited = "partial", true
	}
	counts := map[string]int{}
	for _, r := range rows {
		counts[r.ID]++
	}
	budget := 256
	for _, r := range rows {
		if counts[r.ID] != 1 || !domain.ContainerID.MatchString(r.ID) || r.State != "running" {
			out.Status = "partial"
			continue
		}
		item := api.SSHIncidentContainer{ID: r.ID, PIDs: []int{}, Ports: []api.SSHIncidentMapping{}}
		if len(r.Names) > 0 {
			name := strings.TrimPrefix(r.Names[0], "/")
			if domain.Name.MatchString(name) {
				item.Name = sanitize.Redact(name)
			}
		}
		for _, p := range r.Ports {
			if budget == 0 {
				out.Status, out.Limited = "partial", true
				break
			}
			budget--
			if p.Type != "tcp" && p.Type != "udp" && p.Type != "sctp" || p.PrivatePort < 1 || p.PrivatePort > 65535 || p.PublicPort < 0 || p.PublicPort > 65535 {
				out.Status = "partial"
				continue
			}
			m := api.SSHIncidentMapping{Protocol: p.Type, Private: p.PrivatePort, Public: p.PublicPort}
			if p.IP != "" {
				addr, err := netip.ParseAddr(p.IP)
				if err != nil || addr.Zone() != "" || p.PublicPort == 0 {
					out.Status = "partial"
					continue
				}
				m.Address = addr.String()
			}
			item.Ports = append(item.Ports, m)
		}
		out.Items = append(out.Items, item)
	}
	return out
}
