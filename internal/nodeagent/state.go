// Package nodeagent runs the explicitly installed server client. It uses only
// the public device protocol and SDK, independently of the host's modules.
package nodeagent

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/Yui100901/matrestra/sdk/terminal"
	"github.com/gofrs/flock"
)

var (
	errState   = errors.New("状态缺失、损坏或权限不安全，请停止并核对原目录，禁止自动更换密钥")
	errConfig  = errors.New("请检查设备 HTTPS 源及受信任的 CA 文件")
	errBusy    = errors.New("状态目录已锁定，请核对运行中的实例")
	errUnknown = errors.New("登记结果不明，请核对服务端接入记录，勿重试旧码")
)

const stateName = "identity.json"

type state struct {
	Format     int
	Origin, CA string
	Key        ed25519.PrivateKey
	Identity   terminal.Identity
	Phase      string
	TypeID     string `json:",omitempty"`
}

// A checksum detects accidental corruption of the configuration as well as
// the key. The OS access boundary, not this checksum, protects the file.
type snapshot struct {
	State    state
	Checksum [32]byte
}

func private(path string, dir bool) bool {
	fi, err := os.Lstat(path)
	return err == nil && (dir && fi.IsDir() || !dir && fi.Mode().IsRegular()) && protected(path, fi)
}

func lock(dir string, init bool) (func(), error) {
	if dir == "" {
		return nil, errState
	}
	if init {
		if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, errState
		}
	}
	if !private(dir, true) {
		return nil, errState
	}
	lockPath := filepath.Join(dir, "node.lock")
	if _, err := os.Lstat(lockPath); !errors.Is(err, os.ErrNotExist) && !private(lockPath, false) {
		return nil, errState
	}
	l := flock.New(lockPath, flock.SetPermissions(0600))
	ok, err := l.TryLock()
	if err != nil || !ok {
		return nil, errBusy
	}
	return func() { _ = l.Close() }, nil
}

func (s state) encode() []byte {
	b, _ := json.Marshal(s)
	defer clear(b)
	data, _ := json.Marshal(snapshot{s, sha256.Sum256(b)})
	return data
}

func (s state) save(dir string) error {
	data := s.encode()
	defer clear(data)
	return writePrivate(dir, stateName, data)
}

func writePrivate(dir, name string, data []byte) error {
	f, err := os.CreateTemp(dir, ".identity-*")
	if err != nil {
		return errState
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err != nil || e != nil || os.Rename(f.Name(), filepath.Join(dir, name)) != nil {
		return errState
	}
	if runtime.GOOS != "windows" {
		d, err := os.Open(dir)
		if err != nil {
			return errState
		}
		defer d.Close()
		if d.Sync() != nil {
			return errState
		}
	}
	return nil
}

func readFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errState
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errState
	}
	return b, nil
}

func load(dir string) (state, error) {
	path := filepath.Join(dir, stateName)
	if !private(path, false) {
		return state{}, errState
	}
	data, err := readFile(path, 16384)
	if err != nil {
		return state{}, errState
	}
	defer clear(data)
	var v snapshot
	if json.Unmarshal(data, &v) != nil {
		return state{}, errState
	}
	s := v.State
	canonical := s.encode()
	defer clear(canonical)
	if !bytes.Equal(data, canonical) || s.Format != 1 || len(s.Key) != ed25519.PrivateKeySize ||
		!bytes.Equal(s.Key, ed25519.NewKeyFromSeed(s.Key.Seed())) {
		return state{}, errState
	}
	switch s.Phase {
	case "new", "uncertain":
		if s.Identity != (terminal.Identity{}) {
			return state{}, errState
		}
	case "active", "pending":
		if s.Identity.ID == "" || s.Identity.Capability < 1 || s.Identity.KeyVersion < 1 {
			return state{}, errState
		}
	default:
		return state{}, errState
	}
	return s, nil
}

func (s state) transport() (terminal.Transport, error) {
	var roots *x509.CertPool
	if s.CA != "" {
		pem, err := readFile(s.CA, 1<<20)
		roots = x509.NewCertPool()
		if err != nil || !roots.AppendCertsFromPEM(pem) {
			return nil, errConfig
		}
	}
	send, err := terminal.NewHTTPS(s.Origin, roots)
	if err != nil {
		return nil, errConfig
	}
	return send, nil
}

func initialize(dir, origin, ca string) (state, error) {
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 || files[0].Name() != "node.lock" {
		return state{}, errors.New("初始化需要空的专用目录，已有身份请用 public 查看公钥")
	}
	s := state{Format: 1, Origin: origin, Phase: "new"}
	if ca != "" {
		var err error
		if s.CA, err = filepath.Abs(ca); err != nil {
			return state{}, errConfig
		}
	}
	if _, err := s.transport(); err != nil {
		return state{}, err
	}
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		return state{}, errState
	}
	s.Key = key
	if len(s.encode()) > 16384 || s.save(dir) != nil {
		return state{}, errState
	}
	return s, nil
}

func (s state) public(out io.Writer) {
	key := s.Key.Public().(ed25519.PublicKey)
	sum := sha256.Sum256(key)
	fmt.Fprintf(out, "公钥 %s\nSHA256 %x\n核对前缀 %x\n", base64.RawURLEncoding.EncodeToString(key), sum, sum[:8])
}
