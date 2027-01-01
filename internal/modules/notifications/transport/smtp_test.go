package transport

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"mime/quotedprintable"
	"net"
	"net/http/httptest"
	"net/mail"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
)

func TestSecureSubmission(t *testing.T) {
	cert := httptest.NewTLSServer(nil)
	defer cert.Close()
	roots := x509.NewCertPool()
	roots.AddCert(cert.Certificate())
	for _, tc := range []struct {
		mode           string
		port           int
		response, want string
	}{
		{"tls", 465, "250 queued", Accepted},
		{"starttls", 587, "250 queued", Accepted},
		{"defer", 465, "451 temporarily busy", Retry},
		{"reject", 465, "550 refused", Rejected},
		{"disconnect", 465, "", Unknown},
		{"no_tls", 587, "", Rejected},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			client := SMTP{roots: roots, dial: func(ctx context.Context, network, address string) (net.Conn, error) {
				if address != fmt.Sprintf("example.com:%d", tc.port) {
					return nil, fmt.Errorf("unexpected destination")
				}
				return (&net.Dialer{}).DialContext(ctx, network, ln.Addr().String())
			}}
			done := make(chan error, 1)
			go func() {
				c, err := ln.Accept()
				if err != nil {
					done <- err
					return
				}
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(5 * time.Second))
				secure := func() {
					c = tls.Server(c, &tls.Config{Certificates: cert.TLS.Certificates, MinVersion: tls.VersionTLS12})
				}
				if tc.port == 465 {
					secure()
				}
				send := func(v string) { _, _ = io.WriteString(c, v+"\r\n") }
				reader := textproto.NewReader(bufio.NewReader(c))
				expect := func(verb string) bool {
					line, err := reader.ReadLine()
					return err == nil && strings.HasPrefix(line, verb)
				}
				send("220 SMTP test")
				if !expect("EHLO ") {
					done <- fmt.Errorf("missing EHLO")
					return
				}
				if tc.port == 587 {
					if tc.mode == "no_tls" {
						send("250 AUTH PLAIN")
						if expect("AUTH") {
							done <- fmt.Errorf("credentials before TLS")
							return
						}
						done <- nil
						return
					}
					send("250-mail\r\n250 STARTTLS")
					if !expect("STARTTLS") {
						done <- fmt.Errorf("expected STARTTLS")
						return
					}
					send("220 Ready")
					secure()
					reader = textproto.NewReader(bufio.NewReader(c))
					if !expect("EHLO ") {
						done <- fmt.Errorf("missing refreshed EHLO")
						return
					}
				}
				send("250-mail\r\n250 AUTH PLAIN")
				if !expect("AUTH PLAIN ") {
					done <- fmt.Errorf("missing AUTH")
					return
				}
				send("235 ok")
				for _, cmd := range []string{"MAIL FROM:<sender@example.com>", "RCPT TO:<user@example.com>", "DATA"} {
					if !expect(cmd) {
						done <- fmt.Errorf("unexpected submission sequence")
						return
					}
					if cmd != "DATA" {
						send("250 ok")
					}
				}
				send("354 continue")
				body, err := reader.ReadDotBytes()
				if err != nil || !strings.Contains(string(body), "Message-ID: <delivery@matrestra.local>") || strings.Contains(string(body), "private-password") ||
					!strings.Contains(string(body), "12345678") {
					done <- fmt.Errorf("unexpected message content")
					return
				}
				msg, err := mail.ReadMessage(bytes.NewReader(body))
				if err != nil || msg.Header.Get("Content-Transfer-Encoding") != "quoted-printable" ||
					bytes.IndexFunc(body, func(r rune) bool { return r > 127 }) >= 0 {
					done <- fmt.Errorf("message requires unadvertised 8BITMIME")
					return
				}
				decoded, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
				if err != nil || !strings.Contains(string(decoded), "邮箱验证码为 12345678，10 分钟内有效") {
					done <- fmt.Errorf("verification text did not round-trip")
					return
				}
				if tc.response != "" {
					send(tc.response)
				}
				done <- nil
			}()
			cfg := api.SMTP{Host: "example.com", Port: tc.port, From: "sender@example.com", Username: "sender"}
			status := client.Send(t.Context(), cfg, []byte("private-password"), Message{ID: "delivery", To: "user@example.com", Kind: "verify", Code: "12345678"})
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if status != tc.want {
				t.Fatalf("got %s, want %s", status, tc.want)
			}
		})
	}
}

func TestSMTPRejectsUnsafeTargets(t *testing.T) {
	for _, s := range []string{"bad\r\nBcc: hidden@other.example", "one@example.com,two@example.com", "x@localhost", "x@192.168.0.2", "a@-invalid.example", "Display <x@example.com>"} {
		if Address(s) {
			t.Fatal("unsafe mailbox accepted")
		}
	}
	for _, host := range []string{"127.0.0.1", "::1", "smtp.example.org/path", "smtp.example.org:587", "localhost", "mail.\r\nhost"} {
		if Valid(api.SMTP{Host: host, Port: 465, From: "x@test.example", Username: "a"}) {
			t.Fatal("unsafe host accepted")
		}
	}
}

func TestMountMailOnlyCarriesStatus(t *testing.T) {
	raw := content(api.SMTP{From: "sender@example.org"}, Message{
		ID: "notice", To: "reader@example.org", Kind: "mount", Code: "must-not-be-delivered",
	})
	message, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(message.Body))
	if err != nil || strings.TrimSpace(string(body)) != "挂载容量告警状态发生变化。请登录控制台查看有权访问的服务器和告警记录。" {
		t.Fatal("unexpected mount notice content", err)
	}
}

func TestWorkflowMailOnlyCarriesStatus(t *testing.T) {
	raw := content(api.SMTP{From: "sender@example.org"}, Message{
		ID: "notice", To: "reader@example.org", Kind: "workflow", Code: "must-not-be-delivered",
	})
	message, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(message.Body))
	if err != nil || strings.TrimSpace(string(body)) != "订阅的执行链有新的自动运行结果。请登录控制台查看有权访问的执行记录。" {
		t.Fatal("unexpected workflow notice content", err)
	}
}
