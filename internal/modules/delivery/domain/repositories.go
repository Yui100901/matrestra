package domain

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
)

var alias = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
var commit = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
var ref = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_./+-]{0,159}$`)

func SHA(v string) bool   { return commit.MatchString(v) && strings.Trim(v, "0") != "" }
func Alias(v string) bool { return alias.MatchString(v) }
func Relative(p string) bool {
	if len(p) > 512 || !utf8.ValidString(p) || p == "" || path.IsAbs(p) || path.Clean(p) != p || strings.ContainsAny(p, "\\:") || strings.IndexFunc(p, unicode.IsControl) >= 0 {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part == "." || part == ".." || strings.HasSuffix(part, ".") || strings.TrimSpace(part) != part || strings.EqualFold(part, ".git") || strings.EqualFold(part, ".lfsconfig") {
			return false
		}
	}
	return true
}
func ValidRef(kind, name string) bool {
	if kind == "sha" {
		return SHA(name)
	}
	if kind != "branch" && kind != "tag" || !ref.MatchString(name) || strings.Contains(name, "..") || strings.HasSuffix(name, ".") {
		return false
	}
	for _, segment := range strings.Split(name, "/") {
		if segment == "" || strings.HasPrefix(segment, ".") || strings.HasSuffix(segment, ".lock") {
			return false
		}
	}
	return true
}
func Overlap(a, b string) bool {
	a, b = strings.ToLower(a)+"/", strings.ToLower(b)+"/"
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}
func ValidSet(v api.RepoSet) bool {
	if v.ProjectID == "" || len(v.Items) > 8 {
		return false
	}
	for i, r := range v.Items {
		if !Alias(r.Alias) || !Alias(r.Origin) || !ValidRef(r.Kind, r.Ref) || !Relative(r.Directory) || len(r.Directory) > 128 || len(r.Submodules) > 8 {
			return false
		}
		if r.Version < 0 || (r.CredentialID == "") != (r.Version == 0) {
			return false
		}
		if slices.ContainsFunc(v.Items[:i], func(old api.RepoSpec) bool { return old.Alias == r.Alias || Overlap(old.Directory, r.Directory) }) {
			return false
		}
		for j, m := range r.Submodules {
			if !Relative(m.Path) || !Alias(m.Origin) || slices.ContainsFunc(r.Submodules[:j], func(old api.RepoModule) bool { return Overlap(m.Path, old.Path) }) {
				return false
			}
		}
	}
	return true
}
