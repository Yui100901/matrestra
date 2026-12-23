package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var ErrKeyFile = errors.New("need a private, valid key file outside the data directory")

// Keygen only creates new files and never returns key material to the CLI.
func Keygen(name string) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("cannot create key file (path must be new)")
	}
	b := make([]byte, 32)
	rand.Read(b)
	_, writeErr := f.WriteString(hex.EncodeToString(b) + "\n")
	if errors.Join(writeErr, f.Sync(), f.Close()) != nil {
		return errors.New("incomplete key file")
	}
	return nil
}

func (c Config) Key() ([]byte, error) {
	path, err := filepath.Abs(c.KeyFile)
	if err != nil {
		return nil, ErrKeyFile
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return nil, ErrKeyFile
	}
	dir, err := filepath.Abs(c.Data)
	if err != nil {
		return nil, ErrKeyFile
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	rel, err := filepath.Rel(dir, path)
	if err == nil && filepath.IsLocal(rel) {
		return nil, ErrKeyFile
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 66 || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		return nil, ErrKeyFile
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		return nil, ErrKeyFile
	}
	b, err := hex.DecodeString(strings.TrimSpace(string(contents)))
	if err != nil || len(b) != 32 {
		return nil, ErrKeyFile
	}
	return b, nil
}
