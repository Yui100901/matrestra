package acceptance

import (
	"bytes"
	"crypto/rand"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
)

func marker(t *testing.T, id string) string {
	dst := t.TempDir() + "/value"
	docker(t, "cp", id+":/data/items/value", dst)
	return string(file(t, dst))
}

func TestRestore(t *testing.T) {
	requireLab(t)
	dir := os.Getenv("MATRESTRA_TEST_IMPORT")
	digest := os.Getenv("MATRESTRA_TEST_DIGEST")
	simulated := false
	if dir == "" {
		dir = os.Getenv("MATRESTRA_TEST_SIMULATE_ORIGIN")
		if dir == "" {
			t.Skip("requires a package from TestCapture")
		}
		digest = string(file(t, dir+"/digest"))
		simulated = true
	}
	ctx := t.Context()
	c := connect(t)
	data := file(t, dir+"/fixture.json")
	b, err := domain.Decode(data, digest)
	if err != nil {
		t.Fatal(err)
	}
	target := engine.Target{Operation: rand.Text(), Name: name(), Digest: digest}
	if simulated {
		if b.Source != c.Identity().ID {
			t.Fatal("expected same-engine fixture")
		}
		if _, err = c.PreviewRestore(ctx, target, data); err == nil {
			t.Fatal("source engine accepted as target")
		}
		t.Log("local exercise with a synthetic origin only")
		b.Source = "simulated-origin"
		data, err = b.Encode()
		if err != nil {
			t.Fatal(err)
		}
		target.Digest = domain.Sum(data)
	} else if b.Source == c.Identity().ID || b.Source == "simulated-origin" {
		t.Fatal("target must be a fresh daemon")
	}
	if _, err = c.LocalID(ctx, b.Pin); err != engine.ErrMissing {
		t.Fatal("test target already has source image")
	}
	preview, err := c.PreviewRestore(ctx, target, data)
	if err != nil {
		t.Fatal("preview", err)
	}
	if len(preview.Mounts) != 1 || preview.Mounts[0].Name == b.Volumes[0].Mount.Name {
		t.Fatal("invalid target plan")
	}
	bad := bytes.Clone(data)
	bad[len(bad)/2] ^= 1
	if _, err = c.Restore(ctx, target, bad); err != domain.ErrPackage {
		t.Fatal("corrupt package accepted")
	}
	if _, err = c.LocalID(ctx, b.Pin); err != engine.ErrMissing {
		t.Fatal("side effect before validation")
	}
	if _, err = c.PreviewRestore(ctx, target, data); err != nil {
		t.Fatal("unexpected reservation")
	}
	t.Cleanup(func() {
		if slices.Contains(strings.Fields(docker(t, "ps", "-a", "--filter", "label=io.matrestra.operation="+target.Operation, "--format", "{{.Names}}")), target.Name) {
			docker(t, "rm", "-f", "-v", target.Name)
		}
		for _, v := range strings.Fields(docker(t, "volume", "ls", "--filter", "label=io.matrestra.operation="+target.Operation, "--quiet")) {
			docker(t, "volume", "rm", v)
		}
		for _, id := range []string{b.Pin.ID, b.Pin.Manifest} {
			if slices.Contains(strings.Fields(docker(t, "image", "ls", "--all", "--no-trunc", "--quiet")), id) {
				docker(t, "image", "rm", id)
			}
		}
	})
	receipt, err := c.Restore(ctx, target, data)
	if err != nil {
		t.Fatal("restore", err)
	}
	id, err := c.LocalID(ctx, b.Pin)
	if err != nil || docker(t, "inspect", "--format", "{{.Image}}", receipt.Container) != id {
		t.Fatal("unbound engine identifier")
	}
	t.Log("verified local image ID uses manifest", id == b.Pin.Manifest)
	if receipt.Image != b.Pin.ID || receipt.Health != "healthy" || receipt.Configuration != preview.Configuration ||
		!reflect.DeepEqual(receipt.Mounts, preview.Mounts) || marker(t, receipt.Container) != "fixture-v1" {
		t.Fatal("live result mismatch")
	}
	docker(t, "exec", receipt.Container, "/app", "change")
	c.Close()
	fresh := connect(t)
	result, err := fresh.Reconcile(ctx, target, data)
	if err != nil || !reflect.DeepEqual(receipt, result) {
		t.Fatal("lost receipt", err)
	}
	if _, err = fresh.Restore(ctx, target, data); err != engine.ErrConflict {
		t.Fatal("duplicate restore")
	}
	if marker(t, receipt.Container) != "post-restore" {
		t.Fatal("overwrote live data")
	}
	t.Log("verified image, configuration, volume, health and read-only reconciliation after reconnect")
}
