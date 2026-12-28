package enginehttp

import (
	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func Mount(r chi.Router, s *app.Service) {
	r.Post(api.Path("graphRules"), httpx.Post(s.Rules))
	r.Post(api.Path("graphWeek"), httpx.Post(s.Week))
	r.Post(api.Path("graphTrial"), httpx.Post(s.Trial))
	r.Post(api.Path("graphRulePreview"), httpx.Post(s.RulePreview))
	r.Post(api.Path("graphRuleReview"), httpx.Post(s.RuleReview))
	r.Post(api.Path("graphRuleApply"), httpx.Post(s.RuleApply))
	r.Post(api.Path("graphInvoke"), httpx.Post(s.Invoke))
	r.Post(api.Path("graphStart"), httpx.Post(s.Start))
	r.Post(api.Path("graphArtifactInputs"), httpx.Post(s.ArtifactInputs))
	r.Post(api.Path("graphFanoutPreview"), httpx.Post(s.FanoutPreview))
	r.Post(api.Path("graphFanoutCreate"), httpx.Post(s.FanoutCreate))
	r.Post(api.Path("graphFanoutLinks"), httpx.Post(s.FanoutLinks))
	r.Post(api.Path("graphHistory"), httpx.Post(s.History))
	r.Post(api.Path("graphHistoryPage"), httpx.Post(s.HistoryPage))
	r.Post(api.Path("graphServiceLinks"), httpx.Post(s.ServiceLinks))
	r.Post(api.Path("graphTasks"), httpx.Post(s.Tasks))
	r.Post(api.Path("graphProgress"), httpx.Post(s.Progress))
	r.Post(api.Path("graphCancel"), httpx.Change(s.Cancel))
	r.Post(api.Path("graphAbandon"), httpx.Change(s.Abandon))
	r.Post(api.Path("graphRetryPreview"), httpx.Post(s.RetryPreview))
	r.Post(api.Path("graphRetryReview"), httpx.Post(s.RetryReview))
	r.Post(api.Path("graphRetryDeploy"), httpx.Post(s.RetryDeploy))
	r.Get(api.Path("graphSteps"), httpx.Get(s.Catalog))
	r.Get(api.Path("graphList"), httpx.Get(s.List))
	r.Post(api.Path("graphDetail"), httpx.Post(s.Detail))
	r.Post(api.Path("graphSave"), httpx.Post(s.Save))
	r.Post(api.Path("graphRestore"), httpx.Post(s.Restore))
	r.Post(api.Path("graphTemplateEntries"), httpx.Post(s.TemplateEntries))
	r.Post(api.Path("flowPresets"), httpx.Post(s.FlowPresets))
	r.Post(api.Path("flowPreset"), httpx.Post(s.FlowPreset))
	r.Post(api.Path("flowPresetSave"), httpx.Post(s.SaveFlowPreset))
	r.Post(api.Path("flowPresetRemove"), httpx.Post(s.RemoveFlowPreset))
	r.Post(api.Path("flowPresetRules"), httpx.Post(s.FlowPresetRules))
	r.Post(api.Path("graphTemplatePreview"), httpx.Post(s.TemplatePreview))
	r.Post(api.Path("graphTemplateAppend"), httpx.Post(s.TemplateAppend))
	r.Post(api.Path("graphPreview"), httpx.Post(s.Preview))
	r.Post(api.Path("graphPublish"), httpx.Post(s.Publish))
	r.Post(api.Path("graphVersion"), httpx.Post(s.Version))
}
