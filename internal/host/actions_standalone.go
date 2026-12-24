//go:build sensors || wss || mqtt

package host

import (
	actions "github.com/Yui100901/matrestra/internal/modules/actions/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func wireActionParents(access.Runtime, *actions.Service) {}
