package domain

import (
	"errors"
	"path"
	"strings"

	"github.com/Yui100901/matrestra/api"
)

// A nil filter is an exact file or directory capture. Only the sole
// directory product "." can opt into whole-workspace collection.
type WorkspaceFilter map[string]bool

var ErrWorkspaceExcluded = errors.New("excluded workspace entry")

func WorkspacePaths(products []api.BuildProduct, exclude []string) (WorkspaceFilter, error) {
	if len(products) != 1 || products[0].Kind != "directory" || products[0].Path != "." {
		if len(exclude) != 0 {
			return nil, ErrFrame
		}
		return nil, nil
	}
	return NewWorkspaceFilter(exclude)
}

func NewWorkspaceFilter(exclude []string) (WorkspaceFilter, error) {
	filter := make(WorkspaceFilter, len(exclude))
	for _, p := range exclude {
		if !Relative(p) || strings.ContainsAny(p, "*?") || secret.MatchString(p) || filter[p] {
			return nil, ErrFrame
		}
		filter[p] = true
	}
	return filter, nil
}

// Call for each directory before descending and each file before opening.
// Framed trees require the parent directory before its children as well.
func (f WorkspaceFilter) Excludes(relative string) bool {
	if f == nil {
		return false
	}
	if f[relative] {
		return true
	}
	base := strings.ToLower(path.Base(relative))
	switch base {
	case ".git", ".lfsconfig", ".veyops", ".matrestra", ".env":
		return true
	}
	return strings.HasPrefix(base, ".env.")
}
