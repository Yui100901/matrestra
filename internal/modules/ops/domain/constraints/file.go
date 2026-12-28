package constraints

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

var checksum = regexp.MustCompile(`^[0-9a-f]{64}$`)

func ValidDigest(value string) bool { return checksum.MatchString(value) }

func FileDigest(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// ValidFile is shared by the controller and the one-shot remote executor.
// Validation is optional for plain text, never for an unrecognized format.
func ValidFile(content, validation string) bool {
	if len(content) > 16384 || !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
		return false
	}
	switch validation {
	case "":
		return true
	case "JSON":
		return json.Valid([]byte(content))
	case "INI":
		return validINI(content)
	default:
		return false
	}
}

// Match the comparison editor's INI subset. Keys are case-sensitive, can
// precede a section, and must be unique within that section.
func validINI(content string) bool {
	seen := map[[2]string]bool{}
	var section string
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || line[0] == ';' || line[0] == '#' {
			continue
		}
		if line[0] == '[' {
			name, rest, ok := strings.Cut(line[1:], "]")
			section = strings.TrimSpace(name)
			rest = strings.TrimSpace(rest)
			if !ok || section == "" || strings.ContainsRune(section, '[') || rest != "" && rest[0] != ';' && rest[0] != '#' {
				return false
			}
			continue
		}
		sep := strings.IndexAny(line, ":=")
		if sep < 1 {
			return false
		}
		key := strings.TrimSpace(line[:sep])
		id := [2]string{section, key}
		if key == "" || strings.ContainsAny(key, "[]") || seen[id] {
			return false
		}
		seen[id] = true
	}
	return len(seen) != 0
}
