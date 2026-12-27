package acceptance

import (
	"context"
	"crypto/rand"
	"strconv"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/registry"
)

func TestPrivate(t *testing.T) {
	c := connect(t)
	platform := c.Identity().Platform
	ctx := t.Context()
	var images []domain.Image
	for range 2 {
		data := []byte(rand.Text())
		id := build(t, c, data, domain.Sum(data))
		img, err := c.Export(ctx, id)
		defer img.Close()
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
			defer got.Close()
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
