package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"

	wire "github.com/Yui100901/matrestra/protocol/control"
	"github.com/Yui100901/matrestra/sdk/control"
)

// A local form can select only these two contracts. The room comes from
// provisioning. Versions and limits come from the authenticated catalog.
type choices struct {
	Meeting, Dim    int64
	Min, Max, Level int
}

func offered(c wire.Catalog) choices {
	var out choices
	for _, op := range c.Operations {
		switch op.Key {
		case "meeting":
			if op.Version > out.Meeting && len(op.Inputs) == 0 {
				out.Meeting = op.Version
			}
		case "dim":
			if op.Version <= out.Dim || len(op.Inputs) != 1 {
				continue
			}
			f := op.Inputs[0]
			if f.Key != "brightness" || f.Type != "integer" || !f.Required || f.Unit != "%" ||
				f.Minimum == nil || f.Maximum == nil || len(f.Choices) != 0 {
				continue
			}
			lo, hi := math.Ceil(max(0, *f.Minimum)), math.Floor(min(100, *f.Maximum))
			if lo <= hi {
				out.Dim, out.Min, out.Max = op.Version, int(lo), int(hi)
				out.Level = min(out.Max, max(out.Min, 50))
			}
		}
	}
	return out
}

type intent struct {
	operation, key string
	version        int64
	inputs         json.RawMessage
}

type panel struct {
	choices
	Nonce    string
	Latest   *wire.Invocation
	Previous []wire.Invocation
	pending  *intent
	ready    bool
	Conflict bool
}

func (p *panel) Ready() bool { return p.ready }
func (p *panel) Retry() bool { return p.pending != nil }
func (p *panel) Locked() bool {
	if !p.ready || p.Retry() || p.Conflict {
		return true
	}
	if p.Latest == nil {
		return false
	}
	switch p.Latest.State {
	case "success", "failed", "partial":
		return false
	}
	return true
}

func (p *panel) form(v url.Values) *intent {
	if p.Nonce == "" || v.Get("nonce") != p.Nonce || !p.ready {
		return nil
	}
	for _, values := range v {
		if len(values) != 1 {
			return nil
		}
	}
	if p.Retry() {
		if v.Get("action") == "retry" && len(v) == 2 {
			return p.pending
		}
		return nil
	}
	if p.Locked() {
		return nil
	}
	switch v.Get("action") {
	case "meeting":
		if p.Meeting > 0 && len(v) == 2 {
			return &intent{"meeting", rand.Text(), p.Meeting, json.RawMessage("{}")}
		}
	case "dim":
		level, err := strconv.Atoi(v.Get("brightness"))
		if p.Dim > 0 && len(v) == 3 && err == nil && strconv.Itoa(level) == v.Get("brightness") && p.Min <= level && level <= p.Max {
			return &intent{"dim", rand.Text(), p.Dim, json.RawMessage(fmt.Sprintf(`{"brightness":%d}`, level))}
		}
	}
	return nil
}

type roomAPI interface {
	Catalog(context.Context, string) (wire.Catalog, error)
	Submit(context.Context, string, string, int64, string, json.RawMessage) (wire.Accepted, error)
	Result(context.Context, string) (wire.Invocation, error)
}

func (p *panel) submit(ctx context.Context, api roomAPI, room string, in *intent) error {
	// Invalidate every copy of this form before attempting the network call.
	// A lost 202 can be recovered only with the same key, version and body.
	p.Nonce = rand.Text()
	first := p.pending == nil
	p.pending = in
	a, err := api.Submit(ctx, room, in.operation, in.version, in.key, in.inputs)
	if err != nil {
		var status *control.HTTPError
		if errors.As(err, &status) {
			switch status.Status {
			case http.StatusBadRequest, http.StatusTooManyRequests:
				if first {
					p.pending = nil
				}
			case http.StatusConflict:
				p.pending, p.Conflict = nil, true
			}
		}
		return err
	}
	if p.Latest != nil {
		p.Previous = append([]wire.Invocation{*p.Latest}, p.Previous[:min(3, len(p.Previous))]...)
	}
	p.Latest = &wire.Invocation{ID: a.ID, Key: in.operation, Version: in.version, InstanceID: room, State: "accepted", AcceptedAt: a.AcceptedAt}
	p.pending = nil
	return nil
}

func (p *panel) refresh(ctx context.Context, api roomAPI, room string) error {
	if p.Latest == nil {
		return nil
	}
	v, err := api.Result(ctx, p.Latest.ID)
	if err != nil {
		return err
	}
	if v.ID != p.Latest.ID || v.InstanceID != room || v.Version != p.Latest.Version || v.Key != p.Latest.Key {
		return control.ErrResponse
	}
	p.Latest = &v
	return nil
}

func (p *panel) load(ctx context.Context, api roomAPI, room string) error {
	p.ready = false
	c, err := api.Catalog(ctx, room)
	if err != nil {
		return err
	}
	v := offered(c)
	if p.Nonce == "" || v != p.choices {
		p.Nonce = rand.Text()
		p.choices = v
	}
	if err := p.refresh(ctx, api, room); err != nil {
		return err
	}
	p.ready = true
	return nil
}

func (t *tablet) failed(err error) {
	t.panel.ready = false
	var status *control.HTTPError
	if errors.As(err, &status) {
		switch status.Status {
		case http.StatusUnauthorized:
			t.clear("授权已失效，请重新授权。")
			return
		case http.StatusForbidden:
			t.panel, t.denied = panel{}, true
			t.notice = "当前授权无法访问此会议室。请核对授权后重新登录。"
			return
		case http.StatusBadRequest:
			t.notice = "操作参数不符合授权范围，请核对后再提交。"
			return
		case http.StatusTooManyRequests:
			t.notice = "调用次数已达上限，请联系授权人。"
			if status.RetryAfter > 0 {
				t.notice = fmt.Sprintf("调用过于频繁，请在 %d 秒后再试。", status.RetryAfter/time.Second)
			}
			return
		case http.StatusConflict:
			t.notice = "请求冲突，请先在控制台核实原调用。"
			return
		}
	}
	t.notice = "未能确认最新状态，请核对连接后刷新。"
}
