//go:build ai || complete

package host

import (
	"context"
	"os"

	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/internal/modules/ai/agent"
	assistant "github.com/Yui100901/matrestra/internal/modules/ai/app"
	aihttp "github.com/Yui100901/matrestra/internal/modules/ai/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func mountAI(_ context.Context, r chi.Router, rt access.Runtime, _ startup) error {
	driver := agent.New(os.Getenv("MATRESTRA_AGENT_NODE"), os.Getenv("MATRESTRA_AGENT_PATH"))
	aihttp.Mount(r, &assistant.Service{Runtime: rt, Driver: driver})
	return nil
}
