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
func Push(body []byte, id int64, name string, repo api.RepoSpec) (string, string) {
	var p struct {
		Ref        string `json:"ref"`
		After      string `json:"after"`
		Repository struct {
			ID       int64  `json:"id"`
			FullName string `json:"full_name"`
		} `json:"repository"`
	}
	if json.Unmarshal(body, &p) != nil || p.Repository.ID != id || id < 1 || p.Repository.FullName != name || p.Ref == "" {
		return "", "repository"
	}
	prefix := "refs/heads/"
	if repo.Kind == "tag" {
		prefix = "refs/tags/"
	}
	if p.Ref != prefix+repo.Ref || len(p.After) == 40 && strings.Trim(p.After, "0") == "" {
		return "", "ignored"
	}
	if !SHA(p.After) {
		return "", "payload"
	}
	return p.After, ""
}
