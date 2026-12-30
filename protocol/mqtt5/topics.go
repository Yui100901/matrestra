// Package mqtt5 defines the Matrestra MQTT 5 topic and TLS transport profile.
// Identity, authorization and delivery semantics stay in the device protocol.
package mqtt5

import (
	"regexp"
	"strings"

	"github.com/Yui100901/matrestra/protocol/device"
)

const prefix = "matrestra/v1/"

var component = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,80}$`)
var lanes = []string{"session", "reports", "commands", "results"}

// Route is a pair of request and reply topics. Key is the public JWS key
// reference, not an enrollment secret. Link is the clean-session client ID.
type Route struct{ Key, Link, Lane string }

func (r Route) Valid() bool {
	kind, id, ok := strings.Cut(r.Key, ".")
	if !ok || kind != "device" && kind != "enroll" || !component.MatchString(id) || !component.MatchString(r.Link) || kind == "enroll" && r.Lane != "session" {
		return false
	}
	for _, v := range lanes {
		if v == r.Lane {
			return true
		}
	}
	return false
}
func (r Route) topic() string   { return prefix + r.Key + "/" + r.Link + "/" + r.Lane + "/" }
func (r Route) Request() string { return r.topic() + "request" }
func (r Route) Reply() string   { return r.topic() + "reply" }
func Requests() []string {
	var out []string
	for _, v := range lanes {
		out = append(out, prefix+"+/+/"+v+"/request")
	}
	return out
}
func Parse(topic string) (Route, bool) {
	if len(topic) > 256 || !strings.HasPrefix(topic, prefix) {
		return Route{}, false
	}
	p := strings.Split(strings.TrimPrefix(topic, prefix), "/")
	if len(p) != 4 || p[3] != "request" && p[3] != "reply" {
		return Route{}, false
	}
	r := Route{p[0], p[1], p[2]}
	return r, r.Valid()
}
func Lane(q device.Request) string {
	switch q.Operation {
	case "enroll", "probe", "connect", "renew", "disconnect", "activate", "subscription", "heartbeat", "authorize":
		return "session"
	case "property", "event":
		return "reports"
	case "action":
		var a device.ActionRequest
		if device.Decode(q.Body, &a) != nil || !a.Valid() {
			return ""
		}
		if a.Mode == "pull" {
			return "commands"
		}
		return "results"
	}
	return ""
}
func (r Route) Matches(packet []byte) bool {
	v, err := device.Parse(packet)
	if err != nil {
		return false
	}
	kind, id := v.Lookup()
	return r.Valid() && r.Key == kind+"."+id
}
