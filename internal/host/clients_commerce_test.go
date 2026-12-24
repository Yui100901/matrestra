//go:build complete

package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/clients"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/internal/modules/projects"
	"github.com/Yui100901/matrestra/internal/modules/scenes"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func TestClientRejectsCommercialAndHeartbeatCredentials(t *testing.T) {
	h := licenseFixture(t, https.Bundle, projects.Bundle, scenes.Bundle, clients.Bundle)
	h.wireClock()
	send, _, _, _ := startChannel(t, h.roleLab)
	key := h.writeLicense(t, h.issueChange(1)).Keys[0]
	var session string
	seat := h.online(t, func(ctx context.Context, b []byte) (device.Response, error) {
		if q, ok := terminal.Outbound(ctx); ok && q.Operation == "heartbeat" {
			session = q.Session
		}
		return send(ctx, b)
	}, "独立终端", key)
	if _, err := seat.pulse(t.Context(), false); err != nil || session == "" {
		t.Fatal("heartbeat", err)
	}
	registry := clientService(sceneService(h.runtime(), startup{}))
	for _, credential := range []string{session, key.Key, string(seat.last), "ctrl_" + session} {
		err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			_, err := registry.Access(ctx, tx, credential)
			return err
		})
		if !errors.Is(err, access.ErrSession) {
			t.Fatal("accepted non-control credential", err)
		}
	}
}
