package protection

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
)

func TestProtectionSchedule(t *testing.T) {
	m := api.ProjectUse{ProjectID: "p", Target: "src", Purpose: "AUTOMATE", Field: "summary"}
	v := api.ProtectionConfig{ProjectID: "p", Service: "db", RetentionDays: 7, Directory: "/srv/backup", TimeZone: "Asia/Shanghai", Cron: "0 2 * * *",
		Source: api.ProtectionDatabase{Machine: m, Database: "orders", Port: 5432, User: "readonly", CredentialID: "secret-ref", Version: 1}, Storage: m}
	v.Storage.Target = "backup"
	now := time.Date(2026, 5, 1, 17, 0, 0, 0, time.UTC)
	if at, ok := Next(v, now); !ok || at != now.Add(time.Hour).UnixMilli() {
		t.Fatal("wrong zone", at)
	}
	for _, change := range []func(*api.ProtectionConfig){
		func(c *api.ProtectionConfig) { c.Storage = c.Source.Machine },
		func(c *api.ProtectionConfig) { c.Storage.ProjectID = "other" },
		func(c *api.ProtectionConfig) { c.Source.Database = "dbname=orders host=db" },
		func(c *api.ProtectionConfig) { c.Directory = "/tmp/../db" },
		func(c *api.ProtectionConfig) { c.Directory = "/" },
		func(c *api.ProtectionConfig) { c.Cron = "0 0 30 2 *" },
		func(c *api.ProtectionConfig) { c.TimeZone = "Unknown" },
		func(c *api.ProtectionConfig) { c.Verify = &c.Source },
		func(c *api.ProtectionConfig) { c.RequireRows = true },
	} {
		copy := v
		change(&copy)
		if _, ok := Next(copy, now); ok {
			t.Fatal("accepted invalid protection config", copy)
		}
	}
}

type protocolPeer struct {
	host, secret string
	archive      []byte
	copies       int
}

func (p *protocolPeer) endpoint() Peer { return Peer{run: p.run} }
func (p *protocolPeer) run(src io.Reader, dst io.Writer) error {
	in := bufio.NewReader(src)
	line, err := in.ReadBytes('\n')
	if err != nil {
		return err
	}
	q := request{}
	if err = json.Unmarshal(line, &q); err != nil {
		return err
	}
	if q.Action == "identity" {
		return json.NewEncoder(dst).Encode(reply{Host: p.host})
	}
	if q.Host != p.host || q.Length != len(p.secret) {
		return identity
	}
	if p.secret != "" && (strings.Contains(command, p.secret) || bytes.Contains(line, []byte(p.secret))) {
		return failure("leak")
	}
	secret := make([]byte, q.Length)
	if _, err = io.ReadFull(in, secret); err != nil || string(secret) != p.secret {
		return failure("password")
	}
	switch q.Action {
	case "inspect":
		return json.NewEncoder(dst).Encode(reply{System: "567"})
	case "dump", "load":
		_, err = dst.Write(p.archive)
		return err
	case "save", "verify":
		var data bytes.Buffer
		for {
			var n uint32
			if err = binary.Read(in, binary.BigEndian, &n); err != nil {
				return err
			}
			if n == 0 {
				break
			}
			if n > 65536 {
				return protocol
			}
			if _, err = io.CopyN(&data, in, int64(n)); err != nil {
				return err
			}
		}
		digest := sha256.Sum256(data.Bytes())
		signature, err := io.ReadAll(in)
		if err != nil || !bytes.Equal(signature, digest[:]) {
			return invalid
		}
		value := hex.EncodeToString(digest[:])
		if q.Action == "verify" && (q.Digest != value || q.System != "567" || q.Original != "567") {
			return invalid
		}
		p.archive = data.Bytes()
		p.copies++
		return json.NewEncoder(dst).Encode(reply{Digest: value, Size: int64(data.Len())})
	case "remove":
		p.archive = nil
		return json.NewEncoder(dst).Encode(reply{Size: q.Size, Digest: q.Digest})
	}
	return protocol
}

func TestFramedProtection(t *testing.T) {
	source := protocolPeer{host: strings.Repeat("a", 64), secret: "test-source-password", archive: bytes.Repeat([]byte("PostgreSQL"), 1<<15)}
	storage := protocolPeer{host: strings.Repeat("b", 64)}
	test := protocolPeer{host: strings.Repeat("c", 64), secret: "test-recovery-password"}
	v := Transfer{Source: source.endpoint(), Storage: storage.endpoint(), Verify: test.endpoint(),
		SourceSecret: []byte(source.secret), VerifySecret: []byte(test.secret), Guard: func() error { return nil },
		Config: api.ProtectionConfig{Verify: &api.ProtectionDatabase{}}, JobID: rand.Text(), CopyID: rand.Text()}
	a, err := v.Run("backup")
	if err != nil || storage.copies != 1 || !bytes.Equal(storage.archive, source.archive) {
		t.Fatal("failed to transfer", err)
	}
	v.Archive = a
	if _, err = v.Run("verify"); err != nil || test.copies != 1 || !bytes.Equal(source.archive, test.archive) {
		t.Fatal("failed to verify", err)
	}
	storage.archive[0] ^= 1
	if _, err = v.Run("verify"); !errors.Is(err, invalid) || test.copies != 1 {
		t.Fatal("corrupted copy admitted", err)
	}
	storage.archive[0] ^= 1
	test.host = source.host
	if _, err = v.Run("verify"); !errors.Is(err, identity) || test.copies != 1 {
		t.Fatal("source alias", err)
	}
	if _, err = v.Run("cleanup"); err != nil || len(storage.archive) != 0 {
		t.Fatal("cleanup", err)
	}
	v.Archive = Archive{}
	v.Guard = func() error { return errors.New("revoked") }
	if _, err = v.Run("backup"); err == nil || storage.copies != 1 {
		t.Fatal("committed after revocation")
	}
	storage.host = source.host
	if _, err = v.Run("backup"); !errors.Is(err, identity) {
		t.Fatal("aliased storage")
	}
}

func TestProtectionInterruptedSource(t *testing.T) {
	tmp := errors.New("interrupted")
	var data []byte
	_, err := stream(func(dst io.Writer) error {
		_, _ = dst.Write([]byte("partial"))
		return tmp
	}, func(in io.Reader) (reply, error) { data, _ = io.ReadAll(in); return reply{}, nil }, func() error { return nil }, Archive{})
	if !errors.Is(err, tmp) || len(data) != 11 {
		t.Fatal("unexpected commit trailer", len(data), err)
	}
}
