package reader

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/remote"
)

func TestJournalBoundsAndReceipt(t *testing.T) {
	var data bytes.Buffer
	row := func(n int) {
		fmt.Fprintf(&data, `{"__CURSOR":"s=%d","_BOOT_ID":"boot","__REALTIME_TIMESTAMP":"1000","MESSAGE":"hello"}`+"\n", n)
	}
	cur := contract.Cursor{Bookmark: "s=0", Epoch: "boot"}
	row(0)
	row(1)
	for _, status := range []int{1, 124, 137, 141} {
		if b, err := journalResult(data.Bytes(), status, cur); err == nil || len(b.Lines) != 0 || b.Next.Bookmark != "" {
			t.Fatal("accepted partial page", status)
		}
	}
	if b, err := journalResult(data.Bytes(), 0, cur); err != nil || len(b.Lines) != 1 || b.More || b.Next.Bookmark != "s=1" {
		t.Fatal("missing new entry", err)
	}
	for i := 2; i < 130; i++ {
		row(i)
	}
	for _, status := range []int{0, 141} {
		if b, err := journalResult(data.Bytes(), status, cur); err != nil || len(b.Lines) != 128 || !b.More || b.Next.Bookmark != "s=128" {
			t.Fatal("lookahead advanced cursor", status, err)
		}
	}
	row(130)
	for _, raw := range [][]byte{data.Bytes(), []byte("{}\n"), []byte("unfinished")} {
		if _, err := journalResult(raw, 0, cur); err == nil {
			t.Fatal("invalid page accepted")
		}
	}
}

func TestHostRejectsMalformedSelectorsAndCursorsBeforeSSH(t *testing.T) {
	for _, tc := range []struct {
		unit string
		cur  contract.Cursor
	}{
		{"one.service\nother.service", contract.Cursor{}},
		{"--all", contract.Cursor{}},
		{"one.service", contract.Cursor{Bookmark: "bad\nline"}},
		{"one.service", contract.Cursor{Bookmark: strings.Repeat("a", 1025)}},
		{"one.service", contract.Cursor{Offset: -1}},
	} {
		src := api.LogSource{Name: "fixture", Kind: "journal", Target: "test", Selector: tc.unit}
		if _, err := Host(remote.Session{}, src, tc.cur); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("accepted invalid input", err)
		}
	}
}
