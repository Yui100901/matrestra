package app

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestSlowSubscriberRotationAndIsolation(t *testing.T) {
	var r registry
	now := time.Now()
	open := func(space, identity string) (api.LogCursor, *subscription) {
		a := access.Subject{Space: space}
		c := Collection{Source: api.LogSource{Kind: "file", Target: "host"}, Actor: a, Identity: identity}
		cur, err := r.open(now, c, a, "", api.LogRequest{Position: "start"})
		if err != nil {
			t.Fatal(err)
		}
		return cur, r.find(now, cur.Token, a)
	}
	first, slow := open("east", "v1")
	cur, fast := open("east", "v1")
	_, other := open("west", "v1")
	_, rotated := open("east", "v2")
	if fast.window != slow.window || len(r.windows) != 3 {
		t.Fatal("window key")
	}
	for i := range 7 {
		err := r.pull(t.Context(), now, fast.window, nil, func(ctx context.Context, c contract.Cursor) (contract.Batch, error) {
			b := contract.Batch{Next: c}
			for range 100 {
				b.Next.Offset++
				b.Lines = append(b.Lines, contract.Entry{Text: fmt.Sprint(b.Next.Offset)})
			}
			if i == 6 {
				b.Lines[0].Text = "Authorization: Bearer never-persist"
			}
			return b, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		p, err := r.page(fast, cur, false)
		if err != nil || p.Gap || p.Cursor.After != int64(100*(i+1)) {
			t.Fatal(i, p.Cursor.After, err)
		}
		cur = p.Cursor
		now = now.Add(time.Second)
	}
	p, err := r.page(slow, first, false)
	if err != nil || !p.Gap || !p.More || p.Lines[0].Sequence != 189 || p.Cursor.After != 288 {
		t.Fatal("lost gap", err)
	}
	if len(other.window.lines)+len(rotated.window.lines) != 0 || len(fast.window.lines) != historySize || fast.window.lines[historySize-100].Text != "[已脱敏]" {
		t.Fatal("retention, redaction or isolation")
	}
	for _, kind := range []string{"rotation", "truncated", "gap"} {
		err := r.pull(t.Context(), now, fast.window, nil, func(context.Context, contract.Cursor) (contract.Batch, error) {
			return contract.Batch{Notice: kind}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		p, err := r.page(fast, cur, false)
		if err != nil || !p.Gap || len(p.Lines) != 1 || p.Lines[0].Notice != kind {
			t.Fatal("missing notice")
		}
		cur = p.Cursor
		now = now.Add(time.Second)
	}
	r.drop(cur.Token, fast)
	if len(r.windows) != 3 {
		t.Fatal("premature eviction")
	}
	r.drop(first.Token, slow)
	if len(r.windows) != 2 || slow.window.ctx.Err() == nil || len(slow.window.lines) != 0 {
		t.Fatal("last close")
	}
	if r.find(now.Add(idleLimit), first.Token, fast.viewer) != nil {
		t.Fatal("expired")
	}
}
