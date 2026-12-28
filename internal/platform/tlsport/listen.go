// Package tlsport binds a dedicated TLS listener for device transports.
package tlsport

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/config"
)

var errTLS = errors.New("invalid or unreadable device TLS certificate or private key")

func readPEM(path string, private bool) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errTLS
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 ||
		private && runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return nil, errTLS
	}
	data, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if err != nil || len(data) > 1<<20 {
		clear(data)
		return nil, errTLS
	}
	return data, nil
}

func resolve(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", errTLS
	}
	return filepath.EvalSymlinks(path)
}

// Secret loads a protected regular file outside data and console assets.
func Secret(c config.Config, file string) ([]byte, error) {
	path, err := resolve(file)
	if err != nil {
		return nil, errTLS
	}
	for _, dir := range []string{c.Data, c.WebDir} {
		if dir == "" {
			continue
		}
		real, err := resolve(dir)
		if err != nil {
			return nil, errTLS
		}
		rel, err := filepath.Rel(real, path)
		if err == nil && filepath.IsLocal(rel) {
			return nil, errTLS
		}
	}
	return readPEM(path, true)
}

func Certificate(c config.Config) (*tls.Certificate, error) {
	key, err := Secret(c, c.DeviceKey)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	cert, err := readPEM(c.DeviceCert, false)
	if err != nil {
		return nil, err
	}
	defer clear(cert)
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil || pair.Leaf == nil {
		return nil, errTLS
	}
	now := time.Now()
	if now.Before(pair.Leaf.NotBefore) || !now.Before(pair.Leaf.NotAfter) {
		return nil, errTLS
	}
	return &pair, nil
}

func Listen(c config.Config) (net.Listener, error) {
	pair, err := Certificate(c)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", c.DeviceListen)
	if err != nil {
		return nil, errors.New("device TLS listener unavailable")
	}
	return tls.NewListener(ln, &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{*pair}}), nil
}
