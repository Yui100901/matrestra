package protection

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"regexp"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"golang.org/x/crypto/ssh"
)

//go:embed postgres.py
var script string

// Never interpolate database settings, paths or passwords into an SSH command.
var command = "python3 -I -c '" + strings.ReplaceAll(strings.ReplaceAll(script, "\r\n", "\n"), "'", "'\\''") + "'"

type Archive struct {
	SourceHost  string
	StorageHost string
	System      string
	Size        int64
	Digest      string
}

type request struct {
	Action    string `json:"action"`
	Host      string `json:"host"`
	ID        string `json:"id"`
	Database  string `json:"database"`
	Port      int    `json:"port"`
	User      string `json:"user"`
	Length    int    `json:"length"`
	Directory string `json:"directory"`
	Digest    string `json:"digest"`
	Size      int64  `json:"size"`
	System    string `json:"system"`
	Original  string `json:"original"`
	Schema    string `json:"schema"`
	Table     string `json:"table"`
	Rows      bool   `json:"rows"`
}

type reply struct {
	Host   string
	System string
	Size   int64
	Digest string
}

type failure string

func (f failure) Error() string { return string(f) }
func Reason(err error) string {
	var code failure
	if errors.As(err, &code) {
		return string(code)
	}
	return "connection"
}

const (
	identity failure = "isolation"
	invalid  failure = "integrity"
	protocol failure = "operation"
)

var (
	machineID = regexp.MustCompile(`^[a-f0-9]{64}$`)
	clusterID = regexp.MustCompile(`^[0-9]{1,20}$`)
)

type Peer struct {
	run func(io.Reader, io.Writer) error
}

func SSH(c *ssh.Client) Peer {
	return Peer{run: func(in io.Reader, out io.Writer) error {
		session, err := c.NewSession()
		if err != nil {
			return err
		}
		defer session.Close()
		session.Stdin = in
		session.Stdout = out
		session.Stderr = io.Discard
		if err = session.Run(command); err != nil {
			var status *ssh.ExitError
			if errors.As(err, &status) {
				switch status.ExitStatus() {
				case 31:
					return identity
				case 32:
					return failure("directory")
				case 33:
					return invalid
				case 34:
					return protocol
				case 35:
					return failure("version")
				case 36:
					return failure("check")
				case 37:
					return failure("cleanup")
				}
			}
			return failure("remote")
		}
		return nil
	}}
}

type boundedReply struct{ raw bytes.Buffer }

func (r *boundedReply) Write(p []byte) (int, error) {
	if r.raw.Len()+len(p) > 2048 {
		return 0, protocol
	}
	return r.raw.Write(p)
}

func (p Peer) send(q request, secret []byte, src io.Reader, dst io.Writer) (reply, error) {
	var v reply
	q.Length = len(secret)
	raw, err := json.Marshal(q)
	if err != nil {
		return v, err
	}
	if src == nil {
		src = bytes.NewReader(nil)
	}
	in := io.MultiReader(bytes.NewReader(append(raw, '\n')), bytes.NewReader(secret), src)
	if dst != nil {
		return v, p.run(in, dst)
	}
	out := &boundedReply{}
	if err := p.run(in, out); err != nil {
		return v, err
	}
	if json.Unmarshal(out.raw.Bytes(), &v) != nil {
		return reply{}, protocol
	}
	return v, nil
}

func (p Peer) host() (string, error) {
	r, err := p.send(request{Action: "identity"}, nil, nil, nil)
	if err != nil {
		return "", err
	}
	if !machineID.MatchString(r.Host) {
		return "", identity
	}
	return r.Host, nil
}

type frames struct {
	dst  io.Writer
	sha  hash.Hash
	size int64
}

func (f *frames) Write(p []byte) (int, error) {
	done := 0
	for len(p) > 0 {
		n := min(65536, len(p))
		var size [4]byte
		binary.BigEndian.PutUint32(size[:], uint32(n))
		if _, err := f.dst.Write(size[:]); err != nil {
			return done, err
		}
		if _, err := f.dst.Write(p[:n]); err != nil {
			return done, err
		}
		f.sha.Write(p[:n])
		f.size += int64(n)
		done += n
		p = p[n:]
	}
	return done, nil
}

