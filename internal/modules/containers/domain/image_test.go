package domain

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"testing"
)

func sample(compressed bool) Image {
	data := []byte("layer bytes")
	config := []byte(fmt.Sprintf(`{"architecture":"amd64","os":"linux","rootfs":{"type":"layers","diff_ids":[%q]}}`, Sum(data)))
	kind := Raw
	if compressed {
		kind = Gzip
		var buf bytes.Buffer
		w := gzip.NewWriter(&buf)
		w.Write(data)
		w.Close()
		data = buf.Bytes()
	}
	m := Manifest{SchemaVersion: 2, MediaType: OCI, Config: Describe(Config, config), Layers: []Descriptor{Describe(kind, data)}}
	b, _ := json.Marshal(m)
	return Image{Manifest: b, Config: config, Layers: [][]byte{data}}
}

func TestImageIdentity(t *testing.T) {
	for _, compressed := range []bool{false, true} {
		img := sample(compressed)
		p := img.Pin("linux/amd64")
		archive, err := img.Archive(p)
		if err != nil {
			t.Fatal(err)
		}
		manifest, err := ReadArchive(archive, p.Manifest, p.Platform)
		if err != nil || manifest.Pin(p.Platform) != p {
			t.Fatal("containerd manifest", err)
		}
		if _, err = ReadArchive(archive, Sum(nil), p.Platform); err == nil {
			t.Fatal("foreign descriptor")
		}
		got, err := ReadArchive(archive, p.ID, p.Platform)
		if err != nil || got.Pin(p.Platform) != p || got.Verify(p) != nil {
			t.Fatal("round trip", err)
		}
		for _, wrong := range []Pin{{p.Manifest, p.ID, p.Platform}, {p.ID, p.Manifest, "linux/arm64"}, {p.ID, "candidate", p.Platform}} {
			if _, err := img.Archive(wrong); err == nil {
				t.Fatal("invalid binding")
			}
		}
		for _, data := range [][]byte{img.Layers[0], img.Manifest, img.Config} {
			data[0] ^= 1
			if img.Verify(p) == nil {
				t.Fatal("corrupt image")
			}
			data[0] ^= 1
		}
		img.Layers[0] = []byte("substitute layer")
		m, _ := ParseManifest(img.Manifest, p.Manifest)
		m.Layers[0] = Describe(Raw, img.Layers[0])
		img.Manifest, _ = json.Marshal(m)
		if img.Verify(img.Pin(p.Platform)) == nil {
			t.Fatal("unchecked diff ID")
		}
	}
}

func TestForeignLayerAndUnsafeArchive(t *testing.T) {
	img := sample(false)
	p := img.Pin("linux/amd64")
	m, _ := ParseManifest(img.Manifest, p.Manifest)
	m.Layers[0].URLs = []string{"https://elsewhere.invalid"}
	img.Manifest, _ = json.Marshal(m)
	if img.Verify(img.Pin(p.Platform)) == nil {
		t.Fatal("external URL")
	}
	for _, name := range []string{"a", "../outside", "/absolute", "a/../alias"} {
		var buf bytes.Buffer
		w := tar.NewWriter(&buf)
		entry, _ := json.Marshal([]row{{Config: "config", Layers: []string{"a"}}})
		for k, part := range []string{"manifest.json", "config", "a", name} {
			if err := WriteFile(w, part, [][]byte{entry, img.Config, img.Layers[0], img.Layers[0]}[k], 0600); err != nil {
				t.Fatal(err)
			}
		}
		w.Close()
		if _, err := ReadArchive(buf.Bytes(), p.ID, p.Platform); err == nil {
			t.Fatal(name)
		}
	}
}
