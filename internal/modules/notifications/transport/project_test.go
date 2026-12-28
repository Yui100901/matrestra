package transport

import (
	"bytes"
	"io"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestProjectMessageIsGeneric(t *testing.T) {
	raw := content(api.SMTP{From: "service@example.test"}, Message{Kind: "project", To: "user@example.test", ID: "mail-id", Code: "sensitive-data"})
	v, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(v.Body))
	if err != nil || !strings.Contains(string(body), "项目自动任务结果") || strings.Contains(string(body), "sensitive-data") {
		t.Fatal("unexpected message", err)
	}
}
