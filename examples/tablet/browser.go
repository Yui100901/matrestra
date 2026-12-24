package main

import (
	_ "embed"
	"errors"
	"html/template"
	"net/http"
	"sync"
	"time"

	"github.com/Yui100901/matrestra/sdk/control"
)

//go:embed page.html
var content string
var page = template.Must(template.New("tablet").Parse(content))

type tablet struct {
	mu                         sync.Mutex
	config                     control.Config
	host, root, launch, cookie string
	login                      *control.Login
	session                    *control.Session
	notice                     string
	started                    bool
}

func (t *tablet) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Host != t.host || r.URL.RawPath != "" || r.Method == "POST" && r.Header.Get("Origin") != "http://"+t.host {
		http.Error(w, "拒绝请求", 403)
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	back := func() { http.Redirect(w, r, "/tablet/", http.StatusSeeOther) }
	if !t.started && r.Method == "GET" && r.URL.Path == "/tablet/start/"+t.launch {
		t.started = true
		http.SetCookie(w, &http.Cookie{Name: t.cookie, Value: t.launch, Path: "/tablet/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
		back()
		return
	}
	if c, err := r.Cookie(t.cookie); err != nil || !t.started || c.Value != t.launch {
		http.Error(w, "请用终端中显示的一次性地址打开本机示例。", 403)
		return
	}
	if t.session != nil && !time.Now().Before(t.session.ExpiresAt) {
		t.session = nil
		t.notice = "会话已到期，请重新授权。"
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /tablet/":
		// Same-origin form navigation needs an Origin. All callbacks, launch
		// links and redirects retain the stricter no-referrer policy.
		if r.URL.RawQuery != "" {
			back()
			return
		}
		w.Header().Set("Referrer-Policy", "same-origin")
		v := struct{ Notice, Expiry string }{Notice: t.notice}
		if t.session != nil {
			v.Expiry = t.session.ExpiresAt.Local().Format("2006-01-02 15:04:05 MST")
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = page.Execute(w, v)
	case "POST /tablet/login":
		if t.session != nil {
			back()
			return
		}
		login, err := t.config.Begin(t.root + "callback")
		if err != nil {
			http.Error(w, "请核对应用配置", 500)
			return
		}
		t.login = login
		http.Redirect(w, r, login.URL(), http.StatusSeeOther)
	case "GET /tablet/callback":
		if t.login != nil {
			s, err := t.login.Complete(r.Context(), t.root+"callback?"+r.URL.RawQuery)
			if !errors.Is(err, control.ErrCallback) {
				t.login = nil
				t.notice = "未获授权，请核对授权范围后重试。"
				if err == nil {
					t.session = s
					t.notice = "授权成功"
				}
			}
		}
		back()
	case "POST /tablet/logout":
		t.login = nil
		if t.session != nil {
			if err := t.session.Revoke(r.Context(), ""); err != nil {
				t.notice = "未能确认撤销，请重试或在控制台核查。"
			} else {
				t.notice = "已撤销本次会话"
				t.session = nil
			}
		}
		back()
	default:
		http.NotFound(w, r)
	}
}
