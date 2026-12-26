//go:build notifications || complete

package host

import (
	"context"

	mail "github.com/Yui100901/matrestra/internal/modules/notifications/app"
	notificationshttp "github.com/Yui100901/matrestra/internal/modules/notifications/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/go-chi/chi/v5"
)

func mountNotifications(ctx context.Context, r chi.Router, rt access.Runtime, init startup) error {
	vault, err := vaultService(ctx, rt, init.master)
	if err != nil {
		return err
	}
	key, err := rt.Bus.DB.Subkey(ctx, init.master, mail.KeyPurpose)
	if err != nil {
		return err
	}
	defer clear(key)
	s, err := mail.New(rt, vault, key)
	if err != nil {
		return err
	}
	if sources, ok := any(init.ports).(interface{ attachNotifications(*mail.Service) }); ok {
		sources.attachNotifications(s)
	}
	s.Register(init.worker)
	notificationshttp.Mount(r, s)
	return nil
}
