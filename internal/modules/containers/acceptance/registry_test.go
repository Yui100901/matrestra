package acceptance

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/registry"
	"golang.org/x/crypto/bcrypt"
)

const distribution = "registry:3@sha256:b16f50434f3fc0f545c4b340b166b0d80f229c027859729bff1407396d006586"

func private(t *testing.T, users []string, passwords [][]byte) registry.Server {
	dir := t.TempDir()
	run(t, "openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1", "-subj", "/CN=loopback",
		"-addext", "subjectAltName=IP:127.0.0.1", "-keyout", dir+"/tls.key", "-out", dir+"/tls.crt")
	var ht bytes.Buffer
	for i, u := range users {
		hash, err := bcrypt.GenerateFromPassword(passwords[i], bcrypt.MinCost)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&ht, "%s:%s\n", u, hash)
	}
	write(t, dir+"/htpasswd", ht.Bytes())
	ref := distribution
	if os.Getenv("MATRESTRA_TEST_REGISTRY_LOCAL") == "1" {
		ref = docker(t, "image", "inspect", "--format", "{{.Id}}", distribution)
	}
	id := docker(t, "create", "--name", name(), "--cap-drop=ALL", "--security-opt=no-new-privileges:true", "-p", "127.0.0.1::5000",
		"-e", "REGISTRY_HTTP_TLS_CERTIFICATE=/tls.crt", "-e", "REGISTRY_HTTP_TLS_KEY=/tls.key",
		"-e", "REGISTRY_AUTH=htpasswd", "-e", "REGISTRY_AUTH_HTPASSWD_REALM=lab", "-e", "REGISTRY_AUTH_HTPASSWD_PATH=/htpasswd", ref)
	t.Cleanup(func() { docker(t, "rm", "-f", "-v", id) })
	for _, f := range []string{"tls.key", "tls.crt", "htpasswd"} {
		// Rootless daemons may translate the copied file owner. The private
		// parent remains 0700, only this disposable fixture reads these files.
		if err := os.Chmod(dir+"/"+f, 0444); err != nil {
			t.Fatal(err)
		}
		docker(t, "cp", dir+"/"+f, id+":/"+f)
	}
	docker(t, "start", id)
	host := docker(t, "port", id, "5000/tcp")
	if !strings.HasPrefix(host, "127.0.0.1:") {
		t.Fatal("non-local registry")
	}
	return registry.Server{Host: host, Repository: "lab/image", CA: file(t, dir+"/tls.crt")}
}

func TestPrivate(t *testing.T) {
	c := connect(t)
	platform := c.Identity().Platform
	ctx := t.Context()
	var images []domain.Image
	for range 2 {
		data := []byte(rand.Text())
		id := build(t, c, data, domain.Sum(data))
		img, err := c.Export(ctx, id)
		if err != nil {
			t.Fatal("export", err)
		}
		images = append(images, img)
		docker(t, "image", "rm", id)
	}
	users := []string{"a", "medium-user", "longer-user-name"}
	passwords := [][]byte{[]byte(rand.Text()[:9]), []byte(rand.Text()), []byte((rand.Text() + rand.Text() + rand.Text())[:71])}
	server := private(t, users, passwords)
	for k, u := range users {
		t.Run("length-"+strconv.Itoa(len(passwords[k])), func(t *testing.T) {
			server.Username = u
			allow := func(context.Context) error { return nil }
			r, err := registry.Open(server, allow)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			pass := passwords[k]
			for range 30 {
				if err = r.Login(ctx, pass); err == nil {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			if err != nil {
				t.Fatal("login", err)
			}
			if err = r.Login(ctx, []byte("invalid")); err != registry.ErrRegistry {
				t.Fatal("invalid password accepted")
			}
			other := server
			other.CA = nil
			untrusted, err := registry.Open(other, allow)
			if err != nil {
				t.Fatal(err)
			}
			defer untrusted.Close()
			if untrusted.Login(ctx, pass) == nil {
				t.Fatal("untrusted private CA")
			}
			for _, img := range images {
				if err := r.Push(ctx, pass, "candidate", img, img.Pin(platform)); err != nil {
					t.Fatal("push", err)
				}
			}
			pin := images[0].Pin(platform)
			now, err := r.Resolve(ctx, pass, "candidate")
			if err != nil || now == pin.Manifest || now != images[1].Pin(platform).Manifest {
				t.Fatal("tag did not move")
			}
			got, err := r.Pull(ctx, pass, pin.Manifest, platform)
			if err != nil || got.Pin(platform) != pin {
				t.Fatal("pinned pull", err)
			}
			if err = c.Import(ctx, got, pin); err != nil {
				t.Fatal("import", err)
			}
			id, err := c.LocalID(ctx, pin)
			if err != nil {
				t.Fatal(err)
			}
			docker(t, "image", "rm", id)
		})
	}
}
