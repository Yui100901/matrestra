//go:build iot || mqtt || wss || sensors

package host

import events "github.com/Yui100901/matrestra/internal/modules/events/app"

func attachEventRules(_ *events.Service, _ startup) {}
