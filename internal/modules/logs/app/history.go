package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"regexp"
	"strings"
	"unicode"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

var errorLine = regexp.MustCompile(`(?i)\b(error|fatal|panic|exception|err|failed|critical)\b|错误|失败|异常|\bstatus=5\d\d\b`)
var warningLine = regexp.MustCompile(`(?i)\b(warn|warning|timeout|degraded)\b|告警|超时|\bstatus=4\d\d\b`)

func matchesHistory(v api.LogLine, level, filter string) bool {
	if v.Notice != "" {
		return true
	}
	if filter != "" && !strings.Contains(strings.ToLower(v.Text), filter) {
		return false
	}
	if level == "" {
		return true
	}
	if errorLine.MatchString(v.Text) {
		return level == "error"
	}
	if warningLine.MatchString(v.Text) {
		return level == "warning"
	}
	return level == "normal"
}

func validHistoryFilter(from, until int64, filter, level string) bool {
	return from >= 0 && until >= 0 && (until == 0 || from <= until) &&
		len(filter) <= 128 && strings.IndexFunc(filter, unicode.IsControl) < 0 &&
		(level == "" || level == "normal" || level == "error" || level == "warning")
}

// Read newest first. Limit decryption work per transaction, including pages
// with no matching text. A nonzero Before always advances the search.
func (s *Service) History(ctx context.Context, in api.LogHistoryQuery) (api.LogHistoryPage, error) {
	out := api.LogHistoryPage{Lines: []api.LogLine{}}
	if in.ID == "" || in.Revision < 1 || in.Before < 0 || !validHistoryFilter(in.From, in.Until, in.Filter, in.Level) {
		return api.LogHistoryPage{}, access.ErrInvalid
	}
	filter := strings.ToLower(in.Filter)
	filtered := in.From != 0 || in.Until != 0 || in.Level != "" || filter != ""
	err := s.Run(ctx, "logs.history", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		c, err := s.live(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		if _, err = s.viewer(ctx, tx, c, filtered, false); err != nil {
			return err
		}
		if in.Revision != c.Source.Revision {
			return access.ErrConflict
		}
		if s.history == nil || !c.Source.Follow || c.Source.RetentionDays <= 0 {
			return access.ErrDenied
		}
		if err = s.Audit(ctx, tx, a, "logs.history", in.ID); err != nil {
			return err
		}
		const scanLimit = 640
		ceiling := in.Before
		if ceiling == 0 {
			ceiling = math.MaxInt64
		}
		rows, err := tx.QueryContext(ctx, `SELECT sequence,event_at,expires_at,sealed FROM log_history
WHERE space_id=?1 AND source_id=?2 AND revision=?3 AND expires_at>?4
  AND sequence<?5 AND (?6=0 OR event_at>=?6) AND (?7=0 OR event_at<=?7)
ORDER BY sequence DESC LIMIT ?8`, a.Space, in.ID, in.Revision, s.Bus.Now().UnixMilli(), ceiling, in.From, in.Until, scanLimit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		var before int64
		for n := 0; rows.Next(); n++ {
			if n == scanLimit || len(out.Lines) == pageSize {
				out.Before = before
				break
			}
			var at, expiry int64
			var sealed []byte
			if err = rows.Scan(&before, &at, &expiry, &sealed); err != nil {
				return err
			}
			raw, err := s.history.Open(nil, nil, sealed, historyBinding(c, "line", before, at, expiry))
			var line api.LogLine
			if err != nil || json.Unmarshal(raw, &line) != nil || line.Sequence != before || line.At != at {
				return access.ErrDenied
			}
			if matchesHistory(line, in.Level, filter) {
				out.Lines = append(out.Lines, line)
			}
		}
		return rows.Err()
	})
	if err != nil {
		return api.LogHistoryPage{}, err
	}
	return out, nil
}
