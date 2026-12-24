package clientshttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/clients/app"
	"github.com/Yui100901/matrestra/internal/modules/clients/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// These are concurrent connection limits, independent from operation quota.
type streams struct {
	mu     sync.Mutex
	active int
	grants map[string]int
}

func (a *streams) reserve(grant string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active >= 128 || a.grants[grant] >= 4 {
		return false
	}
	a.active++
	a.grants[grant]++
	return true
}
func (a *streams) release(grant string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.active--
	a.grants[grant]--
	if a.grants[grant] == 0 {
		delete(a.grants, grant)
	}
}

func events(shutdown context.Context, s *app.Service) authenticated {
	slots := streams{grants: map[string]int{}}
	return func(w http.ResponseWriter, r *http.Request, token string) error {
		ids := r.Header.Values("Last-Event-ID")
		if len(ids) > 1 || len(ids) == 1 && !domain.Identifier(ids[0]) {
			return access.ErrInvalid
		}
		ctx := r.Context()
		sub, err := s.Subscribe(ctx, token, r.Header.Get("Last-Event-ID"))
		if err != nil {
			return err
		}
		if !slots.reserve(sub.GrantID) {
			return access.ErrLimit
		}
		defer slots.release(sub.GrantID)

		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("X-Accel-Buffering", "no")
		rc := http.NewResponseController(w)
		send := func(id, kind string, value any) bool {
			if rc.SetWriteDeadline(time.Now().Add(12*time.Second)) != nil {
				return false
			}
			data, err := json.Marshal(value)
			if err != nil {
				return false
			}
			if id != "" {
				if _, err := fmt.Fprintf(w, "id: %s\n", id); err != nil {
					return false
				}
			}
			if _, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, data); err != nil {
				return false
			}
			return rc.Flush() == nil
		}
		if !send(sub.Cursor, "ready", struct{}{}) {
			return nil
		}
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		idle := 0
		for ctx.Err() == nil && shutdown.Err() == nil {
			next, e, err := s.Poll(ctx, token, sub)
			if err != nil {
				// The response has started. Never mix an HTTP error or diagnostic
				// into the stream. Tell the client to resync only on a cursor gap.
				if errors.Is(err, app.ErrResync) {
					send("", "resync_required", struct{}{})
				}
				return nil
			}
			if e != nil {
				if !send(next.Cursor, "change", e) {
					return nil
				}
				sub = next
				idle = 0
				continue
			}
			idle++
			if idle == 8 {
				if !send("", "keepalive", struct{}{}) {
					return nil
				}
				idle = 0
			}
			select {
			case <-ctx.Done():
				return nil
			case <-shutdown.Done():
				return nil
			case <-ticker.C:
			}
		}
		return nil
	}
}
