package model

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai/agent"
	"github.com/Yui100901/matrestra/internal/platform/egress"
)

var (
	ErrTransient = errors.New("model_unavailable")
	ErrQuota     = errors.New("model_quota")
	ErrTimeout   = errors.New("model_timeout")
	ErrDenied    = errors.New("model_denied")
	ErrInvalid   = errors.New("model_invalid")
)

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type answer struct {
	Choices []struct {
		Finish  string `json:"finish_reason"`
		Message struct {
			message
			Calls    json.RawMessage `json:"tool_calls"`
			Function json.RawMessage `json:"function_call"`
			Refusal  json.RawMessage `json:"refusal"`
		} `json:"message"`
	} `json:"choices"`
}

func present(v json.RawMessage) bool { return len(v) > 0 && !bytes.Equal(v, []byte("null")) }

// Complete accepts one non-streaming, text-only choice. Never include a
// response body, request, URL, or remote diagnostic in an error.
func (c *Catalog) Complete(ctx context.Context, m api.AssistantModel, p agent.Prompt, key []byte) (string, error) {
	if c != nil && c.preset != nil && c.preset.urls[m.ID] != "" {
		return c.preset.Complete(ctx, m, p, key)
	}
	if c == nil || c.urls[m.ID] == "" || m.Target != "model."+digest([3]string{m.ID, m.Model, c.urls[m.ID]}) {
		return "", ErrConfiguration
	}
	if len(key) == 0 || len(key) > 8192 || bytes.IndexFunc(key, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return "", ErrDenied
	}
	body, err := json.Marshal(struct {
		Model    string    `json:"model"`
		Messages []message `json:"messages"`
	}{m.Model, []message{{"system", p.System}, {"user", p.User}}})
	if err != nil || len(body) > 1<<20 || bytes.Contains(body, key) {
		return "", ErrInvalid
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.urls[m.ID], bytes.NewReader(body))
	if err != nil {
		return "", ErrConfiguration
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+string(key))
	resp, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		var cert *tls.CertificateVerificationError
		if errors.Is(err, egress.ErrDenied) || errors.As(err, &cert) {
			return "", ErrDenied
		}
		return "", ErrTransient
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case 401, 403, 407:
		return "", ErrDenied
	case 429:
		return "", ErrQuota
	case 408, 504:
		return "", ErrTimeout
	case 500, 502, 503:
		return "", ErrTransient
	default:
		return "", ErrInvalid
	}
	const limit = 512 << 10
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", ErrInvalid
	}
	var data answer
	if len(raw) > limit || !utf8.Valid(raw) || json.Unmarshal(raw, &data) != nil || len(data.Choices) != 1 {
		return "", ErrInvalid
	}
	choice := data.Choices[0]
	a := choice.Message
	if choice.Finish != "stop" || a.Role != "assistant" || present(a.Calls) || present(a.Function) || present(a.Refusal) || strings.TrimSpace(a.Content) == "" || len(a.Content) > 131072 || strings.ContainsRune(a.Content, 0) || strings.Contains(a.Content, string(key)) {
		return "", ErrInvalid
	}
	return a.Content, nil
}

// Attempt receives the remaining turn deadline, capped by this model's own
// limit. Only bounded transient failures may select the next frozen candidate.
type Attempt func(context.Context, api.AssistantModel) (string, error)

func Run(ctx context.Context, models []api.AssistantModel, attempt Attempt) (string, []api.AssistantAttempt, error) {
	frozen := append([]api.AssistantModel(nil), models...)
	history := []api.AssistantAttempt{}
	if _, ok := ctx.Deadline(); !ok || len(frozen) == 0 || attempt == nil {
		return "", history, ErrConfiguration
	}
	for _, m := range frozen {
		if err := ctx.Err(); err != nil {
			return "", history, err
		}
		started := time.Now()
		slot, stop := context.WithTimeout(ctx, time.Duration(m.TimeoutMS)*time.Millisecond)
		text, err := attempt(slot, m)
		expired := slot.Err()
		stop()
		item := api.AssistantAttempt{ID: m.ID, DurationMS: time.Since(started).Milliseconds()}
		retry := false
		switch {
		case ctx.Err() != nil:
			err = ctx.Err()
			item.State = "interrupted"
		case errors.Is(err, ErrDenied):
			item.State = "denied"
		case errors.Is(err, ErrInvalid):
			item.State = "invalid"
		case err != nil && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, ErrTimeout) && !errors.Is(err, ErrQuota) && !errors.Is(err, ErrTransient):
			item.State = "stopped"
		case expired != nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrTimeout):
			err = ErrTimeout
			item.State = "timeout"
			retry = true
		case errors.Is(err, ErrQuota):
			item.State = "quota"
			retry = true
		case errors.Is(err, ErrTransient):
			item.State = "unavailable"
			retry = true
		default:
			item.State = "ok"
		}
		history = append(history, item)
		if !retry {
			if err != nil {
				return "", history, err
			}
			return text, history, nil
		}
	}
	return "", history, ErrTransient
}
