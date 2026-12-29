package app

import (
	"context"
	"crypto/rand"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/logs/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const (
	historySize = 512
	pageSize    = 100
	idleLimit   = time.Minute
)

type subscription struct {
	viewer        access.Subject
	stamp, filter string
	window        *window
	expires       time.Time
}
type registry struct {
	sync.Mutex
	windows map[Collection]*window
	readers map[string]*subscription
}
type window struct {
	collection Collection
	ctx        context.Context
	cancel     context.CancelFunc
	clients    int
	lines      []api.LogLine
	cursor     contract.Cursor
	sequence   int64
	load       *flight
	next       time.Time
	more       bool
}
type flight struct {
	done chan struct{}
	err  error
}

func (r *registry) open(now time.Time, c Collection, a access.Subject, stamp string, v api.LogRequest) (api.LogCursor, error) {
	r.Lock()
	defer r.Unlock()
	if r.windows == nil {
		r.windows = make(map[Collection]*window)
		r.readers = make(map[string]*subscription)
	}
	if len(r.readers) >= 512 {
		return api.LogCursor{}, access.ErrLimit
	}
	w := r.windows[c]
	if w == nil {
		if len(r.windows) >= 64 {
			return api.LogCursor{}, access.ErrLimit
		}
		ctx, cancel := context.WithCancel(context.Background())
		w = &window{collection: c, ctx: ctx, cancel: cancel}
		r.windows[c] = w
	}
	w.clients++
	token := rand.Text()
	r.readers[token] = &subscription{viewer: a, stamp: stamp, filter: strings.ToLower(v.Filter), window: w, expires: now.Add(idleLimit)}
	after := w.sequence - int64(len(w.lines))
	if v.Position == "tail" {
		after = max(after, w.sequence-pageSize)
	}
	return api.LogCursor{Token: token, After: after}, nil
}
func (r *registry) remove(token string) {
	sub := r.readers[token]
	if sub == nil {
		return
	}
	delete(r.readers, token)
	w := sub.window
	w.clients--
	if w.clients == 0 {
		w.cancel()
		clear(w.lines)
		w.lines = nil
		w.cursor = contract.Cursor{}
		delete(r.windows, w.collection)
	}
}
func (r *registry) invalidate(space, id string, revision int64) {
	r.Lock()
	defer r.Unlock()
	for token, sub := range r.readers {
		c := sub.window.collection
		if c.Actor.Space == space && c.Source.ID == id && c.Source.Revision < revision {
			r.remove(token)
		}
	}
}
func (r *registry) drop(token string, sub *subscription) {
	r.Lock()
	defer r.Unlock()
	if r.readers[token] == sub {
		r.remove(token)
	}
}
func (r *registry) find(now time.Time, token string, a access.Subject) *subscription {
	r.Lock()
	defer r.Unlock()
	sub := r.readers[token]
	if sub == nil || sub.viewer != a {
		return nil
	}
	if !now.Before(sub.expires) {
		r.remove(token)
		return nil
	}
	sub.expires = now.Add(idleLimit)
	return sub
}

// Pull is demand-driven. One network read at a time per identity, never
// under the registry lock or the caller's SQL transaction.
func (r *registry) pull(ctx context.Context, now time.Time, w *window, save func(context.Context, contract.Cursor, []api.LogLine) error, read func(context.Context, contract.Cursor) (contract.Batch, error)) error {
	r.Lock()
	if w.clients == 0 {
		r.Unlock()
		return access.ErrDenied
	}
	if active := w.load; active != nil {
		r.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-active.done:
			return active.err
		}
	}
	if now.Before(w.next) {
		r.Unlock()
		return nil
	}
	active := &flight{done: make(chan struct{})}
	w.load = active
	cursor := w.cursor
	r.Unlock()

	bounded, cancel := context.WithTimeout(w.ctx, 8*time.Second)
	batch, err := read(bounded, cursor)
	clean := make([]api.LogLine, 0, min(129, len(batch.Lines)+1))
	if len(batch.Lines) > 128 {
		err = access.ErrLimit
	}
	if err == nil {
		switch batch.Notice {
		case "":
		case "rotation", "truncated", "gap":
			clean = append(clean, api.LogLine{At: now.UnixMilli(), Notice: batch.Notice})
		default:
			err = access.ErrInvalid
		}
		for _, line := range batch.Lines {
			clean = append(clean, api.LogLine{At: line.At, Text: domain.Redact(line.Text)})
		}
	}
	if err == nil && save != nil {
		err = save(bounded, batch.Next, clean)
	}
	cancel()
	r.Lock()
	defer r.Unlock()
	w.load = nil
	defer close(active.done)
	if w.clients == 0 {
		err = access.ErrDenied
	}
	active.err = err
	if err != nil {
		return err
	}
	w.cursor = batch.Next
	w.more = batch.More
	w.next = now.Add(time.Second)
	if batch.More {
		w.next = now.Add(100 * time.Millisecond)
	}
	for _, line := range clean {
		w.sequence++
		line.Sequence = w.sequence
		w.lines = append(w.lines, line)
	}
	if n := len(w.lines) - historySize; n > 0 {
		w.lines = slices.Delete(w.lines, 0, n)
	}
	return nil
}

func (r *registry) page(sub *subscription, in api.LogCursor, export bool) (api.LogPage, error) {
	r.Lock()
	defer r.Unlock()
	w := sub.window
	if r.readers[in.Token] != sub || in.After < 0 || in.After > w.sequence {
		return api.LogPage{}, access.ErrDenied
	}
	limit := pageSize
	base := w.sequence - int64(len(w.lines))
	if export {
		limit = historySize
		in.After = base
	}
	out := api.LogPage{Cursor: in, Lines: []api.LogLine{}, Gap: in.After < base, More: w.more}
	for _, line := range w.lines {
		if line.Sequence <= in.After {
			continue
		}
		if len(out.Lines) == limit {
			out.More = true
			break
		}
		out.Cursor.After = line.Sequence
		if line.Notice != "" {
			out.Gap = true
		} else if sub.filter != "" && !strings.Contains(strings.ToLower(line.Text), sub.filter) {
			continue
		}
		out.Lines = append(out.Lines, line)
	}
	return out, nil
}
