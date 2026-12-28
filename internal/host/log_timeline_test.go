package host

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/logs"
	stream "github.com/Yui100901/matrestra/internal/modules/logs/app"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/services"
	service "github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestLogTimeline(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, services.Bundle, logs.Bundle)
	_, owner, grant := h.operator(t, "timeline", "services.read", "logs.read", "logs.filter", "logs.create", "logs.collect", "logs.manage")
	_, reader, _ := h.operator(t, "viewonly", "services.read", "logs.read")
	first := h.now.UnixMilli()
	calls := 0
	adapter := stream.Stored(h.runtime(), "services",
		func(_ context.Context, _ *sql.Tx, _ string, v api.LogSource) (access.ObjectCheck, error) {
			return access.ObjectCheck{Point: "services.read", Target: service.Scope(v.Target)}, nil
		},
		func(_ context.Context, _ *sql.Tx, _, id string, _ contract.Cursor) (contract.Batch, error) {
			calls++
			b := contract.Batch{Next: contract.Cursor{Offset: 112}}
			for n := range 112 {
				text := fmt.Sprintf("line %d", n)
				if n == 107 {
					text = "password=hidden"
				}
				if n == 100 {
					text = "ERROR failed"
				}
				b.Lines = append(b.Lines, contract.Entry{At: first + int64(n/3), Text: text})
			}
			return b, nil
		})
	s := &stream.Service{Runtime: h.runtime(), Providers: map[string]stream.Adapter{"journal": adapter}}
	if err := s.EnableHistory(h.keyFor(t, stream.HistoryKeyPurpose)); err != nil {
		t.Fatal(err)
	}
	s.Deployment = func(_ context.Context, _ *sql.Tx, _ string, v api.LogSource, _ bool) ([]access.ObjectCheck, error) {
		if v.DeploymentID != v.Target || v.DeploymentRevision != 1 {
			return nil, access.ErrDenied
		}
		return []access.ObjectCheck{{Point: "services.read", Target: service.Scope(v.Target)}}, nil
	}
	s.ServiceName = func(_ context.Context, _ *sql.Tx, _, id string) (string, error) {
		if id == "other" {
			return "billing", nil
		}
		return "orders", nil
	}
	add := func(id string) api.LogRef {
		t.Helper()
		v := api.LogSource{Name: id, Kind: "journal", Target: id, Selector: "orders.service", Enabled: true, Follow: true,
			ProjectID: "store", DeploymentID: id, DeploymentRevision: 1, RetentionDays: 7}
		ticket, err := s.Review(owner, api.LogReview{Source: v})
		if err != nil {
			t.Fatal("review", err)
		}
		v, err = s.Apply(owner, api.LogApply{Source: v, Token: ticket.Token})
		if err != nil {
			t.Fatal("apply", err)
		}
		cursor, err := s.Open(owner, api.LogRequest{LogRef: v.LogRef, Position: "tail"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.Poll(owner, cursor); err != nil {
			t.Fatal(err)
		}
		return v.LogRef
	}
	a, b, other := add("server1"), add("server2"), add("other")
	q := api.LogTimelineQuery{ProjectID: "store", Service: "orders", Sources: []api.LogRef{b, a}}
	for _, history := range []bool{false, true} {
		query := q
		query.History = history
		seen := map[string]int{}
		var prev api.LogTimelineItem
		pages := 0
		for {
			p, err := s.Timeline(reader, query)
			if err != nil || len(p.Items) == 0 || len(p.Unseen) > 0 || pages > 3 {
				t.Fatal(history, "page", pages, len(p.Items), err)
			}
			for _, v := range p.Items {
				if v.SourceID != a.ID && v.SourceID != b.ID || v.Sequence != 112-int64(seen[v.SourceID]) {
					t.Fatal("missing or duplicate", v.SourceID, v.Sequence)
				}
				if prev.SourceID != "" && (v.At > prev.At || v.At == prev.At && v.SourceID > prev.SourceID) {
					t.Fatal("unstable ordering")
				}
				if v.Sequence == 108 && v.Text != "[已脱敏]" {
					t.Fatal("redaction")
				}
				seen[v.SourceID]++
				prev = v
			}
			pages++
			if p.Before == nil {
				break
			}
			query.Before = p.Before
		}
		if pages != 3 || seen[a.ID] != 112 || seen[b.ID] != 112 {
			t.Fatal("page boundary", history, seen)
		}
		query.Before = nil
		query.Level, query.Filter, query.From, query.Until = "error", "FAILED", first+33, first+33
		if p, err := s.Timeline(reader, query); !errors.Is(err, access.ErrDenied) || len(p.Items) != 0 {
			t.Fatal("filter without permission", err)
		}
		if p, err := s.Timeline(owner, query); err != nil || len(p.Items) != 2 {
			t.Fatal("filtered", history, len(p.Items), err)
		}
	}
	for _, refs := range [][]api.LogRef{{a, other}, {a, a}, {a, {ID: b.ID, Revision: 2}}} {
		in := q
		in.Sources = refs
		if p, err := s.Timeline(owner, in); err == nil || len(p.Items) != 0 {
			t.Fatal("invalid source set", err)
		}
	}
	bad := q
	bad.ProjectID = "elsewhere"
	if _, err := s.Timeline(owner, bad); !errors.Is(err, access.ErrDenied) {
		t.Fatal("project scope", err)
	}
	if calls != 3 {
		t.Fatal("timeline connected to provider", calls)
	}
	// Six streams have 672 lines. The oldest match in each source falls
	// beyond the 640-row scan limit. Resume from an empty page, including
	// ties in the middle of a timestamp, even if the source order changes.
	large := q
	large.History, large.Filter = true, "line 0"
	large.Sources = append(large.Sources, add("server3"), add("server4"), add("server5"), add("server6"))
	page, err := s.Timeline(owner, large)
	if err != nil || len(page.Items) != 0 || page.Before == nil {
		t.Fatal("missing scan cursor", page.Before, len(page.Items), err)
	}
	large.Before = page.Before
	large.Sources[0], large.Sources[5] = large.Sources[5], large.Sources[0]
	page, err = s.Timeline(owner, large)
	if err != nil || len(page.Items) != len(large.Sources) || page.Before != nil {
		t.Fatal("resume filtered timeline", page.Before, len(page.Items), err)
	}
	for i, line := range page.Items {
		if line.Text != "line 0" || line.Sequence != 1 || i > 0 && page.Items[i-1].SourceID <= line.SourceID {
			t.Fatal("wrong source order or duplicate after cursor", i)
		}
	}
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	for _, history := range []bool{false, true} {
		q.History = history
		if p, err := s.Timeline(reader, q); !errors.Is(err, access.ErrDenied) || len(p.Items) != 0 {
			t.Fatal("collector revoked", err)
		}
	}
}
