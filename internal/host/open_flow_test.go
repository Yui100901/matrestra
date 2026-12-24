//go:build flows || rooms || complete

package host

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	"github.com/Yui100901/matrestra/protocol/control"
)

func TestOpenGrantBoundResultsAndRollingLimit(t *testing.T) {
	h, op := clientFlow(t)
	advance := h.wireClock()
	w := h.serveClient(t)
	visitor, _, _ := h.operator(t, "visitor", "projects.read", "scenes.read", "scenes.run")
	cookie := w.loginUser(t, visitor)
	app := h.tablet(t)
	scope := h.scope(visitor, op)
	scope.Quota, scope.RatePerMinute, scope.TimeoutSeconds = 2, 1, 8
	scope.Operations[0].Outputs = []string{"positive"}
	g := *h.edit(t, clientGrant(app, scope)).Grant
	token := w.exchange(t, cookie, app, g)
	path := openPath(op)
	catalog := "/open/v1/instances/" + op.Ref.InstanceID + "/operations"
	r := w.open(t, token, catalog, "", "")
	var list control.Catalog
	r.expect(t, 200, &list)
	r.private(t, op.GraphID, visitor.ID, app.ID, g.ID, token)
	if len(list.Operations) != 1 || list.Operations[0].Key != "test_sign" || list.Operations[0].TimeoutSeconds != 8 || len(list.Operations[0].Outputs) != 1 {
		t.Fatal("catalog")
	}
	q := w.openRequest(t, "", catalog, "", "")
	q.AddCookie(&http.Cookie{Name: iamhttp.CookieName, Value: cookie})
	w.send(t, q).expect(t, 401, nil)
	q = w.openRequest(t, token, catalog, "", "")
	q.Header.Add("Authorization", "Bearer "+token)
	w.send(t, q).expect(t, 401, nil)
	w.open(t, "", catalog+"?access_token=x", "", "").expect(t, 400, nil)
	w.open(t, token, "/open/v1/instances/other/operations", "", "").expect(t, 403, nil)
	w.open(t, token, strings.Replace(path, "/1/", "/2/", 1), "key", `{"n":1}`).expect(t, 403, nil)
	for _, change := range []func(*http.Request){
		func(r *http.Request) { r.Header.Del("Idempotency-Key") },
		func(r *http.Request) { r.Header.Add("Idempotency-Key", "other") },
		func(r *http.Request) { r.Header.Set("Idempotency-Key", strings.Repeat("x", 129)) },
		func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
		func(r *http.Request) { r.Header.Set("Content-Encoding", "gzip") },
	} {
		q := w.openRequest(t, token, path, "key", `{"n":1}`)
		change(q)
		w.send(t, q).expect(t, 400, nil)
	}
	const body = `{"n":2}`
	// Four independent TLS submissions race over the same key. Only one
	// admission and one charge are allowed, even with a rate limit of one.
	type attempt struct {
		value   control.Accepted
		status  int
		elapsed time.Duration
	}
	ch := make(chan attempt, 4)
	for range 4 {
		req := w.openRequest(t, token, path, "shared", body)
		go func() {
			var v control.Accepted
			var status int
			started := time.Now()
			defer func() { ch <- attempt{v, status, time.Since(started)} }()
			resp, err := w.http.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			status = resp.StatusCode
			if resp.StatusCode != 202 || json.NewDecoder(resp.Body).Decode(&v) != nil {
				v = control.Accepted{}
			}
		}()
	}
	var a control.Accepted
	for i := range 4 {
		got := <-ch
		t.Logf("submission %d HTTP %d in %v", i+1, got.status, got.elapsed)
		if i == 0 {
			a = got.value
		}
		if got.value.ID == "" || got.value != a {
			t.Error("concurrent retry failed or created another operation")
		}
	}
	if t.Failed() {
		t.FailNow()
	}
	if again := w.accepted(t, token, path, "shared", ` { "n" : 2.0 } `); a != again {
		t.Fatal("changed invocation")
	}
	w.open(t, token, path, "shared", `{"n":3}`).expect(t, 409, nil)
	v := w.publicResult(t, token, a)
	if v.State != "success" || v.Deadline-v.AcceptedAt != 8000 || string(v.Outputs["positive"]) != "true" {
		t.Fatal("public output", v)
	}
	priv := h.result(t, a.ID, "success")
	w.open(t, token, a.StatusURL, "", "").private(t, op.GraphID, priv.Calls[0].RunID, app.ID, g.ID, visitor.ID)
	if priv.AppID != app.ID || priv.Subject != visitor.ID || priv.Source != "APP" {
		t.Fatal("lineage")
	}
	hst, err := h.ops.History(h.ctx, api.SceneHistory{InstanceID: op.Ref.InstanceID})
	if err != nil || len(hst.Items) != 1 {
		t.Fatal("duplicate operation")
	}
	advance(time.Minute - time.Millisecond)
	var p api.Problem
	r = w.open(t, token, path, "next", body)
	r.expect(t, 429, &p)
	if p.Code != "rate_limited" || r.header.Get("Retry-After") != "60" || p.RequestID == "" {
		t.Fatal("rate hint")
	}
	advance(time.Millisecond)
	b := w.accepted(t, token, path, "next", body)
	if a.ID == b.ID {
		t.Fatal("new key")
	}
	r = w.open(t, token, path, "full", body)
	r.expect(t, 429, &p)
	if p.Code != "quota_exhausted" || r.header.Get("Retry-After") != "" {
		t.Fatal("quota")
	}
	grants, err := h.registry.Grants(h.ctx, api.ClientQuery{AppID: app.ID})
	if err != nil || len(grants.Items) != 1 || grants.Items[0].Used != 2 {
		t.Fatal("meter")
	}
	w.oauth(t, "revoke", url.Values{"client_id": {app.ID}, "token": {token}}, "", "").expect(t, 200, nil)
	w.open(t, token, a.StatusURL, "", "").expect(t, 401, nil)
	next := w.exchange(t, cookie, app, g)
	if w.accepted(t, next, path, "shared", body) != a {
		t.Fatal("new token cannot replay")
	}
	w.publicResult(t, next, a)
	remove := appChange(app, "revoke")
	remove.GrantID = g.ID
	h.edit(t, remove)
	g2 := *h.edit(t, clientGrant(app, scope)).Grant
	replacement := w.exchange(t, cookie, app, g2)
	w.open(t, replacement, a.StatusURL, "", "").expect(t, 403, nil)
	w.open(t, replacement, path, "shared", body).expect(t, 403, nil)
	w.open(t, next, path, "x", body).expect(t, 401, nil)
}

