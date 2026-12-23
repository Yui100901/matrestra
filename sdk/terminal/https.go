package terminal

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/Yui100901/matrestra/protocol/device"
)

// ErrTransport reports loss of contact without exposing URLs, bodies or TLS
// diagnostics. Protocol rejections and malformed responses are separate.
var ErrTransport = errors.New("device service unreachable")

// NewHTTPS takes an HTTPS origin, not an arbitrary endpoint. A nil pool uses
// system trust. Requests never follow redirects or forward process cookies,
// credentials, proxy settings or client-selected identity headers.
func NewHTTPS(origin string, roots *x509.CertPool) (Transport, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawPath != "" ||
		(u.Path != "" && u.Path != "/") || strings.ContainsAny(origin, "?#") || strings.HasSuffix(u.Host, ":") {
		return nil, device.ErrInvalid
	}
	u.Path = device.HTTPSPath
	endpoint := u.String()
	if roots != nil {
		roots = roots.Clone()
	}
	client := &http.Client{
		Timeout: device.RequestTimeout,
		Transport: &http.Transport{
			TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots},
			TLSHandshakeTimeout:    device.RequestTimeout,
			MaxResponseHeaderBytes: 16 << 10,
			DisableCompression:     true,
			IdleConnTimeout:        device.RequestTimeout,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return func(ctx context.Context, packet []byte) (device.Response, error) {
		var zero device.Response
		if len(packet) == 0 || len(packet) > device.DataLimit {
			return zero, device.ErrInvalid
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(packet))
		if err != nil {
			return zero, device.ErrInvalid
		}
		req.Header.Set("Content-Type", device.ContentType)
		req.Header.Set("Accept", "application/json")
		res, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return zero, ctx.Err()
			}
			var cert *tls.CertificateVerificationError
			if errors.As(err, &cert) {
				return zero, device.ErrInvalid
			}
			var op *net.OpError
			var timeout net.Error
			if errors.Is(err, io.EOF) || errors.As(err, &op) && (op.Op == "dial" || op.Op == "read" || op.Op == "write") ||
				errors.As(err, &timeout) && timeout.Timeout() {
				return zero, ErrTransport
			}
			// TLS alerts and malformed HTTP are not evidence of an outage.
			return zero, device.ErrInvalid
		}
		defer res.Body.Close()
		typ, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
		if err != nil || typ != "application/json" || len(res.Header.Values("Content-Type")) != 1 || res.Header.Get("Content-Encoding") != "" ||
			(res.StatusCode != http.StatusOK && res.StatusCode != http.StatusRequestEntityTooLarge && res.StatusCode != http.StatusServiceUnavailable) {
			return zero, device.ErrInvalid
		}
		limit := device.ControlLimit
		if n, ok := ctx.Value(responseLimit{}).(int); ok && n == device.DataLimit {
			limit = n
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, int64(limit+1)))
		defer clear(raw)
		var out device.Response
		if err != nil || len(raw) > limit || device.Decode(raw, &out) != nil || !out.Valid() ||
			res.StatusCode == http.StatusRequestEntityTooLarge && out.Code != device.TooLarge ||
			res.StatusCode == http.StatusServiceUnavailable && out.Code != device.Unavailable {
			return zero, device.ErrInvalid
		}
		return out, nil
	}, nil
}

type responseLimit struct{}
