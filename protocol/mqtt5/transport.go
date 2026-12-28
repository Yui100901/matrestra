package mqtt5

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/coder/websocket"
)

const packetLimit = device.DataLimit + 4096

var (
	ErrClosed         = errors.New("broker connection unavailable")
	ErrRefused        = errors.New("broker request refused")
	ErrCertificate    = errors.Join(ErrRefused, errors.New("broker certificate rejected"))
	ErrAuthentication = errors.Join(ErrRefused, errors.New("broker authentication refused"))
)

type Config struct {
	URL, Username string
	Password      []byte
	Roots         *x509.CertPool
}

func (c Config) Valid() bool {
	u, err := url.Parse(c.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawPath != "" || strings.ContainsAny(c.URL, "?#") || strings.HasSuffix(u.Host, ":") ||
		len(c.Username) == 0 || len(c.Username) > 128 || strings.ContainsAny(c.Username, "\x00\r\n") || len(c.Password) == 0 || len(c.Password) > 4096 {
		return false
	}
	if u.Port() != "" {
		p, err := strconv.Atoi(u.Port())
		if err != nil || p < 1 || p > 65535 {
			return false
		}
	}
	switch u.Scheme {
	case "mqtts":
		return u.Port() != "" && (u.Path == "" || u.Path == "/")
	case "wss":
		return u.Path != "" && !strings.Contains(u.Path, "//") && !strings.Contains(u.Path, "..")
	}
	return false
}

func (c Config) dial(ctx context.Context) (net.Conn, error) {
	if !c.Valid() {
		return nil, device.ErrInvalid
	}
	u, _ := url.Parse(c.URL)
	cfg := &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS13, RootCAs: c.Roots}
	var conn net.Conn
	var err error
	if u.Scheme == "mqtts" {
		conn, err = (&tls.Dialer{Config: cfg}).DialContext(ctx, "tcp", u.Host)
	} else {
		client := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg, TLSHandshakeTimeout: device.RequestTimeout, MaxResponseHeaderBytes: 16 << 10, DisableCompression: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		var ws *websocket.Conn
		var res *http.Response
		ws, res, err = websocket.Dial(ctx, c.URL, &websocket.DialOptions{HTTPClient: client, Subprotocols: []string{"mqtt"}})
		if err == nil {
			if ws.Subprotocol() != "mqtt" {
				ws.CloseNow()
				return nil, ErrRefused
			}
			conn = websocket.NetConn(context.Background(), ws, websocket.MessageBinary)
			ws.SetReadLimit(packetLimit)
		} else if res != nil {
			return nil, ErrRefused
		}
	}
	if err != nil {
		var cert *tls.CertificateVerificationError
		if errors.As(err, &cert) {
			return nil, ErrCertificate
		}
		return nil, ErrClosed
	}
	return &boundedConn{Conn: conn, reader: bufio.NewReader(conn)}, nil
}

// Check the fixed header before the packet decoder allocates its payload.
// The broker's negotiated Maximum Packet Size alone is not a local bound.
type boundedConn struct {
	net.Conn
	reader    *bufio.Reader
	remaining int
}

func (c *boundedConn) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	if c.remaining == 0 {
		size := 0
		for i := 0; i < 4; i++ {
			head, err := c.reader.Peek(i + 2)
			if err != nil {
				return 0, err
			}
			last := head[i+1]
			size |= int(last&127) << (7 * i)
			if size+i+2 > packetLimit {
				return 0, device.ErrInvalid
			}
			if last&128 == 0 {
				if i > 0 && last == 0 {
					return 0, device.ErrInvalid
				}
				c.remaining = size + i + 2
				break
			}
		}
		if c.remaining == 0 {
			return 0, device.ErrInvalid
		}
	}
	n, err := c.reader.Read(b[:min(len(b), c.remaining)])
	c.remaining -= n
	return n, err
}
func (c *boundedConn) Write(b []byte) (int, error) {
	if err := c.Conn.SetWriteDeadline(time.Now().Add(device.RequestTimeout)); err != nil {
		return 0, err
	}
	return c.Conn.Write(b)
}
