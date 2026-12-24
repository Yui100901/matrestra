//go:build complete

package host

import (
	"context"
	"database/sql"
	"fmt"

	assistant "github.com/Yui100901/matrestra/internal/modules/ai/app"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	nodecontract "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/app"
	projectcontract "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func addOptionalSources(readers map[string]assistant.SourceReader, ports *featurePorts) {
	readers["project"] = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (assistant.Evidence, error) {
		p, err := projects.Workspace(ctx, tx, a.Space, id)
		if err != nil {
			return assistant.Evidence{}, err
		}
		return assistant.Evidence{Checks: []access.ObjectCheck{{Point: "projects.read", Target: projectcontract.Scope(p.ID)}},
			Summary: fmt.Sprintf("项目在用，工作区修订 %d。未查询项目关联资源。", p.Revision)}, nil
	}
	readers["node"] = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (assistant.Evidence, error) {
		n, err := nodes.Resolve(ctx, tx, a.Space, id)
		if err != nil {
			return assistant.Evidence{}, err
		}
		return assistant.Evidence{Checks: []access.ObjectCheck{{Point: "nodes.read", Target: nodecontract.Scope(n.Node)}},
			Summary: fmt.Sprintf("设备登记修订 %d，类型版本 %d，声明属性 %d 项、事件 %d 项、动作 %d 项。未查询实时在线状态。", n.Revision, n.Version, len(n.Schema.Properties), len(n.Schema.Events), len(n.Schema.Actions))}, nil
	}
	if ports.logs != nil {
		readers["log"] = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (assistant.Evidence, error) {
			o, err := ports.logs.Overview(ctx, tx, a, id)
			if err != nil {
				return assistant.Evidence{}, err
			}
			if !o.Stored {
				return assistant.Evidence{}, assistant.ErrUnavailable
			}
			suffix := "当前样本已读完"
			if o.More {
				suffix = "后续记录未采样"
			}
			summary := fmt.Sprintf("日志源修订 %d，现存首批 %d 条，含错误或超时等标记 %d 条，%s。仅计数，未读取后续记录。", o.Revision, o.Lines, o.Marked, suffix)
			if o.Lines > 0 {
				summary += fmt.Sprintf("首末时间戳为 %d 和 %d 毫秒。", o.First, o.Last)
			}
			return assistant.Evidence{Checks: o.Checks, Summary: summary}, nil
		}
	}
}
