package runner

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestPrivateEnvironmentReceivesProductsOnly(t *testing.T) {
	r := Request{PrivateEnvironment: true, Products: []api.BuildProduct{{Name: "out", Path: "out", Kind: "file"}}}
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(Reply{Status: "success", Log: "value", Output: "value", Platform: "linux/amd64", ProductCount: 1}); err != nil {
		t.Fatal(err)
	}
	buf.WriteString("product")
	var reply Reply
	var product bytes.Buffer
	err := readReply(&buf, r, &reply, func(index int, platform string, reader io.Reader) error {
		_, err := io.Copy(&product, reader)
		return err
	})
	if err != nil || product.String() != "product" || reply.Log != "" || reply.Output != "" || reply.Status != "success" {
		t.Fatal("product or private output", err)
	}
}