// The zero-length frame and digest authorize publication or restore. If the
// source process fails, exits early or loses its grant the sink gets only EOF.
func stream(read func(io.Writer) error, write func(io.Reader) (reply, error), guard func() error, want Archive) (reply, error) {
	r, w := io.Pipe()
	packets := &frames{w, sha256.New(), 0}
	result := make(chan error, 1)
	go func() {
		err := read(packets)
		digest := packets.sha.Sum(nil)
		if err == nil && (packets.size == 0 || want.Digest != "" && (hex.EncodeToString(digest) != want.Digest || packets.size != want.Size)) {
			err = invalid
		}
		if err == nil {
			err = guard()
		}
		if err == nil {
			_, err = w.Write(append(make([]byte, 4), digest...))
		}
		_ = w.CloseWithError(err)
		result <- err
	}()
	v, err := write(r)
	_ = r.Close()
	sourceErr := <-result
	if sourceErr != nil && !errors.Is(sourceErr, io.ErrClosedPipe) {
		return reply{}, sourceErr
	}
	if err != nil {
		return reply{}, err
	}
	if sourceErr != nil || v.Size != packets.size || v.Digest != hex.EncodeToString(packets.sha.Sum(nil)) {
		return reply{}, invalid
	}
	return v, nil
}

type Transfer struct {
	Source, Storage, Verify    Peer
	Config                     api.ProtectionConfig
	SourceSecret, VerifySecret []byte
	CopyID, JobID              string
	Archive                    Archive
	Guard                      func() error
}

func (t Transfer) Run(kind string) (Archive, error) {
	a := t.Archive
	storage, err := t.Storage.host()
	if err != nil {
		return a, err
	}
	if kind != "backup" && storage != a.StorageHost {
		return a, identity
	}
	store := request{Directory: t.Config.Directory, Host: storage, ID: t.CopyID, Digest: a.Digest, Size: a.Size}
	if kind == "cleanup" {
		store.Action = "remove"
		if err = t.Guard(); err != nil {
			return a, err
		}
		r, err := t.Storage.send(store, nil, nil, nil)
		if err == nil && (r.Digest != a.Digest || r.Size != a.Size) {
			err = invalid
		}
		return a, err
	}
	source, err := t.Source.host()
	if err != nil {
		return a, err
	}
	if source == storage || source == a.StorageHost {
		return a, identity
	}
	db := t.Config.Source
	inspect := request{Action: "inspect", Host: source, ID: t.JobID, Port: db.Port, Database: db.Database, User: db.User}
	system, err := t.Source.send(inspect, t.SourceSecret, nil, nil)
	if err != nil {
		return a, err
	}
	if !clusterID.MatchString(system.System) {
		return a, identity
	}
	if kind == "backup" {
		inspect.System = system.System
		inspect.Action = "dump"
		store.Action = "save"
		result, err := stream(func(dst io.Writer) error {
			_, err := t.Source.send(inspect, t.SourceSecret, nil, dst)
			return err
		}, func(src io.Reader) (reply, error) { return t.Storage.send(store, nil, src, nil) }, t.Guard, Archive{})
		if err != nil {
			return Archive{}, err
		}
		return Archive{source, storage, system.System, result.Size, result.Digest}, nil
	}
	if kind != "verify" || t.Config.Verify == nil {
		return a, protocol
	}
	verify, err := t.Verify.host()
	if err != nil {
		return a, err
	}
	if verify == storage || verify == source || verify == a.SourceHost {
		return a, identity
	}
	db = *t.Config.Verify
	target := request{Action: "verify", Host: verify, ID: t.JobID, Port: db.Port, Database: db.Database, User: db.User,
		Size: a.Size, Digest: a.Digest, System: system.System, Original: a.System, Schema: t.Config.CheckSchema, Table: t.Config.CheckTable, Rows: t.Config.RequireRows}
	store.Action = "load"
	_, err = stream(func(dst io.Writer) error {
		_, err := t.Storage.send(store, nil, nil, dst)
		return err
	}, func(src io.Reader) (reply, error) { return t.Verify.send(target, t.VerifySecret, src, nil) }, t.Guard, a)
	return a, err
}
