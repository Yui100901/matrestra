package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"path"
	"regexp"
	"strings"
)

var (
	ErrPackage  = errors.New("invalid application package")
	ContainerID = regexp.MustCompile("^[a-f0-9]{64}$")
	Name        = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]{1,119}$")
)

const MaxPackage = 144 << 20

type Healthcheck struct {
	Test                                          []string
	Interval, Timeout, StartPeriod, StartInterval int64
	Retries                                       int
}

// Runtime contains private configuration. Only a digest and a restricted
// projection may be returned to the console. Never log a Runtime or Bundle.
type Runtime struct {
	User, WorkingDir     string
	Entrypoint, Cmd, Env []string
	Healthcheck          *Healthcheck
	StopSignal           string
	StopTimeout          *int
	Labels               map[string]string
}

func (r Runtime) Valid() bool {
	b, err := json.Marshal(r)
	h := r.Healthcheck
	if err != nil || len(b) > 128<<10 || h == nil || len(h.Test) < 2 || (h.Test[0] != "CMD" && h.Test[0] != "CMD-SHELL") ||
		len(r.Entrypoint)+len(r.Cmd) == 0 || len(r.Env) > 512 || len(r.Labels) > 128 ||
		h.Interval < 0 || h.Timeout < 0 || h.Retries < 0 || h.StartPeriod < 0 || h.StartInterval < 0 ||
		r.WorkingDir != "" && !path.IsAbs(r.WorkingDir) {
		return false
	}
	for key := range r.Labels {
		if strings.HasPrefix(key, "io.matrestra.") {
			return false
		}
	}
	seen := map[string]bool{}
	for _, v := range r.Env {
		k, _, ok := strings.Cut(v, "=")
		if !ok || k == "" || seen[k] {
			return false
		}
		seen[k] = true
	}
	return true
}

type Mount struct {
	Name, Destination string
	Writable          bool
}

func (m Mount) Valid() bool {
	p := m.Destination
	if !Name.MatchString(m.Name) || len(p) > 240 || p == "/" || !path.IsAbs(p) || !validPath(p[1:]) {
		return false
	}
	for _, v := range []string{"/proc", "/sys", "/dev", "/etc/hosts", "/etc/hostname", "/etc/resolv.conf"} {
		if pathOverlap(p, v) {
			return false
		}
	}
	return true
}
func pathOverlap(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

func ValidMounts(all []Mount) bool {
	if len(all) > 8 {
		return false
	}
	for i, m := range all {
		if !m.Valid() {
			return false
		}
		for _, other := range all[:i] {
			if m.Name == other.Name || pathOverlap(m.Destination, other.Destination) {
				return false
			}
		}
	}
	return true
}

type Volume struct {
	Mount  Mount
	Tree   Tree
	Digest string
}

type Bundle struct {
	Version           int
	Source, Container string
	Runtime           Runtime
	Pin               Pin
	Image             Image
	Volumes           []Volume
}

func (v Bundle) Validate() error {
	if v.Version != 1 || v.Source == "" || len(v.Source) > 128 || !ContainerID.MatchString(v.Container) || !v.Runtime.Valid() ||
		len(v.Volumes) > 8 || v.Image.Verify(v.Pin) != nil {
		return ErrPackage
	}
	var config struct {
		Config struct{ Volumes map[string]any }
	}
	if json.Unmarshal(v.Image.Config, &config) != nil || len(config.Config.Volumes) != 0 {
		return ErrPackage
	}
	var mounts []Mount
	var total, count int
	for _, vol := range v.Volumes {
		n, err := vol.Tree.Check()
		total += n
		count += len(vol.Tree)
		if err != nil || total > MaxVolume || count > MaxEntries || !Digest(vol.Digest) || vol.Tree.Digest() != vol.Digest {
			return ErrPackage
		}
		mounts = append(mounts, vol.Mount)
	}
	if !ValidMounts(mounts) {
		return ErrPackage
	}
	return nil
}

func (v Bundle) Encode() ([]byte, error) {
	if v.Validate() != nil {
		return nil, ErrPackage
	}
	data, err := json.Marshal(v)
	if err != nil || len(data) > MaxPackage {
		return nil, ErrPackage
	}
	return data, nil
}

// The expected digest is read from the authorized operation, never taken
// from the package itself. Reject ambiguous and non-canonical encodings.
func Decode(data []byte, expected string) (Bundle, error) {
	var v Bundle
	if len(data) > MaxPackage || !Digest(expected) || Sum(data) != expected || json.Unmarshal(data, &v) != nil {
		return Bundle{}, ErrPackage
	}
	canonical, err := v.Encode()
	if err != nil || !bytes.Equal(data, canonical) {
		return Bundle{}, ErrPackage
	}
	return v, nil
}
