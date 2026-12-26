//go:build ai || complete

package host

import (
	"context"
	"database/sql"
	"fmt"
	"os"

	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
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
	if init.checks != nil {
		init.checks["ai"] = func() []api.ModuleCheck {
			// Available only checks local files. Do not run Probe, start a
			// process, request a secret or call any configured provider.
			err := driver.Available()
			return []api.ModuleCheck{
				{Code: "node_runtime", Ready: err != agent.ErrNode},
				{Code: "agent_file", Ready: err == nil},
				{Code: "model_catalog", Ready: len(models.Models()) > 0},
			}
		}
	}
	svc := &assistant.Service{Runtime: rt, Driver: driver, Models: models, Vault: keyring, Sources: assistantSources(init.ports)}
	if init.ports.engine != nil {
		svc.Graphs = init.ports.engine
		svc.Writer = init.ports.engine
		svc.Flows = init.ports.engine
	}
	if optional, ok := any(init.ports).(interface{ attachControls(*assistant.Service) }); ok {
		optional.attachControls(svc)
	}
	aihttp.Mount(r, svc)
	return nil
}

func assistantSources(ports *featurePorts) map[string]assistant.SourceReader {
	readers := map[string]assistant.SourceReader{}
	if ports.engine != nil {
		readers["run"] = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (assistant.Evidence, error) {
			o, err := ports.engine.RunOverview(ctx, tx, a, id)
			if err != nil {
				return assistant.Evidence{}, err
			}
			return assistant.Evidence{Checks: []access.ObjectCheck{o.Check}, Summary: fmt.Sprintf("执行图版本 %d，运行状态 %s。共 %d 步，成功 %d，失败 %d，等待 %d，跳过 %d。", o.Version, o.Status, o.Total, o.Successful, o.Failed, o.Waiting, o.Skipped)}, nil
		}
	}
	addOptionalSources(readers, ports)
	return readers
}
