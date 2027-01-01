// Package transport sends fixed, redacted notifications over authenticated
// TLS. It never logs SMTP replies, recipients, addresses or credential bytes.
package transport

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/egress"
)

type Message struct {
	ID, To, Kind, Code string
}

type Sender interface {
	Send(context.Context, api.SMTP, []byte, Message) string
}

const (
	Accepted = "sent"
	Retry    = "temporary"
	Rejected = "rejected"
	Unknown  = "unknown"
)

type SMTP struct {
	// These overrides are private to the protocol tests.
	dial  func(context.Context, string, string) (net.Conn, error)
	roots *x509.CertPool
}

var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
var deliveryID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
var verificationCode = regexp.MustCompile(`^[0-9]{8}$`)
var local = regexp.MustCompile(`^[a-zA-Z0-9_+.-]{1,64}$`)

func domain(value string) bool {
	parts := strings.Split(value, ".")
	if len(parts) < 2 || net.ParseIP(value) != nil {
		return false
	}
	for _, label := range parts {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func Address(address string) bool {
	name, host, ok := strings.Cut(address, "@")
	if !ok || len(address) > 254 || !local.MatchString(name) || !domain(strings.ToLower(host)) {
		return false
	}
	parsed, err := mail.ParseAddress(address)
	return err == nil && parsed.Address == address && parsed.Name == ""
}

func Target(v api.SMTP) string {
	return "smtp." + v.Host + "." + strconv.Itoa(v.Port)
}
func Valid(v api.SMTP) bool {
	return domain(v.Host) && len(Target(v)) <= 128 && (v.Port == 465 || v.Port == 587) && Address(v.From) &&
		v.Username != "" && len(v.Username) <= 128 && strings.IndexFunc(v.Username, func(r rune) bool { return r < 33 || r > 126 }) < 0
}

func content(v api.SMTP, m Message) []byte {
	subject, body := "Matrestra 邮件通道测试", "测试邮件已送达。"
	switch m.Kind {
	case "verify":
		subject, body = "Matrestra 邮箱验证", "邮箱验证码为 "+m.Code+"，10 分钟内有效。请勿转发。如非本人申请，请忽略此邮件。"
	case "device":
		subject, body = "Matrestra 设备告警", "设备告警状态发生变化。请登录控制台查看本人有权访问的通知。"
	case "service":
		subject, body = "Matrestra 服务告警", "服务告警状态发生变化。请登录控制台查看本人有权访问的服务。"
	case "mount":
		subject, body = "Matrestra 挂载容量提醒", "挂载容量告警状态发生变化。请登录控制台查看有权访问的服务器和告警记录。"
	case "workflow":
		subject, body = "Matrestra 执行链提醒", "订阅的执行链有新的自动运行结果。请登录控制台查看有权访问的执行记录。"
	}
	// A TLS submission server need not offer 8BITMIME. Keep the entire
	// message ASCII even when the notification contains Chinese text.
	var data bytes.Buffer
	fmt.Fprintf(&data, "From: %s\r\nTo: %s\r\nDate: %s\r\nMessage-ID: <%s@matrestra.local>\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n",
		v.From, m.To, time.Now().UTC().Format(time.RFC1123Z), m.ID, mime.QEncoding.Encode("utf-8", subject))
	writer := quotedprintable.NewWriter(&data)
	_, _ = writer.Write([]byte(body + "\r\n"))
	_ = writer.Close()
	return data.Bytes()
}

func classify(err error, submitted bool) string {
	var reply *textproto.Error
	if errors.As(err, &reply) {
		if reply.Code >= 500 && reply.Code < 600 {
			return Rejected
		}
		if reply.Code >= 400 && reply.Code < 500 {
			return Retry
		}
	}
	if submitted {
		return Unknown
	}
	return Retry
}

func (s SMTP) Send(ctx context.Context, v api.SMTP, secret []byte, m Message) string {
	if !Valid(v) || !Address(m.To) || len(secret) == 0 || bytes.IndexByte(secret, 0) >= 0 {
		return Rejected
	}
	if !deliveryID.MatchString(m.ID) {
		return Rejected
	}
	switch m.Kind {
	case "verify":
		if !verificationCode.MatchString(m.Code) {
			return Rejected
		}
	case "service", "device", "test":
	default:
		return Rejected
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	dial := s.dial
	if dial == nil {
		dial = egress.Dialer{}.DialContext
	}
	conn, err := dial(ctx, "tcp", net.JoinHostPort(v.Host, strconv.Itoa(v.Port)))
	if err != nil {
		if errors.Is(err, egress.ErrDenied) {
			return Rejected
		}
		return Retry
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err = conn.SetDeadline(deadline); err != nil {
		return Retry
	}
	cfg := &tls.Config{ServerName: v.Host, MinVersion: tls.VersionTLS12, RootCAs: s.roots}
	wire := conn
	if v.Port == 465 {
		wire = tls.Client(conn, cfg)
	}
	client, err := smtp.NewClient(wire, v.Host)
	if err != nil {
		return classify(err, false)
	}
	defer client.Close()
	if err = client.Hello("matrestra.local"); err != nil {
		return classify(err, false)
	}
	if v.Port == 587 {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return Rejected
		}
		if err = client.StartTLS(cfg); err != nil {
			return Rejected
		}
	}
	if state, ok := client.TLSConnectionState(); !ok || len(state.VerifiedChains) == 0 {
		return Rejected
	}
	if err = client.Auth(smtp.PlainAuth("", v.Username, string(secret), v.Host)); err != nil {
		return classify(err, false)
	}
	if err = client.Mail(v.From); err != nil {
		return classify(err, false)
	}
	if err = client.Rcpt(m.To); err != nil {
		return classify(err, false)
	}
	writer, err := client.Data()
	if err != nil {
		return classify(err, false)
	}
	data := content(v, m)
	defer clear(data)
	if _, err = writer.Write(data); err != nil {
		return classify(err, false)
	}
	// After the terminating dot is sent, a disconnect is ambiguous. Never
	// retry it automatically, even if the client later fails to QUIT.
	if err = writer.Close(); err != nil {
		return classify(err, true)
	}
	return Accepted
}
