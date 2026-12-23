// Package device defines the transport-independent Matrestra device v1
// messages. It has no dependency on the platform, IAM or licensing stores.
package device

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"regexp"
	"time"
)

const (
	Version      = 1
	ControlLimit = 16 << 10
	DataLimit    = 32 << 10
	Lifetime     = time.Minute
	FutureSkew   = 5 * time.Second
	SessionIdle  = 15 * time.Minute
)

type Code string

const (
	OK          Code = "ok"
	Invalid     Code = "invalid_message"
	Denied      Code = "authentication_denied"
	Expired     Code = "message_expired"
	Replayed    Code = "already_consumed"
	Unavailable Code = "unavailable"
	Unsupported Code = "unsupported_operation"
	TooLarge    Code = "message_too_large"
)

var ErrInvalid = errors.New("invalid device message")
var identifier = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,80}$`)

type Request struct {
	Version     int             `json:"version"`
	ID          string          `json:"id"`
	Correlation string          `json:"correlation"`
	IssuedAt    int64           `json:"issuedAt"`
	ExpiresAt   int64           `json:"expiresAt"`
	Operation   string          `json:"operation"`
	Capability  int64           `json:"capability"`
	KeyVersion  int64           `json:"keyVersion"`
	Generation  int64           `json:"generation"`
	Session     string          `json:"session,omitempty"`
	Body        json.RawMessage `json:"body"`
}

type Enrollment struct {
	Space  string `json:"space"`
	TypeID string `json:"typeId"`
	Code   string `json:"code"`
}

type Challenge struct {
	Nonce     string `json:"nonce"`
	ExpiresAt int64  `json:"expiresAt"`
}
type Connect struct {
	Nonce string `json:"nonce"`
}

type Response struct {
	Version     int             `json:"version"`
	ID          string          `json:"id"`
	Correlation string          `json:"correlation"`
	ServerTime  int64           `json:"serverTime"`
	Code        Code            `json:"code"`
	DeviceID    string          `json:"deviceId,omitempty"`
	State       string          `json:"state,omitempty"`
	KeyVersion  int64           `json:"keyVersion,omitempty"`
	Generation  int64           `json:"generation,omitempty"`
	Session     string          `json:"session,omitempty"`
	IdleUntil   int64           `json:"idleUntil,omitempty"`
	Body        json.RawMessage `json:"body,omitempty"`
}

func NewRequest(now time.Time, op string, capability, keyVersion int64) Request {
	return Request{Version: Version, ID: rand.Text(), Correlation: rand.Text(), IssuedAt: now.UnixMilli(), ExpiresAt: now.Add(Lifetime).UnixMilli(),
		Operation: op, Capability: capability, KeyVersion: keyVersion, Body: json.RawMessage("{}")}
}

func Reply(now time.Time, req Request, code Code) Response {
	return Response{Version: Version, ID: rand.Text(), Correlation: req.ID, ServerTime: now.UnixMilli(), Code: code}
}

// Limit counts the complete encoded application message. No protocol
// fallback, compression, or decoding before the initial size check.
func Limit(operation string) int {
	switch operation {
	case "property", "event", "action":
		return DataLimit
	}
	return ControlLimit
}

func (r Request) Check(now time.Time) Code {
	if r.Version != Version || !identifier.MatchString(r.ID) || !identifier.MatchString(r.Correlation) ||
		r.Operation == "" || len(r.Operation) > 48 || r.KeyVersion <= 0 || r.Capability <= 0 || r.Generation < 0 ||
		r.Session != "" && !identifier.MatchString(r.Session) || len(r.Body) == 0 || r.Body[0] != '{' {
		return Invalid
	}
	if r.IssuedAt < now.Add(-Lifetime).UnixMilli() || r.IssuedAt > now.Add(FutureSkew).UnixMilli() ||
		r.ExpiresAt <= r.IssuedAt || r.ExpiresAt > r.IssuedAt+Lifetime.Milliseconds() || now.UnixMilli() >= r.ExpiresAt {
		return Expired
	}
	return OK
}
