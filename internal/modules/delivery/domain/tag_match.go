package domain

import (
	"regexp"
	"strings"

	"github.com/Yui100901/matrestra/api"
)

// Match the Veyops selector grammar. Prefixes are literal. Operators never
// supply regular expressions. A version may have a single lower-case v.
const releaseNumber = `(0|[1-9][0-9]*)`
const releasePart = `(` + releaseNumber + `|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*)`

var versionTag = regexp.MustCompile(`^v?` + releaseNumber + `\.` + releaseNumber + `\.` + releaseNumber +
	`(-` + releasePart + `(\.` + releasePart + `)*)?(\+[0-9a-zA-Z-]+(\.[0-9a-zA-Z-]+)*)?$`)

func ValidTagPattern(pattern string) bool {
	if pattern == "SEMVER" {
		return true
	}
	prefix, ok := strings.CutSuffix(pattern, "*")
	return ok && !strings.HasPrefix(prefix, "refs/") && ValidRef("tag", prefix+"x")
}

func matchTag(pattern, name string) bool {
	if !ValidTagPattern(pattern) || !ValidRef("tag", name) {
		return false
	}
	if pattern == "SEMVER" {
		return versionTag.MatchString(name)
	}
	return strings.HasPrefix(name, strings.TrimSuffix(pattern, "*"))
}

// Tag is always a concrete name. After may identify the annotated tag object
// or its peeled commit and must be checked against the fetched tag itself.
type PushEvent struct {
	Alias string
	Tag   string
	After string
}

func selectRef(repo api.RepoSpec, pattern, ref string) (PushEvent, bool) {
	selected := PushEvent{Alias: repo.Alias}
	tag, tagged := strings.CutPrefix(ref, "refs/tags/")
	if pattern != "" {
		selected.Tag = tag
		return selected, tagged && repo.Kind != "sha" && matchTag(pattern, tag)
	}
	if repo.Kind == "tag" {
		selected.Tag = tag
		return selected, tagged && tag == repo.Ref && ValidRef("tag", tag)
	}
	return selected, repo.Kind == "branch" && ref == "refs/heads/"+repo.Ref
}
