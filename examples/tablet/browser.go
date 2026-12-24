package main

import (
	"context"
	"embed"
	"errors"
	"html/template"
	"net/http"
	"sync"
	"time"

	"github.com/Yui100901/matrestra/sdk/control"
)

//go:embed page.html receipt.html panel.css panel.js
var assets embed.FS

var page = template.Must(template.New("tablet").Funcs(labels).ParseFS(assets, "*.html"))

type tablet struct {
	mu                         sync.Mutex
	config                     control.Config
	host, root, launch, cookie string
	login                      *control.Login
	session                    *control.Session
	notice                     string
	started                    bool
	instance, label            string
	panel                      panel
	denied                     bool
}

func (t *tablet) clear(message string) {
	t.session, t.notice, t.panel, t.denied = nil, message, panel{}, false
}

func (t *tablet) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Host != t.host || r.URL.RawPath != "" || r.Method == "POST" && (r.Header.Get("Origin") != "http://"+t.host || r.URL.RawQuery != "") {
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
		t.clear("会话已到期，请重新授权。")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()
	switch r.Method + " " + r.URL.Path {
	case "GET /tablet/panel.css", "GET /tablet/panel.js":
		http.ServeFileFS(w, r, assets, r.URL.Path[len("/tablet/"):])
	case "GET /tablet/":
		// Same-origin form navigation needs an Origin. All callbacks, launch
		// links and redirects retain the stricter no-referrer policy.
		if r.URL.RawQuery != "" {
			back()
			return
		}
		w.Header().Set("Referrer-Policy", "same-origin")
		t.show(ctx, w)
	case "GET /tablet/progress":
		if t.session != nil && !t.denied && t.instance != "" && t.panel.poll() {
			if err := t.panel.refresh(ctx, t.session, t.instance); err != nil {
				t.failed(err)
			} else if t.panel.poll() {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_ = page.ExecuteTemplate(w, "receipt.html", t.panel.Latest)
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
	case "POST /tablet/invoke":
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		if t.session == nil || t.denied || t.instance == "" || r.ParseForm() != nil {
			http.Error(w, "无法提交，请返回控制台刷新。", http.StatusBadRequest)
			return
		}
		in := t.panel.form(r.PostForm)
		if in == nil {
			http.Error(w, "操作或参数无效，或该表单已提交。请返回控制台刷新。", http.StatusConflict)
			return
		}
		t.notice = ""
		if err := t.panel.submit(ctx, t.session, t.instance, in); err != nil {
			t.failed(err)
			back()
			return
		}
		http.Redirect(w, r, "/tablet/#activity", http.StatusSeeOther)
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
				t.clear("已撤销本次会话")
			}
		}
		back()
	default:
		http.NotFound(w, r)
	}
}
