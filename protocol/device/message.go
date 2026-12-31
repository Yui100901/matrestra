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
	HTTPSPath      = "/device/v1/exchange"
	ContentType    = "application/jose"
	RequestTimeout = 10 * time.Second
	Version        = 1
	ControlLimit   = 16 << 10
	DataLimit      = 32 << 10
	Lifetime       = time.Minute
	FutureSkew     = 5 * time.Second
	SessionIdle    = 15 * time.Minute
)

type Code string

const (
	OK             Code = "ok"
	Invalid        Code = "invalid_message"
	Denied         Code = "authentication_denied"
	Expired        Code = "message_expired"
	Replayed       Code = "already_consumed"
	Unavailable    Code = "unavailable"
	Unsupported    Code = "unsupported_operation"
	TooLarge       Code = "message_too_large"
	BusinessDenied Code = "business_denied"
	Conflict       Code = "request_conflict"
	BindingQuota   Code = "binding_quota"
	SeatQuota      Code = "seat_quota"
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
	Server   bool         `json:"server,omitempty"`
	Space    string       `json:"space"`
	TypeID   string       `json:"typeId"`
	Code     string       `json:"code"`
	Software *SoftwareRef `json:"software,omitempty"`
}

type Challenge struct {
	Nonce     string `json:"nonce"`
	ExpiresAt int64  `json:"expiresAt"`
}
type Connect struct {
	Diagnostics     bool   `json:"diagnostics,omitempty"`
	Metrics         bool   `json:"metrics,omitempty"`
	ExclusiveServer bool   `json:"exclusiveServer,omitempty"`
	Nonce           string `json:"nonce"`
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

// Valid requires a closed error vocabulary and public-only rejections. The
// caller also verifies correlation, session and operation-specific values.
func (r Response) Valid() bool {
	if r.Version != Version || !identifier.MatchString(r.ID) || r.ServerTime <= 0 ||
		r.Correlation != "" && !identifier.MatchString(r.Correlation) {
		return false
	}
	switch r.Code {
	case OK:
		return r.Correlation != "" && identifier.MatchString(r.DeviceID) && r.Generation > 0 && r.KeyVersion > 0 &&
			(r.State == "active" || r.State == "pending") &&
			(r.Session == "" && r.IdleUntil == 0 || identifier.MatchString(r.Session) && r.IdleUntil > r.ServerTime &&
				r.IdleUntil <= r.ServerTime+SessionIdle.Milliseconds())
	case Invalid, Denied, Expired, Replayed, Unavailable, Unsupported, TooLarge, BusinessDenied, Conflict, BindingQuota, SeatQuota:
		return r.DeviceID == "" && r.State == "" && r.KeyVersion == 0 && r.Generation == 0 && r.Session == "" && r.IdleUntil == 0 && len(r.Body) == 0
	default:
		return false
	}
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
