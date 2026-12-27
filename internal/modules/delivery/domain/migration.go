package domain

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
)

var (
	jobAreas           = []string{"source", "tools", "identity", "workspace", "credentials", "locks", "products", "effects", "plugins", "dependencies", "triggers", "checks"}
	simpleParameter    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,39}$`)
	sensitiveParameter = regexp.MustCompile(`(?i)(token|key|password|passwd|secret|credential|auth|private|^matrestra_|^repository$|^artifact$)`)
	jobNote            = regexp.MustCompile(`^[\p{L}\p{N} _.，。、（）()／/+:：#@-]+$`)
	jobRevision        = regexp.MustCompile(`^[a-f0-9]{40}([a-f0-9]{24})?$`)
	jobDigest          = regexp.MustCompile(`^[a-f0-9]{64}$`)
	credentialLike     = regexp.MustCompile(`(?i)(://|-----BEGIN|bearer\s|\b(password|passwd|token|secret|api[_-]?key|authorization)\s*[:： ]|\b(?:gh[pousr]_|github_pat_|AKIA)[a-z0-9_]+|[A-Za-z0-9_+/-]{40,})`)
)

// Inventory accepts short descriptions and typed input names, never a
// Jenkins export, a command body, a credential value or an executable.
func note(v string, n int) bool {
	return strings.TrimSpace(v) == v && utf8.RuneCountInString(v) <= n && jobNote.MatchString(v) && !credentialLike.MatchString(v) && !secret.MatchString(v)
}

func ValidInventory(v api.JobInventory) bool {
	if !note(v.Name, 80) || !note(v.Owner, 80) || !slices.Contains([]string{"BUILD_ONLY", "BUILD_DISTRIBUTE"}, v.Recipe) || len(v.Facts) != len(jobAreas) || len(v.Parameters) > 12 {
		return false
	}
	if v.Estimate != nil {
		if _, ok := Assess(*v.Estimate, false); !ok {
			return false
		}
	}
	seen := map[string]bool{}
	for _, f := range v.Facts {
		if seen[f.Area] || !slices.Contains(jobAreas, f.Area) || !slices.Contains([]string{"reuse", "rebind", "rewrite", "unsupported"}, f.Mapping) || !note(f.Note, 160) {
			return false
		}
		if f.Area == "credentials" && !slices.Contains([]string{"none", "repository", "connection", "delivery", "repository_connection"}, f.Note) {
			return false
		}
		seen[f.Area] = true
	}
	params := map[string]bool{}
	for _, p := range v.Parameters {
		if !simpleParameter.MatchString(p.Name) || sensitiveParameter.MatchString(p.Name) || params[p.Name] || !slices.Contains([]string{"text", "integer", "boolean"}, p.Kind) {
			return false
		}
		params[p.Name] = true
	}
	return true
}

func InventoryBlockers(v api.JobInventory) []string {
	blockers := []string{}
	if v.Estimate != nil && len(v.Estimate.Products) > 0 && jobCredential(v) {
		blockers = append(blockers, "build_credential")
	}
	for _, f := range v.Facts {
		if f.Mapping == "unsupported" || f.Mapping != "reuse" && !f.Resolved {
			blockers = append(blockers, "fact."+f.Area)
		}
	}
	return blockers
}

func ValidComparison(j api.JobInventory, c api.JobComparison) bool {
	if !objectID.MatchString(c.ArtifactID) || !jobRevision.MatchString(c.Commit) || !Alias(c.Alias) || !jobDigest.MatchString(c.Digest) || c.JenkinsBuild < 1 || !note(c.Report, 240) || len(c.Parameters) != len(j.Parameters) {
		return false
	}
	if j.Recipe == "BUILD_ONLY" && c.DeploymentID != "" || j.Recipe == "BUILD_DISTRIBUTE" && !objectID.MatchString(c.DeploymentID) {
		return false
	}
	values := map[string]string{}
	for _, v := range c.Parameters {
		if !note(v.Value, 64) {
			return false
		}
		values[v.Name] = v.Value
	}
	for _, p := range j.Parameters {
		v, ok := values[p.Name]
		if !ok {
			return false
		}
		switch p.Kind {
		case "integer":
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || strconv.FormatInt(n, 10) != v {
				return false
			}
		case "boolean":
			if v != "true" && v != "false" {
				return false
			}
		}
	}
	return true
}

func ValidCheckpoint(v api.HandoverCheck) bool {
	return v.Stopped && v.Drained && v.Revoked && v.Verified && (jobRevision.MatchString(v.Version) || note(v.Version, 80)) && note(v.Evidence, 200)
}

func NextHandover(state, action string) string {
	switch {
	case state == "ready" && action == "freeze_old":
		return "isolated"
	case state == "isolated" && action == "enable_new":
		return "active"
	case state == "active" && action == "freeze_new":
		return "withdrawing"
	case (state == "isolated" || state == "withdrawing") && action == "restore_old":
		return "restored"
	case state == "restored" && action == "finish":
		return "finished"
	}
	return ""
}
