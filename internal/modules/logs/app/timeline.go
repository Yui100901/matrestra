package app

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Timeline reads only material already collected by the authorized followers.
// It does not create subscriptions or send a new command to any server.
func (s *Service) Timeline(ctx context.Context, in api.LogTimelineQuery) (api.LogTimelinePage, error) {
	out := api.LogTimelinePage{Items: []api.LogTimelineItem{}}
	if in.ProjectID == "" || in.Service == "" || len(in.Sources) == 0 || len(in.Sources) > 64 ||
		!validHistoryFilter(in.From, in.Until, in.Filter, in.Level) {
		return api.LogTimelinePage{}, access.ErrInvalid
	}
	filtered := in.From != 0 || in.Until != 0 || in.Level != "" || in.Filter != ""
	in.Filter = strings.ToLower(in.Filter)
	err := s.Run(ctx, "logs.timeline", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if s.ServiceName == nil || (in.History && s.history == nil) {
			return access.ErrDenied
		}
		sources := make(map[string]Collection, len(in.Sources))
		for _, ref := range in.Sources {
			if _, duplicate := sources[ref.ID]; duplicate || ref.ID == "" || ref.Revision < 1 {
				return access.ErrInvalid
			}
			c, err := s.live(ctx, tx, a.Space, ref.ID)
			if err != nil {
				return err
			}
			if _, err = s.viewer(ctx, tx, c, filtered, false); err != nil {
				return err
			}
			v := c.Source
			if v.Revision != ref.Revision {
				return access.ErrConflict
			}
			if v.ProjectID != in.ProjectID || v.DeploymentID == "" || !v.Follow || !v.Enabled ||
				(in.History && v.RetentionDays <= 0) {
				return access.ErrDenied
			}
			service, err := s.ServiceName(ctx, tx, a.Space, v.DeploymentID)
			if err != nil || service != in.Service {
				return access.ErrDenied
			}
			sources[ref.ID] = c
		}
		if p := in.Before; p != nil {
			if _, ok := sources[p.SourceID]; !ok || p.At < 0 || p.Sequence < 1 {
				return access.ErrInvalid
			}
		}
		if in.History {
			if err := s.Audit(ctx, tx, a, "logs.timeline", in.ProjectID); err != nil {
				return err
			}
			return s.retainedTimeline(ctx, tx, a.Space, sources, in, &out)
		}
		s.pool.liveTimeline(sources, in, &out)
		return nil
	})
	if err != nil {
		return api.LogTimelinePage{}, err
	}
	return out, nil
}

func point(v api.LogTimelineItem) api.LogTimelinePoint {
	return api.LogTimelinePoint{At: v.At, SourceID: v.SourceID, Sequence: v.Sequence}
}

// The in-memory ordering and SQL keyset must have the same tie breakers.
func comparePoint(a, b api.LogTimelinePoint) int {
	return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.SourceID, b.SourceID), cmp.Compare(a.Sequence, b.Sequence))
}

func (r *registry) liveTimeline(sources map[string]Collection, in api.LogTimelineQuery, out *api.LogTimelinePage) {
	// Copy each bounded ring under the lock. Filtering and sorting must not
	// stall other console readers or a background collection.
	buffers := make([][]api.LogLine, len(in.Sources))
	r.Lock()
	for i, ref := range in.Sources {
		if w := r.windows[sources[ref.ID]]; w != nil {
			buffers[i] = slices.Clone(w.lines)
		} else {
			out.Unseen = append(out.Unseen, ref.ID)
		}
	}
	r.Unlock()
	for i, lines := range buffers {
		for _, line := range lines {
			v := api.LogTimelineItem{SourceID: in.Sources[i].ID, LogLine: line}
			if line.At < in.From || in.Until != 0 && line.At > in.Until ||
				in.Before != nil && comparePoint(point(v), *in.Before) >= 0 || !matchesHistory(line, in.Level, in.Filter) {
				continue
			}
			out.Items = append(out.Items, v)
		}
	}
	slices.SortFunc(out.Items, func(a, b api.LogTimelineItem) int { return comparePoint(point(b), point(a)) })
	if len(out.Items) > pageSize {
		out.Items = out.Items[:pageSize]
		last := point(out.Items[pageSize-1])
		out.Before = &last
	}
}

// Scan more than one page only to skip non-matching encrypted text. The
// cursor follows the last checked row even when no line matched this page.
func (s *Service) retainedTimeline(ctx context.Context, tx *sql.Tx, space string, sources map[string]Collection, in api.LogTimelineQuery, out *api.LogTimelinePage) error {
	const scanLimit = 640
	// One ordered index scan per source lets SQLite merge already-sorted
	// streams. Joining all rows with json_each would sort even years of
	// history before the LIMIT. Only the number of streams affects the SQL.
	end := in.Until
	if end == 0 {
		end = math.MaxInt64
	}
	var before api.LogTimelinePoint
	if in.Before != nil {
		before = *in.Before
		end = min(end, before.At)
	}
	args := []any{space, s.Bus.Now().UnixMilli(), in.From, end, before.Sequence, before.At, before.SourceID}
	const stream = `SELECT source_id,sequence,event_at,expires_at,sealed FROM log_history
 WHERE space_id=?1 AND expires_at>?2 AND event_at BETWEEN ?3 AND ?4
 AND (?5=0 OR (event_at,source_id,sequence)<(?6,?7,?5))
 AND source_id=? AND revision=?`
	parts := make([]string, len(in.Sources))
	for i, ref := range in.Sources {
		parts[i] = stream
		args = append(args, ref.ID, ref.Revision)
	}
	args = append(args, scanLimit+1)
	rows, err := tx.QueryContext(ctx, strings.Join(parts, " UNION ALL ")+
		" ORDER BY event_at DESC,source_id DESC,sequence DESC LIMIT ?", args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var last api.LogTimelinePoint
	for n := 0; rows.Next(); n++ {
		if n == scanLimit || len(out.Items) == pageSize {
			out.Before = &last
			break
		}
		var expiry int64
		var sealed []byte
		if err = rows.Scan(&last.SourceID, &last.Sequence, &last.At, &expiry, &sealed); err != nil {
			return err
		}
		c, ok := sources[last.SourceID]
		if !ok {
			return access.ErrDenied
		}
		raw, err := s.history.Open(nil, nil, sealed, historyBinding(c, "line", last.Sequence, last.At, expiry))
		var line api.LogLine
		if err != nil || json.Unmarshal(raw, &line) != nil || line.Sequence != last.Sequence || line.At != last.At {
			return access.ErrDenied
		}
		if matchesHistory(line, in.Level, in.Filter) {
			out.Items = append(out.Items, api.LogTimelineItem{SourceID: last.SourceID, LogLine: line})
		}
	}
	return rows.Err()
}