func TestOpenIsolationAcrossApplicationsAndSubjects(t *testing.T) {
	h, op := clientFlow(t)
	h.wireClock()
	w := h.serveClient(t)
	user, _, _ := h.operator(t, "visitor", "projects.read", "scenes.read", "scenes.run")
	other, _, binding := h.operator(t, "guest", "projects.read", "scenes.read", "scenes.run")
	app := h.tablet(t)
	path := openPath(op)
	var originals []control.Accepted
	var tokens []string
	for _, pair := range []struct {
		person api.Member
		app    api.ClientApp
	}{{user, app}, {user, h.tablet(t)}, {other, app}} {
		grant := *h.edit(t, clientGrant(pair.app, h.scope(pair.person, op))).Grant
		token := w.exchange(t, w.loginUser(t, pair.person), pair.app, grant)
		a := w.accepted(t, token, path, "same", `{"n":-1}`)
		if v := w.publicResult(t, token, a); v.State != "success" || len(v.Outputs) != 0 {
			t.Fatal("unauthorized output")
		}
		for i, prior := range originals {
			w.open(t, token, prior.StatusURL, "", "").expect(t, 403, nil)
			w.open(t, tokens[i], a.StatusURL, "", "").expect(t, 403, nil)
		}
		originals = append(originals, a)
		tokens = append(tokens, token)
	}
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	w.open(t, tokens[2], originals[2].StatusURL, "", "").expect(t, 403, nil)
	w.open(t, tokens[2], path, "next", `{"n":3}`).expect(t, 403, nil)
	w.publicResult(t, tokens[0], originals[0])
}
