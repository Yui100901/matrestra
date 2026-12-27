package nodeshttp

import (
	"github.com/Yui100901/matrestra/api"
	nodesapp "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

func Mount(r chi.Router, s *nodesapp.Service) {
	r.Post(api.Path("nodeTablePreview"), httpx.Post(s.PreviewTable))
	r.Post(api.Path("nodeTableReview"), httpx.Post(s.ReviewTable))
	r.Post(api.Path("nodeTableApply"), httpx.Post(s.ApplyTable))
	r.Get(api.Path("nodeTableHistory"), httpx.Get(s.TableHistory))
	r.Post(api.Path("nodeTableExport"), httpx.Post(s.ExportTable))
	r.Get(api.Path("nodeGroups"), httpx.Get(s.Groups))
	r.Post(api.Path("nodeGroupPreview"), httpx.Post(s.GroupPreview))
	r.Post(api.Path("nodeGroupReview"), httpx.Post(s.GroupReview))
	r.Post(api.Path("nodeGroupSave"), httpx.Post(s.GroupSave))
	r.Post(api.Path("nodeFreeze"), httpx.Post(s.Freeze))
	r.Post(api.Path("freezeReviews"), httpx.Post(s.FreezeReviews))
	r.Post(api.Path("freezeDetail"), httpx.Post(s.FreezeDetail))
	r.Post(api.Path("nodeSnapshots"), httpx.Post(s.Snapshots))
	r.Post(api.Path("nodeApprovalReview"), httpx.Post(s.ApprovalReview))
	r.Post(api.Path("nodeApproval"), httpx.Change(s.Approve))
	r.Post(api.Path("nodeValidate"), httpx.Post(s.Validate))

	r.Get(api.Path("nodeTypes"), httpx.Get(s.Types))
	r.Post(api.Path("nodeVersion"), httpx.Post(s.Version))
	r.Post(api.Path("nodeCompare"), httpx.Post(s.Compare))
	r.Post(api.Path("nodePublish"), httpx.Post(s.Publish))
	r.Get(api.Path("serverList"), httpx.Get(s.Servers))
	r.Post(api.Path("serverSave"), httpx.Post(s.SaveServer))
	r.Get(api.Path("nodeList"), httpx.Get(s.List))
	r.Post(api.Path("nodeDetail"), httpx.Post(s.Detail))
	r.Post(api.Path("nodeHistory"), httpx.Post(s.History))
	r.Post(api.Path("nodePreview"), httpx.Post(s.Preview))
	r.Post(api.Path("nodeReview"), httpx.Post(s.Review))
	r.Post(api.Path("nodeSave"), httpx.Post(s.Save))
}
