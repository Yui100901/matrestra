package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"

	wire "github.com/Yui100901/matrestra/protocol/control"
)

var (
	ErrNetwork   = errors.New("control request interrupted")
	ErrResponse  = errors.New("unexpected control response")
	ErrResync    = errors.New("control event cursor requires resynchronization")
	identifier   = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,96}$`)
	operationKey = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)
	requestKey   = regexp.MustCompile(`^[A-Za-z0-9_:.~-]{1,128}$`)
)

// HTTPError contains bounded diagnostics only. Even on error never expose a
// response body, original request, Authorization field or transport message.
type HTTPError struct {
	Status          int
	Code, RequestID string
	RetryAfter      time.Duration
}

func (e *HTTPError) Error() string { return fmt.Sprintf("control HTTP %d (%s)", e.Status, e.Code) }
func (e *HTTPError) Is(target error) bool {
	return target == ErrDenied && (e.Status == 401 || e.Status == 403) || target == ErrResync && e.Status == 410
}
func responseError(r *http.Response) error {
	e := &HTTPError{Status: r.StatusCode, Code: "unexpected_status"}
	var v struct {
		Code      string `json:"code"`
		RequestID string `json:"requestId"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 2048)).Decode(&v) == nil {
		switch v.Code {
		case "invalid_token", "permission_denied", "invalid_request", "conflict", "rate_limited", "quota_exhausted", "resync_required", "internal_error":
			e.Code = v.Code
		}
		if identifier.MatchString(v.RequestID) {
			e.RequestID = v.RequestID
		}
	}
	if n, err := strconv.Atoi(r.Header.Get("Retry-After")); err == nil && n > 0 && n <= 86400 {
		e.RetryAfter = time.Duration(n) * time.Second
	}
	return e
}

func (s *Session) request(ctx context.Context, method, path string, body []byte) (*http.Request, error) {
	if s == nil || s.token == "" || !s.config.valid() {
		return nil, ErrConfig
	}
	req, err := http.NewRequestWithContext(ctx, method, s.config.Origin+"/open/v1"+path, bytes.NewReader(body))
	if err != nil {
		return nil, ErrConfig
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	return req, nil
}

func (s *Session) json(ctx context.Context, path, key string, body []byte, out any) error {
	verb, status := http.MethodGet, 200
	if body != nil {
		verb, status = http.MethodPost, 202
	}
	req, err := s.request(ctx, verb, path, body)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	res, err := s.config.client().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrNetwork
	}
	defer res.Body.Close()
	if res.StatusCode != status {
		return responseError(res)
	}
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return ErrNetwork
	}
	if len(data) > limit || json.Unmarshal(data, out) != nil {
		return ErrResponse
	}
	return nil
}

func (s *Session) Catalog(ctx context.Context, instance string) (wire.Catalog, error) {
	var v wire.Catalog
	if !identifier.MatchString(instance) {
		return v, ErrConfig
	}
	if err := s.json(ctx, "/instances/"+instance+"/operations", "", nil, &v); err != nil {
		return wire.Catalog{}, err
	}
	if v.InstanceID != instance || v.Operations == nil {
		return wire.Catalog{}, ErrResponse
	}
	return v, nil
}
func (s *Session) Properties(ctx context.Context, instance string) (wire.Properties, error) {
	var v wire.Properties
	if !identifier.MatchString(instance) {
		return v, ErrConfig
	}
	if err := s.json(ctx, "/instances/"+instance+"/properties", "", nil, &v); err != nil {
		return wire.Properties{}, err
	}
	if v.InstanceID != instance || v.Properties == nil {
		return wire.Properties{}, ErrResponse
	}
	return v, nil
}

// Submit never generates a replacement key. Save a unique key before the
// first submission and reuse it with the same version and JSON after a lost
// response. A successful return means only that an invocation is durable.
func (s *Session) Submit(ctx context.Context, instance, operation string, version int64, key string, inputs json.RawMessage) (wire.Accepted, error) {
	var v wire.Accepted
	if !identifier.MatchString(instance) || !operationKey.MatchString(operation) || version < 1 || !requestKey.MatchString(key) || len(inputs) > 16384 || !json.Valid(inputs) {
		return v, ErrConfig
	}
	path := fmt.Sprintf("/instances/%s/operations/%s/versions/%d/invocations", instance, operation, version)
	if err := s.json(ctx, path, key, inputs, &v); err != nil {
		return wire.Accepted{}, err
	}
	if !identifier.MatchString(v.ID) || v.StatusURL != "/open/v1/invocations/"+v.ID || v.AcceptedAt <= 0 {
		return wire.Accepted{}, ErrResponse
	}
	return v, nil
}

// Result always constructs its own URL on the provisioned origin.
func (s *Session) Result(ctx context.Context, id string) (wire.Invocation, error) {
	var v wire.Invocation
	if !identifier.MatchString(id) {
		return v, ErrConfig
	}
	if err := s.json(ctx, "/invocations/"+id, "", nil, &v); err != nil {
		return wire.Invocation{}, err
	}
	if v.ID != id || v.Targets == nil || v.Outputs == nil || v.State == "" {
		return wire.Invocation{}, ErrResponse
	}
	return v, nil
}
