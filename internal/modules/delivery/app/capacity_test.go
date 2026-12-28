package app

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	"github.com/Yui100901/matrestra/internal/platform/remote/preflight"
)

func TestReadProductBoundaries(t *testing.T) {
	body := []byte("untouched bytes")
	var raw bytes.Buffer
	if err := (domain.Content{Files: []domain.File{{Data: body}}}).Encode(&raw); err != nil {
		t.Fatal(err)
	}
	frames := bytes.Clone(raw.Bytes())
	h := sha256.Sum256(body)
	raw.Write(h[:])
	packet := raw.Bytes()
	var stored bytes.Buffer
	combined := io.MultiReader(&raw, bytes.NewReader([]byte("next")))
	m, err := readProduct(combined, api.BuildProduct{Kind: "file"}, nil, &stored)
	if err != nil || fmt.Sprintf("%x", h) != m.Digest || m.Bytes != int64(len(body)) || !bytes.Equal(stored.Bytes(), frames) {
		t.Fatal("wire mismatch", err, m)
	}
	if rest, _ := io.ReadAll(combined); string(rest) != "next" {
		t.Fatal("read past an output")
	}
	for i := range len(packet) {
		if _, err := readProduct(bytes.NewReader(packet[:i]), api.BuildProduct{Kind: "file"}, nil, io.Discard); err == nil {
			t.Fatalf("accepted %d", i)
		}
	}
	for _, i := range []int{len(frames) - 2, len(packet) - 1} {
		data := bytes.Clone(packet)
		data[i] ^= 1
		if _, err := readProduct(bytes.NewReader(data), api.BuildProduct{Kind: "file"}, nil, io.Discard); err == nil {
			t.Fatalf("undetected change %d", i)
		}
	}
}

func TestAtomicProductIntake(t *testing.T) {
	b := build{Definition: api.BuildProfile{Products: []api.BuildProduct{{Name: "one"}, {Name: "two"}}}}
	for _, tc := range []struct {
		count, reported int
		secret          bool
		status          string
	}{
		{2, 2, false, "success"}, {1, 2, false, "failed"}, {2, 1, false, "failed"}, {2, 2, true, "failed"},
	} {
		r := api.BuildResult{Status: "review"}
		x := intake{result: &r, b: b, items: make([]original, tc.count)}
		if tc.secret {
			x.b.Credential = "private"
		}
		x.finish(runner.Reply{Status: "success", Exit: 0, Output: "ok", ProductCount: tc.reported})
		if r.Status != tc.status || tc.status != "success" && (r.Output != "" || BuildOutputs(r) != nil) || r.Capacity != nil {
			t.Fatal(tc, r)
		}
	}
	for _, cause := range []string{"product_full", "product_capture", "product_stream", "untrusted text"} {
		r := api.BuildResult{Status: "review"}
		x := intake{result: &r, b: b}
		x.finish(runner.Reply{Status: "failed", Failure: cause, FailedProduct: 2})
		if cause == "untrusted text" {
			if r.Failure != "" || r.Progress != nil {
				t.Fatal("untrusted sender error")
			}
			continue
		}
		if r.Failure != cause || r.Status != "failed" || r.Progress == nil || r.Progress.Product != "two" || len(r.Artifacts) != 0 {
			t.Fatal(cause, r)
		}
	}
}

func TestBuildPreflightDiagnostics(t *testing.T) {
	for _, code := range []string{"executor_platform", "executor_start", "seal_unavailable"} {
		for _, private := range []bool{true, false} {
			var result api.BuildResult
			capture(&result, runner.Reply{Status: "failed", Exit: -1, Failure: code, Log: "untrusted detail", Output: "untrusted output"}, private)
			if result.Status != "failed" || result.Log == "" || result.Log == "untrusted detail" || result.Output != "" {
				t.Fatal(code, private)
			}
		}
	}
}

func TestDeployPreflightKeepsFence(t *testing.T) {
	for err, reason := range map[error]string{preflight.ErrPlatform: "executor_platform", preflight.ErrBootstrap: "executor_start", io.ErrUnexpectedEOF: "lost_receipt"} {
		for _, phase := range []string{"sending", "switching"} {
			var d deployment
			d.Phase = phase
			acceptReceipt(&d, runner.Receipt{}, err)
			if d.Phase != phase || d.Status != "review" || d.Reason != reason {
				t.Fatal(phase, d.Status, d.Reason)
			}
		}
	}
}
