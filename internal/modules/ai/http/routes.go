package aihttp

import (
	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func Mount(r chi.Router, s *app.Service) {
	r.Get(api.Path("assistantControls"), httpx.Get(s.AssistantControls))
	r.Post(api.Path("controlPolicyPreview"), httpx.Post(s.ControlPolicyPreview))
	r.Post(api.Path("controlPolicyReview"), httpx.Post(s.ControlPolicyReview))
	r.Post(api.Path("controlPolicyApply"), httpx.Post(s.ControlPolicyApply))
	r.Post(api.Path("controlRequest"), httpx.Post(s.ControlRequest))
	r.Post(api.Path("controlReviews"), httpx.Post(s.ControlReviews))
	r.Post(api.Path("controlHistory"), httpx.Post(s.ControlHistory))
	r.Post(api.Path("controlDecisionPreview"), httpx.Post(s.ControlDecisionPreview))
	r.Post(api.Path("controlDecisionReview"), httpx.Post(s.ControlDecisionReview))
	r.Post(api.Path("controlDecisionApply"), httpx.Post(s.ControlDecisionApply))
	r.Post(api.Path("controlReceipt"), httpx.Post(s.ControlReceipt))
	r.Get(api.Path("assistantProposals"), httpx.Get(s.Proposals))
	r.Post(api.Path("proposalReviews"), httpx.Post(s.ProposalReviews))
	r.Post(api.Path("assistantProposal"), httpx.Post(s.Proposal))
	r.Post(api.Path("assistantNominate"), httpx.Post(s.Nominate))
	r.Post(api.Path("assistantDecisionReview"), httpx.Post(s.ReviewDecision))
	r.Post(api.Path("assistantDecisionApply"), httpx.Post(s.ApplyDecision))
	r.Get(api.Path("assistantTools"), httpx.Get(s.Tools))
	r.Post(api.Path("assistantPolicyReview"), httpx.Post(s.ReviewPolicy))
	r.Post(api.Path("assistantPolicyApply"), httpx.Post(s.ApplyPolicy))
	r.Post(api.Path("assistantContext"), httpx.Post(s.ContextPreview))
	r.Post(api.Path("assistantSession"), httpx.Post(s.Session))
	r.Post(api.Path("assistantAsk"), httpx.Post(s.Ask))
	r.Get(api.Path("assistantCatalog"), httpx.Get(s.Catalog))
	r.Post(api.Path("assistantCatalogReview"), httpx.Post(s.ReviewCatalog))
	r.Post(api.Path("assistantCatalogApply"), httpx.Post(s.ApplyCatalog))
	r.Post(api.Path("assistantModelTest"), httpx.Post(s.TestModel))
	r.Get(api.Path("assistantModels"), httpx.Get(s.ModelSettings))
	r.Post(api.Path("assistantOrderPreview"), httpx.Post(s.OrderPreview))
	r.Post(api.Path("assistantOrderReview"), httpx.Post(s.ReviewOrder))
	r.Post(api.Path("assistantOrderApply"), httpx.Post(s.ApplyOrder))
	r.Get(api.Path("assistantStatus"), httpx.Get(s.Status))
	r.Post(api.Path("assistantCheck"), httpx.Post(s.Check))
}
