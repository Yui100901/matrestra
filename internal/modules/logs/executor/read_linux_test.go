package executor

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/logs/records"
	"golang.org/x/sys/unix"
)

func write(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func messages(b contract.Batch) []string {
	var got []string
	for _, e := range b.Lines {
		got = append(got, e.Text)
	}
	return got
}

func TestFileResumeFromExistingCheckpoint(t *testing.T) {
	f := filepath.Join(t.TempDir(), "app.log")
	prefix := strings.Repeat("x", 100) + "\n"
	write(t, f, prefix+"second\r\nlater")
	var st unix.Stat_t
	if err := unix.Stat(f, &st); err != nil {
		t.Fatal(err)
	}
	// Match the original Python stat identity and SHA-256 pread layout.
	cur := contract.Cursor{Epoch: fmt.Sprintf("%d:%d", st.Dev, st.Ino), Offset: int64(len(prefix)), Bookmark: fmt.Sprintf("%x", sha256.Sum256([]byte(prefix[len(prefix)-64:])))}
	read := func(notice string, want ...string) {
		t.Helper()
		b := contract.Batch{Next: cur}
		if err := fileBatch(f, &b); err != nil || b.Notice != notice || b.More || !reflect.DeepEqual(messages(b), want) {
			t.Fatalf("%v notice=%q, lines=%q more=%v", err, b.Notice, messages(b), b.More)
		}
		cur = b.Next
	}
	read("", "second")
	read("")
	if cur.Offset != int64(len(prefix)+8) {
		t.Fatal("advanced past incomplete record", cur.Offset)
	}
	write(t, f, prefix+"second\r\nlater!\n")
	read("", "later!")
	write(t, f, strings.Repeat("y", len(prefix)+14)+"\n")
	read("truncated", strings.Repeat("y", len(prefix)+14))
	write(t, f, "x\n")
	read("truncated", "x")
	if err := os.Rename(f, f+".old"); err != nil {
		t.Fatal(err)
	}
	write(t, f, "new\n")
	read("rotation", "new")
	read("")
}

func TestLongRecordsAndBoundedTail(t *testing.T) {
	f := filepath.Join(t.TempDir(), "app.log")
	large := strings.Repeat("s", maxLine+1)
	write(t, f, large)
	var b contract.Batch
	if err := fileBatch(f, &b); err != nil || !reflect.DeepEqual(messages(b), []string{masked}) || !strings.HasPrefix(b.Next.Bookmark, "skip:") {
		t.Fatal("missing discard bookmark", err)
	}
	write(t, f, large+"private suffix\nok\n\xff\n"+large+"\n")
	b = contract.Batch{Next: b.Next}
	if err := fileBatch(f, &b); err != nil || !reflect.DeepEqual(messages(b), []string{"ok", masked, masked}) || strings.HasPrefix(b.Next.Bookmark, "skip:") {
		t.Fatal("revealed tail", err)
	}
	write(t, f, strings.Repeat("x", maxChunk)+"\n"+strings.Repeat("ok\n", 129))
	b = contract.Batch{}
	if err := fileBatch(f, &b); err != nil || b.Notice != "gap" || !b.More || len(b.Lines) != 128 {
		t.Fatal("gap or pagination", err, b.Notice, len(b.Lines))
	}
	b = contract.Batch{Next: b.Next}
	if err := fileBatch(f, &b); err != nil || b.More || !reflect.DeepEqual(messages(b), []string{"ok"}) {
		t.Fatal("final page", err)
	}
}

func TestLogPathAndProtocol(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "app.log")
	write(t, f, "private\n")
	if err := os.Symlink(d, d+"/sub"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(f, d+"/link"); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(d+"/pipe", 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(f, d+"/other"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{d + "/sub/app.log", d + "/link", d + "/pipe", d + "/other", d} {
		var b contract.Batch
		if fileBatch(path, &b) == nil || len(b.Lines) != 0 {
			t.Fatal("accepted unsafe log")
		}
	}
	for _, request := range []string{
		`{"Kind":"file","Selector":"/etc/log"}`,
		`{"Kind":"file","Selector":"/var/log/a","Cursor":{"Offset":-1}}`,
		`{"Kind":"journal","Selector":"--help"}`,
		`{"Kind":"journal","Selector":"x.service","Cursor":{"Bookmark":"\u0000"}}`,
		`{"Kind":"journal","Selector":"x.service","Extra":true}`,
		`{"Kind":"journal","Selector":"x.service"}{}`,
	} {
		var out bytes.Buffer
		if Read(strings.NewReader(request), &out) == nil || out.Len() != 0 {
			t.Fatal("unexpected read")
		}
	}
}

func journalLine(id int, boot, msg string) string {
	return fmt.Sprintf(`{"__CURSOR":"s=%d","_BOOT_ID":"%s","__REALTIME_TIMESTAMP":"1740000000123456","MESSAGE":%s}`+"\n", id, boot, msg)
}

func TestJournalResumeAndRotation(t *testing.T) {
	first := journalLine(1, "boot1", `"already sent"`)
	second := journalLine(2, "boot1", `"new"`)
	last := journalLine(3, "boot2", `[1,2]`)
	for _, tc := range []struct {
		raw, notice, cursor string
		want                []string
	}{
		{first, "", "s=1", nil},
		{first + second, "", "s=2", []string{"new"}},
		{second, "gap", "s=2", []string{"new"}},
		{first + second + last, "rotation", "s=3", []string{"new", masked}},
		{"", "gap", "", nil},
		{first + journalLine(2, "boot1", `"`+strings.Repeat("中", 2049)+`"`), "", "s=2", []string{masked}},
	} {
		b := contract.Batch{Next: contract.Cursor{Epoch: "boot1", Bookmark: "s=1"}}
		err := records.Journal(strings.NewReader(tc.raw), &b)
		if err != nil || b.Notice != tc.notice || b.Next.Bookmark != tc.cursor || !reflect.DeepEqual(messages(b), tc.want) || b.More {
			t.Fatal("cursor", err, b.Notice, b.Next)
		}
		for _, line := range b.Lines {
			if line.At != 1740000000123 {
				t.Fatal("timestamp")
			}
		}
	}
	if !reflect.DeepEqual(journalArgs("app.service", "s=1"), []string{"--no-pager", "--quiet", "--output=json", "--unit", "app.service", "--cursor", "s=1"}) || !strings.HasSuffix(strings.Join(journalArgs("app.service", ""), " "), "--lines 64") {
		t.Fatal("unbounded or incorrect selector")
	}
}

func TestJournalLookahead(t *testing.T) {
	var raw strings.Builder
	for i := 0; i < 130; i++ {
		raw.WriteString(journalLine(i, "boot", `"record"`))
	}
	b := contract.Batch{Next: contract.Cursor{Bookmark: "s=0"}}
	if err := records.Journal(strings.NewReader(raw.String()), &b); err != nil || !b.More || len(b.Lines) != 128 || b.Next.Bookmark != "s=128" {
		t.Fatal(err, b.Next, len(b.Lines))
	}
	for _, raw := range []string{`{"MESSAGE":"oops"}`, strings.Repeat("x", maxChunk+1), `{"__CURSOR":"a","__REALTIME_TIMESTAMP":"bad"}`} {
		if records.Journal(strings.NewReader(raw), &contract.Batch{}) == nil {
			t.Fatal("bad record accepted")
		}
	}
}
