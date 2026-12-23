// Package httpx is the HTTP boundary. Never send internal errors to a client.
package httpx

import (
	"crypto/rand"
	"encoding/json"
	"io"
	"mime"
	"net/http"

	"github.com/Yui100901/matrestra/api"
)

const RequestID = "X-Request-ID"

func Secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set(RequestID, rand.Text())
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		defer func() {
			if recover() != nil {
				Fail(w, 500, "internal_error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func Fail(w http.ResponseWriter, status int, code string) {
	JSON(w, status, api.Problem{Code: code, RequestID: w.Header().Get(RequestID)})
}

func JSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || typ != "application/json" {
		Fail(w, 415, "json_required")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if dec.Decode(dst) != nil || dec.Decode(new(any)) != io.EOF {
		Fail(w, 400, "invalid_request")
		return false
	}
	return true
}
