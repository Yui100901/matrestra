package deliveryhttp

import (
	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func Mount(r chi.Router, s *app.Service) {
	r.Post(api.Path("deliverySettings"), httpx.Post(s.Settings))
	r.Post(api.Path("deliverySettingsApply"), httpx.Post(s.ApplySettings))
	r.Post(api.Path("deliveryOverview"), httpx.Post(s.Overview))
	r.Post(api.Path("deliveryCapacity"), httpx.Post(s.Capacity))
	r.Post(api.Path("migrationList"), httpx.Post(s.Migrations))
	r.Post(api.Path("migrationDetail"), httpx.Post(s.MigrationDetail))
	r.Post(api.Path("migrationReview"), httpx.Post(s.ReviewMigration))
	r.Post(api.Path("migrationApply"), httpx.Post(s.ApplyMigration))
	r.Post(api.Path("releasePreview"), httpx.Post(s.PreviewRelease))
	r.Post(api.Path("releaseCheck"), httpx.Change(s.CheckRelease))
	r.Post(api.Path("releaseReview"), httpx.Post(s.ReviewRelease))
	r.Post(api.Path("releaseApply"), httpx.Post(s.ApplyRelease))
	r.Post(api.Path("releaseDetail"), httpx.Post(s.ReleaseDetail))
	r.Post(api.Path("releaseList"), httpx.Post(s.Releases))
	r.Post(api.Path("deployTargets"), httpx.Post(s.Targets))
	r.Post(api.Path("targetPreview"), httpx.Post(s.PreviewTarget))
	r.Post(api.Path("targetReview"), httpx.Post(s.ReviewTarget))
	r.Post(api.Path("targetApply"), httpx.Post(s.ApplyTarget))
	r.Post(api.Path("deployPreview"), httpx.Post(s.PreviewDeploy))
	r.Post(api.Path("deployReview"), httpx.Post(s.ReviewDeploy))
	r.Post(api.Path("deployApply"), httpx.Post(s.ApplyDeploy))
	r.Post(api.Path("deployHistory"), httpx.Post(s.Deployments))
	r.Post(api.Path("deployInspect"), httpx.Post(s.InspectDeployment))
	r.Post(api.Path("deployCheckReview"), httpx.Post(s.ReviewReconcile))
	r.Post(api.Path("deployCheck"), httpx.Post(s.Reconcile))
	r.Post(api.Path("deliveryArtifacts"), httpx.Post(s.Artifacts))
	r.Post(api.Path("deliveryVerify"), httpx.Post(s.Verify))
	r.Post(api.Path("deliveryPruneReview"), httpx.Post(s.ReviewPrune))
	r.Post(api.Path("deliveryPrune"), httpx.Change(s.Prune))
	r.Post(api.Path("deliveryBuilds"), httpx.Post(s.Builds))
	r.Post(api.Path("deliveryBuildProducts"), httpx.Post(s.BuildProducts))
	r.Post(api.Path("releaseReviews"), httpx.Post(s.ReleaseReviews))
	r.Post(api.Path("deliveryTasks"), httpx.Post(s.Tasks))
	r.Post(api.Path("deliveryBuildDetail"), httpx.Post(s.BuildDetail))
	r.Post(api.Path("deliveryBuildPreview"), httpx.Post(s.PreviewBuild))
	r.Post(api.Path("deliveryBuildReview"), httpx.Post(s.ReviewBuild))
	r.Post(api.Path("deliveryBuildApply"), httpx.Post(s.ApplyBuild))
	r.Post(api.Path("repoHooks"), httpx.Post(s.Hooks))
	r.Post(api.Path("repoHookPreview"), httpx.Post(s.PreviewHook))
	r.Post(api.Path("repoHookReview"), httpx.Post(s.HookReview))
	r.Post(api.Path("repoHookApply"), httpx.Post(s.HookApply))
	r.Post(api.Path("repoPoll"), checkout(s.Poll))
	r.Post(api.Path("repositories"), httpx.Post(s.Repositories))
	r.Post(api.Path("repoPreview"), httpx.Post(s.PreviewSources))
	r.Post(api.Path("repoReview"), httpx.Post(s.Review))
	r.Post(api.Path("repoApply"), httpx.Post(s.Apply))
	r.Post(api.Path("repoLock"), checkout(s.Lock))
}
