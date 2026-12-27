package model

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai/agent"
)

func TestSpaceEndpointPolicy(t *testing.T) {
	base, _ := New("", nil)
	item := api.AssistantEndpoint{ID: "remote", Model: "small", Endpoint: "https://models.example/chat", Adapter: Chat, TimeoutMS: 3000}
	for _, invalid := range []string{
		"http://models.example/chat", "https://localhost/chat", "https://127.0.0.1/chat", "https://[::1]/chat",
		"https://10.0.0.1/chat", "https://[::ffff:192.168.0.2]/chat", "https://169.254.169.254/chat",
		"https://user:secret@models.example/chat", "https://models.example/chat?key=secret", "https://models.example/chat#api",
		"https://models.example/../chat", "https://models.example/%2fsecret", "https://models.example:0/chat",
	} {
		bad := item
		bad.Endpoint = invalid
		if _, err := base.Extend([]api.AssistantEndpoint{bad}, 1); err == nil {
			t.Error("bad destination", invalid)
		}
	}
	injected := item
	injected.Adapter = "/bin/sh"
	if _, err := base.Extend([]api.AssistantEndpoint{injected}, 1); err == nil {
		t.Fatal("arbitrary adapter")
	}
	managed, err := base.Extend([]api.AssistantEndpoint{item}, 1)
	if err != nil || len(base.Models()) != 0 || managed.Revision() == base.Revision() {
		t.Fatal("catalog isolation", err)
	}
	tr := managed.client.Transport.(*http.Transport)
	if tr.DialContext == nil || tr.Proxy != nil || !tr.DisableKeepAlives {
		t.Fatal("unexpected transport")
	}
	if _, err = tr.DialContext(t.Context(), "tcp", "127.0.0.1:443"); err == nil {
		t.Fatal("private address accepted")
	}
	old := managed.Models()[0]
	item.Endpoint = "https://other.example/chat"
	after, err := base.Extend([]api.AssistantEndpoint{item}, 2)
	if err != nil || after.Models()[0].Target == old.Target {
		t.Fatal("binding reuse")
	}
	if _, err = after.Complete(t.Context(), old, agent.Prompt{}, []byte("secret")); !errors.Is(err, ErrConfiguration) {
		t.Fatal("stale destination")
	}
}

func TestManagedPreservesInstalledAdapter(t *testing.T) {
	base, m := testCatalog(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(reply)) })
	before, _ := json.Marshal(base.Models())
	managed, err := base.Extend([]api.AssistantEndpoint{{ID: "another", Model: "small", Adapter: Chat, Endpoint: "https://models.example/chat", TimeoutMS: 1500}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	call, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	result, err := managed.Complete(call, m[0], agent.Prompt{User: "hello"}, []byte("not-a-prompt"))
	if err != nil || result != "recovered" {
		t.Fatal("installed trust policy", err)
	}
	after, _ := json.Marshal(base.Models())
	if string(before) != string(after) {
		t.Fatal("modified another space")
	}
}
