//go:build complete

package host

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	logs "github.com/Yui100901/matrestra/internal/modules/logs/app"
	stream "github.com/Yui100901/matrestra/internal/modules/logs/contract"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	telemetry "github.com/Yui100901/matrestra/internal/modules/telemetry/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

var signalReference = regexp.MustCompile(`^[A-Z2-7]{26}@[1-9][0-9]{0,15}$`)

func signalInputs(n api.GraphNode) map[string]string {
	v := make(map[string]string, len(n.Inputs))
	for _, p := range n.Inputs {
		if p.Value == nil {
			return nil
		}
		v[p.Name] = *p.Value
	}
	return v
}
func splitSignalRef(v string) (string, int64) {
	id, version, _ := strings.Cut(v, "@")
	rev, _ := strconv.ParseInt(version, 10, 64)
	return id, rev
}

type logWindow struct{ logs *logs.Service }

func (logWindow) Dependencies() []string { return []string{"telemetry"} }

func logProvider(s *logs.Service) graphs.Provider {
	return graphs.Provider{Handler: logWindow{s}, Spec: api.StepSpec{Provider: "logs", Type: "logs.window", Version: 1, Title: "设备日志窗口与通知", Timeout: 5, Recovery: "recompute",
		Permissions: []string{"logs.read", "logs.filter", "telemetry.events"},
		Inputs: []api.GraphPort{
			{Name: "source", Kind: "text", Label: "设备日志源标识@修订", Required: true},
			{Name: "seconds", Kind: "integer", Label: "回看秒数（1–86400）", Required: true},
			{Name: "limit", Kind: "integer", Label: "匹配上限（1–100）", Required: true},
			{Name: "level", Kind: "select", Label: "日志级别", Options: stream.Levels(), Required: true},
			{Name: "contains", Kind: "text", Label: "脱敏后包含的关键词"},
			{Name: "notify", Kind: "select", Label: "通知对象（不通知、本人、采集人）", Options: []string{"none", "self", "collector"}, Required: true},
			{Name: "quietUntil", Kind: "integer", Label: "静默至（Unix 毫秒，可选）"},
		}, Outputs: []api.GraphPort{
			{Name: "count", Kind: "integer", Label: "匹配条数", Required: true},
			{Name: "matched", Kind: "boolean", Label: "有匹配", Required: true},
			{Name: "delivery", Kind: "text", Label: "通知结果", Required: true},
		}}}
}

type windowQuery struct {
	source     api.LogRef
	filter     stream.Selection
	notify     string
	quietUntil int64
}

func windowInputs(n api.GraphNode) (windowQuery, bool) {
	v := signalInputs(n)
	id, rev := splitSignalRef(v["source"])
	q := windowQuery{source: api.LogRef{ID: id, Revision: rev}, notify: v["notify"]}
	q.filter.Level, q.filter.Contains = v["level"], v["contains"]
	q.filter.Seconds, _ = strconv.ParseInt(v["seconds"], 10, 64)
	q.filter.Limit, _ = strconv.Atoi(v["limit"])
	if raw, ok := v["quietUntil"]; ok {
		at, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || at < 0 || at > 253402300799999 {
			return q, false
		}
		q.quietUntil = at
	}
	return q, signalReference.MatchString(v["source"]) && q.filter.Valid() && (q.notify == "none" || q.notify == "self" || q.notify == "collector")
}
func (w logWindow) Validate(n api.GraphNode) string {
	if _, ok := windowInputs(n); !ok || n.Repeat > 1 || n.Continue {
		return "设备日志窗口仅接受固定日志源@修订和固定条件，请检查秒数、条数、通知方式及非敏感关键词。不可重复或失败后继续。"
	}
	return ""
}

type windowTarget struct {
	node       api.Node
	generation int64
	query      windowQuery
	recipient  access.Subject
}

func (w logWindow) target(ctx context.Context, tx *sql.Tx, op graphs.Operation) (windowTarget, error) {
	var t windowTarget
	q, ok := windowInputs(op.Dispatch.Node)
	if !ok {
		return t, access.ErrDenied
	}
	c, err := w.logs.SignalSource(ctx, tx, op.Actor, q.source, q.notify == "collector")
	if err != nil {
		return t, err
	}
	n, gen, err := signalDevice(ctx, tx, op.Actor.Space, c.Source.Target)
	if err != nil {
		return t, err
	}
	q.filter.Field = c.Source.Selector
	t = windowTarget{n.Node, gen, q, op.Actor}
	if q.notify == "none" {
		return t, nil
	}
	if q.notify == "collector" {
		t.recipient = c.Actor
	}
	for _, module := range []string{"events", "notices"} {
		if err := w.logs.Bus.Require(ctx, tx, module); err != nil {
			return t, err
		}
	}
	if err := eventService(w.logs.Runtime).RequireSubscription(ctx, tx, t.recipient, n.Node, "event."+q.filter.Field); err != nil {
		return t, err
	}
	return t, w.logs.Background(ctx, tx, t.recipient, "notices.read", nodes.Scope(n.Node))
}

func (w logWindow) Authorize(ctx context.Context, tx *sql.Tx, op graphs.Operation) error {
	_, err := w.target(ctx, tx, op)
	return err
}
func (w logWindow) Commit(ctx context.Context, tx *sql.Tx, op graphs.Operation) (domain.Result, error) {
	t, err := w.target(ctx, tx, op)
	if err != nil {
		return domain.Result{}, err
	}
	q := t.query
	now := w.logs.Bus.Now().UnixMilli()
	m, err := telemetry.MatchLogs(ctx, tx, op.Actor.Space, t.node, t.generation, q.filter, now)
	if errors.Is(err, access.ErrLimit) {
		return domain.Result{Status: "failed", Reason: "window_incomplete"}, nil
	}
	if err != nil {
		return domain.Result{}, err
	}
	state := "no_match"
	switch {
	case m.Count == 0:
	case q.notify == "none":
		state = "disabled"
	case m.SampledAt <= q.quietUntil:
		state = "muted"
	default:
		e, err := eventService(w.logs.Runtime).SignalEvent(ctx, tx, op.Actor.Space, t.node, q.filter.Field, m.Record)
		if errors.Is(err, access.ErrConflict) {
			return domain.Result{Status: "failed", Reason: "event_unavailable"}, nil
		}
		if err != nil {
			return domain.Result{}, err
		}
		written, err := noticeService(w.logs.Runtime).NotifyOnce(ctx, tx, t.recipient, t.node, e)
		if err != nil {
			return domain.Result{}, err
		}
		state = "duplicate"
		if written {
			state = "sent"
		}
	}
	if err := w.logs.Bus.Audit(ctx, tx, op.Job.Trace, "logs.window."+state, "ok"); err != nil {
		return domain.Result{}, err
	}
	return domain.Result{Status: "success", Outputs: []api.GraphValue{{Name: "count", Value: strconv.Itoa(m.Count)}, {Name: "matched", Value: strconv.FormatBool(m.Count > 0)}, {Name: "delivery", Value: state}}}, nil
}
