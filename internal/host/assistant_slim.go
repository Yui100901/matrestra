//go:build ai && !complete

package host

import assistant "github.com/Yui100901/matrestra/internal/modules/ai/app"

func addOptionalSources(map[string]assistant.SourceReader, *featurePorts) {}
