//go:build ai || complete

package host

import (
	"context"
	"os"

	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/internal/modules/ai/agent"
	assistant "github.com/Yui100901/matrestra/internal/modules/ai/app"
	aihttp "github.com/Yui100901/matrestra/internal/modules/ai/http"
	"github.com/Yui100901/matrestra/internal/modules/ai/model"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func mountAI(ctx context.Context, r chi.Router, rt access.Runtime, init startup) error {
	keyring, err := vaultService(ctx, rt, init.master)
	if err != nil {
		return err
	}
	driver := agent.New(os.Getenv("MATRESTRA_AGENT_NODE"), os.Getenv("MATRESTRA_AGENT_PATH"))
	// Invalid optional model configuration must not prevent host startup.
	models, _ := model.New(os.Getenv("MATRESTRA_AI_MODELS"), nil)
	aihttp.Mount(r, &assistant.Service{Runtime: rt, Driver: driver, Models: models, Vault: keyring})
	return nil
}
