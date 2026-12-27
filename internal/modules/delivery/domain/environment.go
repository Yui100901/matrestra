package domain

import (
	"maps"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/internal/platform/runtimeenv"
)

// The version sidecar is an EnvironmentFile, not a script. Quote every
// value, preserving spaces, newlines, empty strings and literal shell syntax.
var quoteValue = strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "$", "\\$", "`", "\\`")

func EnvironmentFile(values map[string]string) (string, bool) {
	var file strings.Builder
	for _, name := range slices.Sorted(maps.Keys(values)) {
		value := values[name]
		if !runtimeenv.Valid(name, value) {
			return "", false
		}
		file.WriteString(name)
		file.WriteString("=\"")
		quoteValue.WriteString(&file, value)
		file.WriteString("\"\n")
	}
	return file.String(), true
}

func EnvironmentDigest(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	return digest(data)
}
