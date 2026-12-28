package gitstore

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"golang.org/x/crypto/ssh"
)

var (
	ErrSSHIdentity = errors.New("git ssh identity changed")
	ErrSSHAuth     = errors.New("git ssh authentication failed")
	sshLogin       = regexp.MustCompile("^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$")
	sshLabel       = regexp.MustCompile("^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$")
	sshPart        = regexp.MustCompile("^[a-zA-Z0-9_.][a-zA-Z0-9_+.-]{0,254}$")
)

type SSHTransport struct {
	Installed []netip.Prefix
	Observe   func(context.Context, string, SSHPolicy) (SSHIdentity, error)
	Connect   func(context.Context, SSHAddress, SSHIdentity, SSHPolicy, []byte, func(*ssh.Client) error) error
}

type SSHIdentity struct {
	Algorithm, Fingerprint, Address string
}

type SSHPolicy struct {
	Revision int64
	Networks string
}

type SSHAddress struct {
	Address, User, Path, Repository string
}

// ParseSSH admits a Git clone address, never a shell fragment. ssh:// uses
// absolute paths, while the common user@host:group/repo.git is relative.
func ParseSSH(raw string) (SSHAddress, error) {
	var out SSHAddress
	if len(raw) > 2048 || strings.ContainsAny(raw, "?#%\\ \t\r\n") {
		return out, ErrSource
	}
	var host, port, repo string
	if strings.HasPrefix(raw, "ssh://") {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "ssh" || u.Opaque != "" || u.RawPath != "" || strings.HasSuffix(u.Host, ":") {
			return out, ErrSource
		}
		host, port = u.Hostname(), u.Port()
		out.User = "git"
		if u.User != nil {
			if _, password := u.User.Password(); password {
				return out, ErrSource
			}
			out.User = u.User.Username()
		}
		out.Path = u.Path
		repo = strings.TrimPrefix(out.Path, "/")
	} else {
		user, addr, ok := strings.Cut(raw, "@")
		if !ok {
			return out, ErrSource
		}
		out.User = user
		host, repo, ok = strings.Cut(addr, ":")
		if !ok {
			return out, ErrSource
		}
		out.Path = repo
	}
	if !sshLogin.MatchString(out.User) || strings.EqualFold(out.User, "root") || strings.EqualFold(out.User, "administrator") || len(host) > 253 {
		return out, ErrSource
	}
	if _, err := netip.ParseAddr(host); err != nil {
		for _, label := range strings.Split(host, ".") {
			if !sshLabel.MatchString(label) {
				return out, ErrSource
			}
		}
	}
	if port == "" {
		port = "22"
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 || strconv.FormatUint(n, 10) != port {
		return out, ErrSource
	}
	out.Address = net.JoinHostPort(host, port)
	repo = strings.TrimSuffix(repo, ".git")
	parts := strings.Split(repo, "/")
	if len(parts) < 2 || !domain.Relative(repo) {
		return out, ErrSource
	}
	for _, part := range parts {
		if !sshPart.MatchString(part) {
			return out, ErrSource
		}
	}
	out.Repository = strings.Join(parts[len(parts)-2:], "/")
	return out, nil
}
