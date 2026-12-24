package draft

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestConjunctionsAndNegation(t *testing.T) {
	for _, tc := range []struct{ question, key, rule string }{
		{"构建并发布到生产", "parallel", Unknown},
		{"构建并发布到生产", "production", Forbidden},
		{"并发部署主产物和次产物", "parallel", Must},
		{"上游构建已完成，仅部署主产物", "build", Upstream},
		{"构建完成后部署主产物", "build", Must},
		{"只部署次产物，禁止重新构建", "build", Forbidden},
		{"不需要失败通知，仅构建", "notify", Forbidden},
		{"不消费主产物，部署次产物", "primary", Forbidden},
	} {
		if got := Infer(tc.question).Rules[tc.key]; got != tc.rule {
			t.Fatal(tc, got)
		}
	}
	if len(Infer("禁止部署，但要部署主产物").Problems) == 0 {
		t.Fatal("conflicting instructions accepted")
	}
}

func TestRejectUntrustedDrafts(t *testing.T) {
	b, _ := json.Marshal(Template(Infer("等待")))
	raw := string(b)
	if _, err := Parse(raw); err != nil {
		t.Fatal(err)
	}
	for _, candidate := range []string{
		raw + "{}", strings.Replace(raw, `"nodes"`, `"Nodes"`, 1),
		strings.Replace(raw, `"nodes"`, `"nodes":[],"nodes"`, 1),
		strings.Replace(raw, `"edges"`, `"publish":true,"edges"`, 1),
		strings.Replace(raw, `"engine.wait"`, `"engine.call"`, 1),
		strings.Replace(raw, `"MANUAL"`, `"password=unsafe"`, 1),
		strings.Replace(raw, `"inputs"`, `"continue":true,"inputs"`, 1),
		strings.Replace(raw, `"port"`, `"value":"exec","port"`, 1), strings.Repeat("x", 65537),
	} {
		if _, err := Parse(candidate); err == nil {
			t.Fatal("unsafe candidate accepted")
		}
	}
}
