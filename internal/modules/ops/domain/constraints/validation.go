package constraints

import (
	"path"
	"regexp"
	"strings"
)

var ID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,79}$`)

func Relative(p string) bool {
	if len(p) > 200 || path.IsAbs(p) || path.Clean(p) != p {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if !ID.MatchString(part) {
			return false
		}
	}
	return true
}

// ValidRoot and ValidArgs apply both when the administrator loads policy
// and when an executor receives the resulting operation.
func ValidRoot(root string) bool {
	return strings.HasPrefix(root, "/") && strings.Count(root, "/") >= 2 && Relative(root[1:])
}

func ValidArgs(args []string) bool {
	if len(args) == 0 || len(args) > 32 || !path.IsAbs(args[0]) || path.Clean(args[0]) != args[0] {
		return false
	}
	for _, arg := range args {
		if len(arg) > 512 || strings.ContainsAny(arg, "\x00\n\r") {
			return false
		}
	}
	return true
}
