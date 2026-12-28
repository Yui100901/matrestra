package contract

import "github.com/Yui100901/matrestra/api"

// ArtifactSource is transaction-local. Pins can include candidates that are
// not individually visible and must be authorized before use. No list of
// targets, profiles or service preferences is returned to a browser.
type ArtifactSource struct {
	Item     api.Artifact
	Targets  []string
	Profiles []string
}
