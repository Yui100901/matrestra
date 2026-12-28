//go:build delivery || containers || complete

package host

import (
	"context"
	"database/sql"
	"os"

	"github.com/Yui100901/matrestra/api"
	delivery "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	"github.com/Yui100901/matrestra/internal/modules/delivery/blob"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	deliveryhttp "github.com/Yui100901/matrestra/internal/modules/delivery/http"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/go-chi/chi/v5"
)

func mountDelivery(ctx context.Context, r chi.Router, rt access.Runtime, init startup) error {
	sources, err := gitstore.Parse(os.Getenv("MATRESTRA_GIT_SOURCES"))
	if err != nil {
		return err
	}
	vault, err := vaultService(ctx, rt, init.master)
	if err != nil {
		return err
	}
	s := &delivery.Service{Runtime: rt, Vault: vault, Origins: sources, Project: projects.Workspace, Graph: init.ports.engine}
	s.GitSSH, err = installedGitSSH(os.Getenv("MATRESTRA_GIT_SSH_CIDRS"))
	if err != nil {
		return err
	}
	s.CheckEnvironment = projects.Environment
	s.Variables = projectService(rt).DeliveryVariables
	s.ResolveSetting = projectService(rt).ResolveSetting
	s.ResolveSet = projectService(rt).DeliverySet
	key, err := rt.Bus.DB.Subkey(ctx, init.master, delivery.EnvironmentKeyPurpose)
	if err != nil {
		return err
	}
	err = s.EnableEnvironmentFiles(key)
	clear(key)
	if err != nil {
		return err
	}
	init.ports.engine.CheckEnvironmentSources = s.CheckEnvironmentSources
	init.ports.engine.CheckFanout = s.CheckFanout
	init.ports.engine.CheckServiceStart = s.CheckServiceStart
	if err := s.RecoverStreams(ctx); err != nil {
		return err
	}
	if init.backups != nil {
		init.backups.Sources = append(init.backups.Sources, blob.SnapshotFiles)
	}
	if err := attachDelivery(ctx, s, init); err != nil {
		return err
	}
	if init.spaceChecks != nil {
		init.spaceChecks["delivery"] = func(ctx context.Context, tx *sql.Tx, space string) ([]api.ModuleCheck, error) {
			git, build, deploy, err := s.SettingsCounts(ctx, tx, space)
			if err != nil {
				return nil, err
			}
			return []api.ModuleCheck{configured("git_sources", git), configured("build_hosts", build), configured("deploy_hosts", deploy)}, nil
		}
	}
	init.ports.engine.CheckArtifact = s.CheckGraphArtifact
	init.ports.engine.ArtifactSource = s.ArtifactSource
	init.ports.delivery = s
	if init.credentialSources != nil && init.credentialChecks != nil {
		init.credentialSources["delivery"] = s.CredentialConsumers
		init.credentialChecks["repository"] = s.VerifyCredentialConsumer
	}
	s.Register(init.worker)
	init.search.Register("delivery", s.FindRepositories, "repository")
	init.search.Register("delivery", s.FindBuilds, "build")
	init.search.Register("delivery", s.FindArtifacts, "artifact")
	deliveryhttp.Mount(r, s)
	deliveryhttp.Hooks(init.public, s)
	return nil
}
