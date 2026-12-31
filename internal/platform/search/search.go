// Package search combines narrow, already-authorized references from the
// installed features. No secondary copy of names or permissions is stored.
package search

import (
	"cmp"
	"container/heap"
	"context"
	"database/sql"
	"errors"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// A Provider applies its domain's normal read rules before calling Add.
// The context, transaction and collector may not outlive this call.
type Provider func(context.Context, *sql.Tx, access.Subject, *Collector) error

type source struct {
	module string
	find   Provider
	kinds  []string
}

// Names provides a space-scoped dictionary under the parent's own read
// rules. Providers never have to query another module's tables.
type Names func(context.Context, *sql.Tx, access.Subject) (map[string]string, error)

type Registry struct {
	access.Runtime
	sources []source
	parents map[string]Names
}

// RegisterNames supplies optional parent titles (e.g. the project of a
// repository). A dictionary is evaluated at most once per successful search.
func (r *Registry) RegisterNames(module string, names Names) {
	if r.parents == nil {
		r.parents = make(map[string]Names)
	}
	r.parents[module] = names
}

// Register is called only by the host at assembly time. A directory match
// is a fallback for the same native object and is therefore evaluated last.
func (r *Registry) Register(module string, find Provider, kinds ...string) {
	r.sources = append(r.sources, source{module, find, kinds})
	slices.SortStableFunc(r.sources, func(a, b source) int {
		if (a.module == "catalog") == (b.module == "catalog") {
			return 0
		}
		if a.module == "catalog" {
			return 1
		}
		return -1
	})
}

func Terms(text string) []string {
	return strings.Fields(strings.ToLower(text))
}

func Includes(text string, parts []string) bool {
	text = strings.ToLower(text)
	for _, p := range parts {
		if !strings.Contains(text, p) {
			return false
		}
	}
	return true
}

type key struct{ kind, parent, target, id string }
type ranked struct {
	hit  api.ResourceHit
	rank int
}

func compare(a, b ranked) int {
	return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(a.hit.Name, b.hit.Name),
		cmp.Compare(a.hit.Kind, b.hit.Kind), cmp.Compare(a.hit.Parent, b.hit.Parent),
		cmp.Compare(a.hit.ParentID, b.hit.ParentID), cmp.Compare(a.hit.TargetID, b.hit.TargetID), cmp.Compare(a.hit.ID, b.hit.ID))
}

// Keep at most the requested prefix of the ordered results. The exact count
// and cross-provider deduplication need keys, not every candidate payload.
type best []ranked

func (h best) Len() int           { return len(h) }
func (h best) Less(i, j int) bool { return compare(h[i], h[j]) > 0 }
func (h best) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *best) Push(v any)        { *h = append(*h, v.(ranked)) }
func (h *best) Pop() any {
	old := *h
	i := len(old) - 1
	item := old[i]
	*h = old[:i]
	return item
}
func (h *best) keep(v ranked, size int) {
	if len(*h) < size {
		heap.Push(h, v)
		return
	}
	if compare(v, (*h)[0]) < 0 {
		(*h)[0] = v
		heap.Fix(h, 0)
	}
}

type Collector struct {
	// Parents returns a read-only map for this request and transaction only.
	Parents       func(string) (map[string]string, error)
	terms         []string
	keyword, kind string
	size          int
	prev, seen    map[key]struct{}
	top           best
}

// Match spacing inside one authorized display name. Do not normalize an
// identifier, concatenate aliases, or join separate words in other scripts.
func compactName(name string) string {
	if strings.IndexFunc(name, unicode.IsSpace) < 0 {
		return name
	}
	var b strings.Builder
	var previous, gap bool
	for _, r := range name {
		if unicode.IsSpace(r) {
			gap = true
			continue
		}
		current := unicode.Is(unicode.Han, r) || unicode.IsDigit(r)
		if gap && !(previous && current) {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
		previous, gap = current, false
	}
	return b.String()
}

// Add accepts only safe display fields. Aliases (e.g. readable tag names)
// may contribute matches but never become a response field or a route.
func (c *Collector) Add(v api.ResourceHit, aliases ...string) {
	if v.ID == "" || v.Kind == "" || c.kind != "" && c.kind != v.Kind {
		return
	}
	k := key{v.Kind, v.ParentID, v.TargetID, v.ID}
	if _, ok := c.prev[k]; ok {
		return
	}
	if _, ok := c.seen[k]; ok {
		return
	}
	rank := 3
	switch {
	case strings.EqualFold(v.ID, c.keyword):
		rank = 0
	case strings.EqualFold(v.Name, c.keyword) || strings.EqualFold(compactName(v.Name), compactName(c.keyword)):
		rank = 1
	default:
		hay := strings.Join([]string{v.ID, v.Name, compactName(v.Name), v.Kind, v.ParentID, v.Parent, compactName(v.Parent), strings.Join(aliases, " ")}, " ")
		if !Includes(hay, c.terms) {
			return
		}
		if strings.HasPrefix(strings.ToLower(v.Name), c.keyword) {
			rank = 2
		}
	}
	c.seen[k] = struct{}{}
	c.top.keep(ranked{v, rank}, c.size)
}

func (r *Registry) Search(ctx context.Context, q api.ResourceQuery) (api.ResourceResults, error) {
	if q.Limit == 0 {
		q.Limit = 20
	}
	parts := Terms(q.Keyword)
	if len(parts) == 0 || utf8.RuneCountInString(q.Keyword) > 128 || len(q.Kind) > 32 ||
		q.Offset < 0 || q.Limit < 1 || q.Limit > 100 || q.Offset > math.MaxInt-q.Limit {
		return api.ResourceResults{}, access.ErrInvalid
	}
	out := api.ResourceResults{Items: []api.ResourceHit{}}
	err := r.Run(ctx, "resources.search", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		size := q.Offset + q.Limit
		known := map[key]struct{}{}
		labels := make(map[string]map[string]string)
		var top best
		for _, p := range r.sources {
			if q.Kind != "" && !slices.Contains(p.kinds, q.Kind) {
				continue
			}
			col := Collector{terms: parts, keyword: strings.Join(parts, " "), kind: q.Kind, size: size, prev: known, seen: map[key]struct{}{}}
			// Use one policy snapshot. A provider timeout discards its own
			// uncommitted page and leaves other sources available for retry.
			sub, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
			col.Parents = func(module string) (map[string]string, error) {
				if cached, ok := labels[module]; ok {
					return cached, nil
				}
				load := r.parents[module]
				if load == nil {
					return nil, work.ErrUnavailable
				}
				if err := r.Bus.Require(sub, tx, module); err != nil {
					return nil, err
				}
				names, err := load(sub, tx, a)
				if err == nil {
					labels[module] = names
				}
				return names, err
			}
			err := r.Bus.Require(sub, tx, p.module)
			if err == nil {
				err = p.find(sub, tx, a, &col)
			}
			if err == nil {
				err = sub.Err()
			}
			cancel()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, access.ErrSession) {
				return err
			}
			if errors.Is(err, work.ErrUnavailable) || errors.Is(err, access.ErrDenied) {
				continue
			}
			if err != nil {
				out.Partial = true
				continue
			}
			maps.Copy(known, col.seen)
			for _, v := range col.top {
				top.keep(v, size)
			}
		}
		out.Total = len(known)
		slices.SortFunc(top, compare)
		for _, v := range top[min(q.Offset, len(top)):] {
			out.Items = append(out.Items, v.hit)
		}
		return nil
	})
	if err != nil {
		return api.ResourceResults{}, err
	}
	return out, nil
}
