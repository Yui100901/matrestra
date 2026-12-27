package runner

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
)

func TestLinuxProducts(t *testing.T) {
	for _, tc := range []struct {
		kind, script  string
		first, second int64
		entries       int
		fail          bool
	}{
		{"file", "truncate -s 9437184 a b", 9 << 20, 9 << 20, 1, false},
		{"file", "truncate -s 68157441 a; touch b", 68157441, 0, 1, false},
		{"directory", "touch a; mkdir -p b/sub; i=0; while [ $i -lt 2049 ]; do : > b/sub/f$i; i=$((i+1)); done; mkdir b/empty", 0, 0, 2051, false},
		{"directory", "touch a; mkdir b; ln -s /etc/hosts b/link", 0, 0, 0, true},
		{"file", "touch a; ln a b", 0, 0, 0, true},
	} {
		c := linuxRunner(t, program)
		req := Request{Script: tc.script, Env: map[string]string{}, Timeout: 30, Products: []api.BuildProduct{{Kind: "file", Path: "a"}, {Kind: tc.kind, Path: "b"}}}
		var seen []domain.Measurement
		reply, err := Build(c, req, func(i int, platform string, r io.Reader) error {
			m, err := domain.Inspect(r, req.Products[i].Kind, nil)
			if err != nil {
				return err
			}
			var hash [32]byte
			if _, err := io.ReadFull(r, hash[:]); err != nil || hex.EncodeToString(hash[:]) != m.Digest {
				return domain.ErrFrame
			}
			seen = append(seen, m)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if tc.fail {
			if reply.Status != "failed" || reply.Failure != "product_capture" || len(seen) != 0 || reply.ProductCount != 0 {
				t.Fatal("unsafe product", reply)
			}
			continue
		}
		if reply.Status != "success" || len(seen) != 2 || seen[0].Bytes != tc.first || seen[1].Bytes != tc.second || seen[1].Entries != tc.entries {
			t.Fatal(tc, reply, seen)
		}
	}
}

func TestProductReplyFraming(t *testing.T) {
	reply := Reply{Status: "success", Platform: "linux/amd64", ProductCount: 1}
	raw, _ := json.Marshal(reply)
	header := append(raw, '\n')
	req := Request{Products: []api.BuildProduct{{Kind: "file", Path: "a"}}}
	accept := func(_ int, _ string, r io.Reader) error {
		var first [1]byte
		_, err := io.ReadFull(r, first[:])
		return err
	}
	for _, tail := range []string{"", "a", "aa"} {
		var got Reply
		err := readReply(io.MultiReader(bytes.NewReader(header), strings.NewReader(tail)), req, &got, accept)
		if (err == nil) != (tail == "a") {
			t.Fatal(tail, err)
		}
	}
	for _, bad := range []Request{{}, {Products: req.Products, Secret: []byte("secret")}} {
		var got Reply
		if err := readReply(bytes.NewReader(append(header, 'a')), bad, &got, accept); err == nil {
			t.Fatal("undeclared product")
		}
	}
	var got Reply
	if err := readReply(strings.NewReader(strings.Repeat(" ", 300<<10)+"{}\n"), Request{}, &got, nil); err == nil {
		t.Fatal("oversize control")
	}
}
