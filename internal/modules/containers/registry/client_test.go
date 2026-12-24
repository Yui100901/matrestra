package registry

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

func TestNoRedirectOrCredentialReflection(t *testing.T) {
	const pass = "unique-fixture-password"
	const user = "test"
	var requests atomic.Int32
	encoded := base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "Basic "+encoded {
			t.Error("wrong authorization")
		}
		w.Header().Set("Location", "/v2/another/repository")
		w.Header().Set("WWW-Authenticate", pass)
		w.WriteHeader(http.StatusTemporaryRedirect)
		fmt.Fprint(w, pass, encoded)
	}))
	defer server.Close()
	s := Server{Host: strings.TrimPrefix(server.URL, "https://"), Repository: "lab/image", Username: user,
		CA: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}
	var block atomic.Bool
	client, err := Open(s, func(context.Context) error {
		if block.Load() {
			return ErrRegistry
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err = client.Login(t.Context(), []byte(pass)); err != ErrRegistry || strings.Contains(err.Error(), pass) || strings.Contains(err.Error(), encoded) {
		t.Fatal("authentication leak")
	}
	block.Store(true)
	if client.Login(t.Context(), []byte(pass)) == nil || requests.Load() != 1 {
		t.Fatal("unexpected second request")
	}
	if _, err = client.Pull(t.Context(), []byte(pass), "latest", "linux/amd64"); err == nil {
		t.Fatal("mutable pin")
	}
	for _, value := range []string{"//other.invalid/v2/lab/image/blobs/uploads/id", "http://" + s.Host + "/v2/lab/image/blobs/uploads/id",
		"https://user@" + s.Host + "/v2/lab/image/blobs/uploads/id", "/v2/lab/other/blobs/uploads/id", "/v2/lab/image/blobs/uploads/id?digest=other", "/v2/lab/image/blobs/uploads/a%2Fb"} {
		if _, err := client.location(value, domain.Sum(nil)); err == nil {
			t.Fatalf("unsafe session %s", value)
		}
	}
	if _, err := client.location("/v2/lab/image/blobs/uploads/id?_state=abc", domain.Sum(nil)); err != nil {
		t.Fatal(err)
	}
}

func TestWrongTrustOrAddress(t *testing.T) {
	for _, s := range []Server{
		{Host: "user:pass@host", Repository: "lab", Username: "a"},
		{Host: "host/path", Repository: "lab", Username: "a"},
		{Host: "host", Repository: "../lab", Username: "a"},
		{Host: "host", Repository: "lab", Username: "a:b"},
		{Host: "host", Repository: "lab", Username: "a", CA: []byte("invalid")},
	} {
		if _, err := Open(s, func(context.Context) error { return nil }); err == nil {
			t.Fatal("invalid policy")
		}
	}
}
