package registry

import (
	"context"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTagsAndOptionalManifest(t *testing.T) {
	const expected = "/v2/team/app/"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name, secret, ok := r.BasicAuth(); !ok || name != "operator" || secret != "fixture" {
			t.Errorf("missing authorization")
		}
		switch r.URL.Path {
		case expected + "tags/list":
			if r.URL.Query().Get("n") != "51" {
				t.Errorf("missing page limit")
			}
			switch r.URL.Query().Get("last") {
			case "":
				w.Header().Set("Link", "<https://invalid.example/path>; rel=next")
				io.WriteString(w, `{"name":"team/app","tags":["v1","v2"]}`)
			case "v2":
				io.WriteString(w, `{"name":"team/app","tags":["v3"]}`)
			case "bad":
				io.WriteString(w, `{"name":"other/app","tags":["secret"]}`)
			case "badTag":
				io.WriteString(w, `{"name":"team/app","tags":["../../other"]}`)
			default:
				t.Errorf("unexpected page")
			}
		case expected + "manifests/absent":
			w.WriteHeader(http.StatusNotFound)
		case expected + "manifests/unknown":
			w.WriteHeader(http.StatusForbidden)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	s := Server{Host: strings.TrimPrefix(server.URL, "https://"), Repository: "team/app", Username: "operator", CA: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}
	c, err := Open(s, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	key := []byte("fixture")
	tags, next, err := c.Tags(t.Context(), key, "")
	if err != nil || strings.Join(tags, ",") != "v1,v2" || next != "v2" {
		t.Fatal("first page", err)
	}
	tags, next, err = c.Tags(t.Context(), key, next)
	if err != nil || strings.Join(tags, ",") != "v3" || next != "" {
		t.Fatal("second page", err)
	}
	for _, v := range []string{"bad", "badTag", "x&n=500"} {
		if _, _, err := c.Tags(t.Context(), key, v); err == nil {
			t.Fatal("bad page", v)
		}
	}
	if pin, err := c.ResolveOptional(t.Context(), key, "absent"); pin != "" || err != nil {
		t.Fatal("404", err)
	}
	if _, err := c.ResolveOptional(t.Context(), key, "unknown"); err == nil {
		t.Fatal("403 accepted")
	}
	if _, err := c.Resolve(t.Context(), key, "absent"); err == nil {
		t.Fatal("absent tag resolved")
	}
	// A console-selected host must never reach loopback even when the TLS
	// certificate, request and anonymous credentials would be accepted.
	s.Managed = true
	s.Username = ""
	anon, err := Open(s, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer anon.Close()
	if _, _, err := anon.Tags(t.Context(), nil, ""); err == nil {
		t.Fatal("reached loopback")
	}
}
