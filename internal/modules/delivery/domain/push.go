package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/Yui100901/matrestra/api"
)

var deliveryID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,99}$`)

func DeliveryID(v string) bool { return deliveryID.MatchString(v) }
func Verify(body, secret []byte, signature string) bool {
	if len(secret) < 16 || len(signature) != 64 || strings.ToLower(signature) != signature {
		return false
	}
	signed, err := hex.DecodeString(signature)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	return hmac.Equal(signed, mac.Sum(nil))
}

// Parse only after authenticating the original bytes. No display strings,
// checkout URLs, caller identity or arbitrary input overrides are forwarded.
func Push(body []byte, id int64, name string, repo api.RepoSpec, event, pattern string) (PushEvent, string) {
	var p struct {
		Ref        string `json:"ref"`
		After      string `json:"after"`
		RefType    string `json:"ref_type"`
		SHA        string `json:"sha"`
		Repository struct {
			ID       int64  `json:"id"`
			FullName string `json:"full_name"`
		} `json:"repository"`
	}
	if json.Unmarshal(body, &p) != nil || p.Repository.ID != id || id < 1 || p.Repository.FullName != name || p.Ref == "" {
		return PushEvent{}, "repository"
	}
	switch event {
	case "push":
	case "create":
		if p.RefType != "tag" || !ValidRef("tag", p.Ref) {
			return PushEvent{}, "ignored"
		}
		p.Ref, p.After = "refs/tags/"+p.Ref, p.SHA
	default:
		return PushEvent{}, "event"
	}
	v, ok := selectRef(repo, pattern, p.Ref)
	if !ok || (len(p.After) == 40 || len(p.After) == 64) && strings.Trim(p.After, "0") == "" {
		return PushEvent{}, "ignored"
	}
	if !SHA(p.After) {
		return PushEvent{}, "payload"
	}
	v.After = p.After
	return v, ""
}
