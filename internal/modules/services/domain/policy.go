package domain

import (
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
)

func label(v string) bool {
	return v != "" && utf8.RuneCountInString(v) <= 80 && strings.TrimSpace(v) == v && strings.IndexFunc(v, unicode.IsControl) < 0
}

func ValidURL(raw, scheme string) bool {
	if (scheme != "http" && scheme != "https") || len(raw) > 1024 || strings.ContainsAny(raw, "\\?#") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != scheme || u.User != nil || u.Hostname() == "" || strings.Contains(u.Hostname(), "%") || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	return true
}

// A retained address ID may change thresholds, never the observation source.
func Valid(p, old api.ServicePolicy, installed func(string) bool) bool {
	if !label(p.Name) || !label(p.Owner) || p.IntervalSeconds < 10 || p.IntervalSeconds > 86400 || p.Failures < 1 || p.Failures > 100 ||
		len(p.Addresses) == 0 || len(p.Addresses) > 8 {
		return false
	}
	if p.WindowStart != 0 || p.WindowEnd != 0 {
		if p.WindowStart <= 0 || p.WindowEnd <= p.WindowStart || p.WindowEnd > 253402300799999 {
			return false
		}
	}
	previous := map[string]api.ServiceAddress{}
	for _, v := range old.Addresses {
		previous[v.ID] = v
	}
	seen := map[string]bool{}
	for _, v := range p.Addresses {
		if v.ID != "" {
			prior, found := previous[v.ID]
			if !found || prior.Source != v.Source || prior.Target != v.Target {
				return false
			}
			delete(previous, v.ID)
		}
		if !label(v.Label) || seen[v.Source+"\x00"+v.Target] || v.TimeoutMS < 100 || v.TimeoutMS > 10000 || v.LatencyMS < 0 || v.LatencyMS > v.TimeoutMS {
			return false
		}
		seen[v.Source+"\x00"+v.Target] = true
		switch v.Source {
		case "http", "https":
			if v.SourceRevision != 0 || !ValidURL(v.Target, v.Source) || v.ExpectedStatus < 100 || v.ExpectedStatus > 599 || v.WarnDays < 0 || v.WarnDays > 365 || v.Source == "http" && v.WarnDays != 0 {
				return false
			}
		case "ssh", "container", "device":
			if !installed(v.Source) && v.ID == "" || !label(v.Target) || v.ExpectedStatus != 0 || v.WarnDays != 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func Muted(p api.ServicePolicy, at int64) bool { return p.WindowStart <= at && at < p.WindowEnd }

// Advance coalesces all failures for one address into a single incident.
// A nil sample reconciles the maintenance boundary without incrementing it.
func Advance(p api.ServicePolicy, i api.ServiceIncident, sample *api.ServiceObservation, now int64) (api.ServiceIncident, string) {
	if sample != nil && sample.Quality == "unavailable" {
		return i, ""
	}
	if sample != nil && sample.Cause == "" {
		if i.Count == 0 {
			return i, ""
		}
		i.State, i.ClosedAt = "recovered", now
		return i, "recovered"
	}
	was := i.State
	if sample != nil {
		i.Count++
		i.Target, i.Cause = sample.Target, sample.Cause
		if i.Count == 1 {
			i.OpenedAt = now
		}
	}
	if i.Count == 0 {
		return i, ""
	}
	switch {
	case i.Count < p.Failures && was != "open" && was != "muted":
		i.State = "pending"
	case Muted(p, now):
		i.State = "muted"
	default:
		i.State = "open"
	}
	if was == i.State {
		return i, ""
	}
	return i, i.State
}
