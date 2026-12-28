package domain

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// WorkspaceRoot is always a literal remote directory. Do not accept shell
// interpolation, parent traversal, device paths or control characters.
func WorkspaceRoot(root string) bool {
	if len(root) > 512 || !utf8.ValidString(root) {
		return false
	}
	tail, ok := strings.CutPrefix(root, "~/")
	if !ok {
		tail, ok = strings.CutPrefix(root, "/")
		if !ok {
			return false
		}
		switch first, _, _ := strings.Cut(tail, "/"); first {
		case "proc", "sys", "dev":
			return false
		}
	}
	for _, part := range strings.Split(tail, "/") {
		if part == "" || part == "." || part == ".." || len(part) > 255 || strings.TrimSpace(part) != part {
			return false
		}
		for _, c := range part {
			if !unicode.IsLetter(c) && !unicode.IsNumber(c) && !strings.ContainsRune(" ._-", c) {
				return false
			}
		}
	}
	return true
}
