//go:build complete

package host

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	identities "github.com/Yui100901/matrestra/internal/modules/identity/app"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	ops "github.com/Yui100901/matrestra/internal/modules/ops/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol/device"
)

func (*featurePorts) attachAgent(s *ops.Service) {
	s.AgentLink = func(ctx context.Context, tx *sql.Tx, space string, n api.Node) (ops.AgentLink, error) {
		v, err := identities.ByNode(ctx, tx, space, n.ID)
		if err != nil {
			return ops.AgentLink{}, err
		}
		if v.NodeID != n.ID || v.TypeID != n.TypeID || v.Capability != n.Version || v.State != "active" {
			return ops.AgentLink{}, access.ErrDenied
		}
		return ops.AgentLink{DeviceID: v.DeviceID, KeyVersion: v.KeyVersion, Generation: v.Generation, Revision: v.Revision,
			Online: v.IdleUntil > s.Bus.Now().UnixMilli(), Enabled: v.Channel == "https" && v.AgentDiagnostics}, nil
	}
}

func (*featurePorts) diagnosticEffect(ctx context.Context, rt access.Runtime, master []byte) (identities.Effect, error) {
	c, err := opsConfiguration()
	if err != nil {
		return nil, err
	}
	s, err := opsService(ctx, rt, startup{master: master}, c)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx *sql.Tx, d identity.Subject, q device.Request) (json.RawMessage, device.Code, error) {
		if d.Channel != "https" || d.TypeID != "builtin.server" || q.Operation != "diagnostic" {
			return nil, device.BusinessDenied, nil
		}
		return s.DiagnosticDevice(ctx, tx, d.Space, d.NodeID, d.DeviceID, d.KeyVersion, d.Generation, q.Body)
	}, nil
}
