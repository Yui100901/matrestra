package host

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/logs"
	stream "github.com/Yui100901/matrestra/internal/modules/logs/app"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/services"
	service "github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// A new Service gives each batch a fresh registry. The persisted checkpoint
// must resume after the same last line without losing repeated messages.
func TestLogHistory(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, services.Bundle, logs.Bundle)
	_, owner, grant := h.operator(t, "historian", "services.read", "logs.read", "logs.filter", "logs.create", "logs.collect", "logs.manage")
	_, reader, _ := h.operator(t, "observer", "services.read", "logs.read")
	_, limited, _ := h.operator(t, "noservice", "logs.read", "logs.filter")
	first := h.now.UnixMilli()
	var offset int64
	key := h.keyFor(t, stream.HistoryKeyPurpose)
	restart := func() *stream.Service {
		s := &stream.Service{Runtime: h.runtime(), Providers: map[string]stream.Adapter{"journal": stream.Stored(h.runtime(), "services",
			func(_ context.Context, _ *sql.Tx, _ string, v api.LogSource) (access.ObjectCheck, error) {
				return access.ObjectCheck{Point: "services.read", Target: service.Scope(v.Target)}, nil
			},
			func(_ context.Context, _ *sql.Tx, _, _ string, c contract.Cursor) (contract.Batch, error) {
				if c.Offset != offset || offset > 0 && c.Bookmark != "provider-private-mark" {
					return contract.Batch{}, access.ErrConflict
				}
				b := contract.Batch{}
				for range 120 {
					offset++
					text := fmt.Sprintf("orders log entry %d", offset)
					switch offset {
					case 1:
						text = "ERROR first batch"
					case 3, 4:
						text = "repeated"
					case 700:
						text = "password=should-never-be-stored"
					case 719:
						text = "WARN slow request"
					}
					b.Lines = append(b.Lines, contract.Entry{At: first + offset, Text: text})
				}
				b.Next = contract.Cursor{Offset: offset, Bookmark: "provider-private-mark"}
				return b, nil
			})}}
		if err := s.EnableHistory(key); err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := restart()
	save := func(v api.LogSource) api.LogSource {
		t.Helper()
		review, err := s.Review(owner, api.LogReview{Source: v})
		if err != nil {
			t.Fatal(err)
		}
		v, err = s.Apply(owner, api.LogApply{Source: v, Token: review.Token})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := api.LogSource{Name: "orders", Target: "host1", Kind: "journal", Selector: "orders.service", Enabled: true, Follow: true, RetentionDays: 7}
	bad := v
	bad.Follow = false
	if _, err := s.Review(owner, api.LogReview{Source: bad}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("history on an on-demand reader", err)
	}
	v = save(v)
	for range 6 {
		s = restart()
		cursor, err := s.Open(reader, api.LogRequest{LogRef: v.LogRef, Position: "tail"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.Poll(reader, cursor); err != nil {
			t.Fatal(err)
		}
		if err = s.Close(reader, cursor); err != nil {
			t.Fatal(err)
		}
		h.now = h.now.Add(time.Second)
	}
	s = restart()
	q := api.LogHistoryQuery{LogRef: v.LogRef}
	if page, err := s.History(limited, q); !errors.Is(err, access.ErrDenied) || len(page.Lines) > 0 {
		t.Fatal("target permission", err)
	}
	want := int64(720)
	for {
		page, err := s.History(reader, q)
		if err != nil || len(page.Lines) == 0 || len(page.Lines) > 100 {
			t.Fatal("page", err)
		}
		for _, line := range page.Lines {
			if line.Sequence != want || line.At != first+want || want == 700 && line.Text != "[已脱敏]" {
				t.Fatalf("unexpected line %d", want)
			}
			want--
		}
		if page.Before == 0 {
			break
		}
		if page.Before != want+1 {
			t.Fatal("cursor")
		}
		q.Before = page.Before
	}
	if want != 0 || offset != 720 {
		t.Fatal("lost or reread a batch", want, offset)
	}
	q = api.LogHistoryQuery{LogRef: v.LogRef, Level: "error", Filter: "FIRST"}
	if _, err := s.History(reader, q); !errors.Is(err, access.ErrDenied) {
		t.Fatal("filter", err)
	}
	page, err := s.History(owner, q)
	if err != nil || len(page.Lines) != 0 || page.Before == 0 {
		t.Fatal("scan boundary", err)
	}
	q.Before = page.Before
	page, err = s.History(owner, q)
	if err != nil || len(page.Lines) != 1 || page.Lines[0].Sequence != 1 {
		t.Fatal("old match", err)
	}
	q = api.LogHistoryQuery{LogRef: v.LogRef, From: first + 3, Until: first + 4}
	page, err = s.History(owner, q)
	if err != nil || len(page.Lines) != 2 || page.Lines[0].Text != "repeated" || page.Lines[1].Text != "repeated" {
		t.Fatal("time interval or duplicate text", err)
	}
	var line, mark []byte
	if err = h.db.Read().QueryRow("SELECT sealed FROM log_history WHERE sequence=720").Scan(&line); err != nil {
		t.Fatal(err)
	}
	if err = h.db.Read().QueryRow("SELECT sealed FROM log_positions").Scan(&mark); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(line, []byte("orders log entry")) || bytes.Contains(mark, []byte("provider-private-mark")) {
		t.Fatal("plaintext")
	}
	if err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE log_history SET expires_at=0 WHERE sequence<720")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	q = api.LogHistoryQuery{LogRef: v.LogRef}
	if page, err = s.History(reader, q); err != nil || len(page.Lines) != 1 || page.Lines[0].Sequence != 720 {
		t.Fatal("expired data", err)
	}
	v = save(v)
	if _, err = s.History(reader, q); !errors.Is(err, access.ErrConflict) {
		t.Fatal("old revision", err)
	}
	q.LogRef = v.LogRef
	if page, err = s.History(reader, q); err != nil || len(page.Lines) != 0 {
		t.Fatal("revision reset", err)
	}
	var count int
	if err = h.db.Read().QueryRow("SELECT (SELECT count(*) FROM log_history)+(SELECT count(*) FROM log_positions)").Scan(&count); err != nil || count != 0 {
		t.Fatal("unremoved archive", err)
	}
	if err = h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.History(reader, q); !errors.Is(err, access.ErrDenied) {
		t.Fatal("collector revoked", err)
	}
}
