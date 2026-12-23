package domain

import (
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
)

var dnsLabel = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

func host(name string) bool {
	if addr, err := netip.ParseAddr(name); err == nil {
		return addr.Zone() == ""
	}
	if len(name) == 0 || len(name) > 253 {
		return false
	}
	for _, part := range strings.Split(name, ".") {
		if !dnsLabel.MatchString(part) {
			return false
		}
	}
	return true
}

// Endpoint IDs are issued by the server. A change may retain an existing
// ID only if it already belongs to this node. Addresses have no authority.
func Endpoints(schema api.NodeSchema, old, next []api.NodeEndpoint) bool {
	if next == nil || len(next) > 32 {
		return false
	}
	defined := map[string]bool{}
	for _, p := range schema.Properties {
		defined["property."+p.Key] = true
	}
	for _, e := range schema.Events {
		defined["event."+e.Key] = true
	}
	for _, a := range schema.Actions {
		defined["action."+a.Key] = true
	}
	ids := map[string]bool{}
	for _, e := range old {
		ids[e.ID] = true
	}
	labels := map[string]bool{}
	for _, e := range next {
		if e.ID != "" {
			if !ids[e.ID] {
				return false
			}
			delete(ids, e.ID)
		}
		if !Name(e.Label) || labels[e.Label] || !host(e.Host) || e.Port < 1 || e.Port > 65535 ||
			!slices.Contains([]string{"https", "wss", "mqtts", "ssh", "tcp"}, e.Transport) || e.Capabilities == nil {
			return false
		}
		labels[e.Label] = true
		seen := map[string]bool{}
		for _, k := range e.Capabilities {
			if !defined[k] || seen[k] {
				return false
			}
			seen[k] = true
		}
	}
	return true
}
