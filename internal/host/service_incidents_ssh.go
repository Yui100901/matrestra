//go:build ops || complete

package host

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	services "github.com/Yui100901/matrestra/internal/modules/services/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// The unit audit proves that a request was accepted. It does not record
// which unit was changed or whether the remote process succeeded.
func systemdIncidentSource(rt access.Runtime) services.IncidentSource {
	return services.IncidentSource{Point: "ssh.collect", Nearby: func(ctx context.Context, tx *sql.Tx, a access.Subject, location api.ServiceAddress, host bool, from, to int64) ([]api.ServiceIncidentActivity, error) {
		if !host || location.Source != "ssh" || rt.Check(ctx, tx, "platform.audit") != nil {
			return nil, nil
		}
		scope := nodes.Scope(api.Node{Kind: "server", ID: location.Target})
		if err := rt.Demand(ctx, tx, "ssh.collect", scope); err != nil {
			return nil, err
		}
		records, err := rt.Bus.TargetAudit(ctx, tx, a.Space, []string{location.Target}, from, to)
		if err != nil {
			return nil, err
		}
		var out []api.ServiceIncidentActivity
		for _, r := range records {
			if r.Outcome != "ok" {
				continue
			}
			var name string
			switch r.Action {
			case "ssh.services.start.requested":
				name = "启动服务请求"
			case "ssh.services.stop.requested":
				name = "停止服务请求"
			case "ssh.services.restart.requested":
				name = "重启服务请求"
			default:
				continue
			}
			out = append(out, api.ServiceIncidentActivity{
				ServiceIncidentTask: api.ServiceIncidentTask{ID: r.ID},
				Kind:                "systemd", Name: name, Relation: "host", Origin: "manual", Status: "requested", Actor: r.Subject, StartedAt: r.At,
				Evidence: []api.ServiceIncidentEvidence{{At: r.At, Action: r.Action, Outcome: r.Outcome}},
			})
		}
		return out, nil
	}}
}
