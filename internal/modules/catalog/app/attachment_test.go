package app

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestAttachmentBoundaries(t *testing.T) {
	encode := base64.StdEncoding.EncodeToString
	for _, name := range []string{"../a.md", "..\\a.md", "a/b.txt", "D:a.md", "NUL.txt", "com1.txt", ".env", "a.txt.exe", "bad\u202etxt.md", "a.jpg", "b.png", "c.pdf", "a.zip", "a.svg"} {
		if _, _, err := attachment(name, encode([]byte("ordinary text"))); !errors.Is(err, access.ErrInvalid) {
			t.Errorf("accepted %q", name)
		}
	}
	for _, body := range []string{"", "\x00", "\xff", "passworD=avoid", "手册\r\n密钥=abc\n", strings.Repeat("a\n", attachmentLimit/2) + "b"} {
		if _, _, err := attachment("a.txt", encode([]byte(body))); !errors.Is(err, access.ErrInvalid) {
			t.Errorf("accepted invalid text of length %d", len(body))
		}
	}
	data := []byte(strings.Repeat("a\n", attachmentLimit/2))
	if media, got, err := attachment("a.txt", encode(data)); err != nil || media != "text/plain" || !bytes.Equal(data, got) {
		t.Fatal(media, len(got), err)
	}
	var p, j bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	if err := png.Encode(&p, img); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&j, img, nil); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"灯.PNG": p.Bytes(), "线路.jpg": j.Bytes(), "说明.md": []byte("# 备注\r\n普通资料"), "接线.pdf": []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\nstartxref\n33\n%%EOF\n")} {
		if _, got, err := attachment(name, encode(data)); err != nil || !bytes.Equal(data, got) {
			t.Fatal(name, err)
		}
	}
	if _, _, err := attachment("doc.pdf", encode([]byte("%PDF-1.7\n1 0 obj\n<</OpenAction>>\nendobj\nstartxref\n33\n%%EOF"))); err == nil {
		t.Fatal("active marker")
	}
	if dimensions(6000, 6000) || dimensions(1, 10000) {
		t.Fatal("unbounded image dimensions")
	}
}
