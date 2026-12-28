package domain

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

const (
	MaxHosts      = 32
	MaxBatch      = 8
	MaxConcurrent = 4
)

var ID = constraints.ID

func Relative(p string) bool { return constraints.Relative(p) }

func clean(body string) bool {
	for _, line := range strings.Split(body, "\n") {
		if sanitize.Redact(line) != line {
			return false
		}
	}
	return true
}
func Valid(v api.OpsDefinition, commands []string, lifecycle bool, now time.Time) bool {
	if strings.TrimSpace(v.Name) != v.Name || len(v.Name) == 0 || len(v.Name) > 160 || strings.IndexFunc(v.Name, unicode.IsControl) >= 0 || len(v.Nodes) == 0 || len(v.Nodes) > MaxHosts || v.SnapshotID != "" && !ID.MatchString(v.SnapshotID) || v.Threshold < 1 || v.Threshold > len(v.Nodes) {
		return false
	}
	if segment := v.Segment; segment != nil {
		if v.SnapshotID == "" || !ID.MatchString(segment.GroupID) || !constraints.ValidDigest(segment.Stamp) ||
			segment.Eligible <= MaxHosts || segment.Eligible > 500 || segment.Count != (segment.Eligible+MaxHosts-1)/MaxHosts ||
			segment.Index < 1 || segment.Index > segment.Count || segment.Size != len(v.Nodes) ||
			segment.Size != min(MaxHosts, segment.Eligible-(segment.Index-1)*MaxHosts) ||
			segment.RoundID != "" && (!ID.MatchString(segment.RoundID) || v.Cron != "" || v.ID != "") {
			return false
		}
	}
	seen := map[string]bool{}
	for _, id := range v.Nodes {
		if !ID.MatchString(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	total := 0
	for _, n := range v.Batches {
		if n < 1 || n > MaxBatch {
			return false
		}
		total += n
	}
	if total != len(v.Nodes) {
		return false
	}
	if v.RestoreRun != "" && (!ID.MatchString(v.RestoreRun) || v.ID != "" || v.Revision != 0 || len(v.Nodes) != 1 || v.Kind != "write" || v.Cron != "" || v.Content != "" || v.SnapshotID != "" || !constraints.ValidDigest(v.Baseline)) {
		return false
	}
	if v.Validation != "" && (v.Kind != "write" || v.RestoreRun != "") {
		return false
	}
	if v.Baseline != "" && !constraints.ValidDigest(v.Baseline) {
		return false
	}
	switch v.Kind {
	case "command":
		if !slices.Contains(commands, v.Command) || !ID.MatchString(v.Command) || v.Preset != "" && !ID.MatchString(v.Preset) {
			return false
		}
	case "read", "write":
		if !Relative(v.Path) || !constraints.ValidFile(v.Content, v.Validation) || !clean(v.Content) {
			return false
		}
	case "restart", "offline":
		if !lifecycle || v.Cron != "" {
			return false
		}
	default:
		return false
	}
	if v.Kind != "command" && (v.Command != "" || v.Preset != "") || v.Kind != "read" && v.Kind != "write" && (v.Path != "" || v.Baseline != "") || v.Kind != "write" && v.Content != "" {
		return false
	}
	if v.Cron == "" {
		return v.Zone == "" && v.Missed == ""
	}
	// A dispatched one-time run remains valid for guards and reconciliation
	// after its due instant. New saves separately require a future start.
	_, err := NextStart(v.Cron, v.Zone, now.UnixMilli(), now.UnixMilli())
	return err == nil && (v.Missed == "skip" || v.Missed == "once")
}
func Point(kind string) string {
	switch kind {
	case "read":
		return "ops.file_read"
	case "write":
		return "ops.file_write"
	case "command":
		return "ops.command"
	case "restart", "offline":
		return "ops.lifecycle"
	}
	return ""
}
func Batch(sizes []int, index int) int {
	for i, n := range sizes {
		if index < n {
			return i + 1
		}
		index -= n
	}
	return 0
}

func Eligible(v api.OpsResult, retry bool) bool {
	if retry {
		return v.Status == "failed" && v.Retryable
	}
	return v.Status == "pending"
}

// Next considers only the requested class. A retry never implicitly resumes
// previously untouched hosts.
func Next(items []api.OpsResult, retry bool) []int {
	var out []int
	for i, v := range items {
		if !Eligible(v, retry) {
			continue
		}
		if len(out) > 0 && items[out[0]].Batch != v.Batch {
			break
		}
		out = append(out, i)
	}
	return out
}
func Count(p *api.OpsSummary, results []api.OpsResult) {
	p.Failed, p.Unconfirmed, p.Pending, p.Stopped, p.CommandStops = 0, 0, 0, 0, 0
	for _, v := range results {
		switch v.Status {
		case "pending":
			p.Pending++
		case "unknown":
			p.Unconfirmed++
		case "stopped":
			p.CommandStops++
		case "failed", "blocked", "timeout":
			if v.Status == "blocked" && v.Attempt == 0 && v.Evidence != "" {
				p.Stopped++
			} else {
				p.Failed++
			}
		}
	}
}
func SafeOutput(raw string) string {
	if len(raw) > 16384 {
		return "[输出超限]"
	}
	rows := strings.Split(raw, "\n")
	for i, line := range rows {
		rows[i] = sanitize.Redact(line)
	}
	return strings.Join(rows, "\n")
}
