//go:build complete

package host

import (
	"context"
	"database/sql"
	"slices"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	telemetry "github.com/Yui100901/matrestra/internal/modules/telemetry/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/fields"
)

type propertyQuality struct{ access.Runtime }

func qualityProvider(rt access.Runtime) graphs.Provider {
	return graphs.Provider{Handler: propertyQuality{rt}, Spec: api.StepSpec{Provider: "telemetry", Type: "telemetry.quality", Version: 1, Title: "设备属性采样质量", Timeout: 5, Recovery: "recompute",
		Permissions: []string{"telemetry.read", "telemetry.history"},
		Inputs: []api.GraphPort{
			{Name: "node", Kind: "text", Label: "设备节点标识@修订", Required: true},
			{Name: "field", Kind: "text", Label: "数值属性键", Required: true},
			{Name: "seconds", Kind: "integer", Label: "时效秒数（1–86400）", Required: true},
		}, Outputs: []api.GraphPort{
			{Name: "quality", Kind: "text", Label: "质量（good、missing、error、stale）", Required: true},
			{Name: "fresh", Kind: "boolean", Label: "当前可用", Required: true},
		}}}
}
func (p propertyQuality) Validate(n api.GraphNode) string {
	v := signalInputs(n)
	age, err := strconv.ParseInt(v["seconds"], 10, 64)
	if err != nil || age < 1 || age > 86400 || !fields.Key(v["field"]) || !signalReference.MatchString(v["node"]) || n.Repeat > 1 || n.Continue {
		return "请固定设备节点@修订、数值属性键和 1 至 86400 秒的时效。不可重复或失败后继续。"
	}
	return ""
}
func (p propertyQuality) Authorize(ctx context.Context, tx *sql.Tx, op graphs.Operation) error {
	v := signalInputs(op.Dispatch.Node)
	id, rev := splitSignalRef(v["node"])
	n, _, err := signalDevice(ctx, tx, op.Actor.Space, id)
	if err != nil {
		return err
	}
	if n.Revision != rev || !slices.ContainsFunc(n.Schema.Properties, func(f api.FieldSpec) bool {
		return f.Key == v["field"] && (f.Type == "number" || f.Type == "integer")
	}) {
		return access.ErrDenied
	}
	for _, point := range []string{"telemetry.read", "telemetry.history"} {
		if err := p.Background(ctx, tx, op.Actor, point, nodes.Scope(n.Node)); err != nil {
			return err
		}
	}
	return nil
}
func (p propertyQuality) Commit(ctx context.Context, tx *sql.Tx, op graphs.Operation) (domain.Result, error) {
	v := signalInputs(op.Dispatch.Node)
	id, _ := splitSignalRef(v["node"])
	n, gen, err := signalDevice(ctx, tx, op.Actor.Space, id)
	if err != nil {
		return domain.Result{}, err
	}
	age, _ := strconv.ParseInt(v["seconds"], 10, 64)
	q, err := telemetry.PropertyQuality(ctx, tx, op.Actor.Space, n.Node, gen, v["field"], age, p.Bus.Now().UnixMilli())
	if err != nil {
		return domain.Result{}, err
	}
	if err := p.Bus.Audit(ctx, tx, op.Job.Trace, "telemetry.quality", "ok"); err != nil {
		return domain.Result{}, err
	}
	return domain.Result{Status: "success", Outputs: []api.GraphValue{{Name: "quality", Value: q}, {Name: "fresh", Value: strconv.FormatBool(q == "good")}}}, nil
}
