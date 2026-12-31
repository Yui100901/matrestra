package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestImageSearchRetention(t *testing.T) {
	now := time.Unix(4567890, 0)
	s := Service{Runtime: access.Runtime{Bus: &work.Bus{Now: func() time.Time { return now }}}}
	b := binding{Actor: access.Subject{Space: "a", Member: "reader"}, Registry: api.VaultUse{Target: "registry.x"}}
	pages := func() []imagePage { return s.imageIndex.recent(now, b.Actor) }
	s.rememberTags(b, "demo", "", []string{"v1", "/bad", "bad?token=secret"}, "")
	s.rememberTags(b, "demo", "v1", []string{"v2"}, "")
	if got := pages(); len(got) != 2 || len(got[1].items) != 1 || got[1].items[0].name != "demo:v1" {
		t.Fatal(got)
	}
	b.Actor.Space = "other"
	if len(pages()) != 0 {
		t.Fatal("scope leak")
	}
	b.Actor.Space = "a"
	b.Actor.MemberRevision++
	if len(pages()) != 0 {
		t.Fatal("revision leak")
	}
	b.Actor.MemberRevision--
	s.rememberTags(b, "demo", "", []string{"updated"}, "")
	if got := pages(); len(got) != 1 || got[0].items[0].name != "demo:updated" {
		t.Fatal(got)
	}
	s.rememberTags(b, "demo", "", nil, "")
	if len(pages()) != 0 {
		t.Fatal("empty refresh retained old pages")
	}
	for i := range 70 {
		b.Actor.Member = fmt.Sprint(i)
		s.rememberTags(b, "demo", "", []string{"version"}, "")
	}
	if len(s.imageIndex.pages) != 64 {
		t.Fatal("global bound", len(s.imageIndex.pages))
	}
	for i := range 20 {
		s.rememberTags(b, "demo", fmt.Sprint(i), []string{"more"}, "")
	}
	if len(pages()) != 12 {
		t.Fatal("member bound", len(pages()))
	}
	b.Policy = "rotated"
	s.rememberTags(b, "demo", "new", []string{"after"}, "")
	if len(pages()) != 1 {
		t.Fatal("policy changed")
	}
	now = now.Add(imageLifetime)
	if len(pages()) != 0 || len(s.imageIndex.pages) != 0 {
		t.Fatal("expired pages retained")
	}
}

func TestImageSearchPageBounds(t *testing.T) {
	var p imagePage
	for n := range 514 {
		if p.add("tag", "image", "") != (n < 512) {
			t.Fatal(n)
		}
	}
	p = imagePage{}
	if p.add("tag", "repo", string(make([]byte, 128<<10))) {
		t.Fatal("oversized page")
	}
}
