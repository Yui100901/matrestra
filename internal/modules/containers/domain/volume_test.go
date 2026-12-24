package domain

import (
	"archive/tar"
	"bytes"
	"strings"
	"testing"
)

func TestVolumeRejectsAmbiguousEntries(t *testing.T) {
	for _, v := range []struct {
		name string
		typ  byte
	}{
		{"payload/../file", tar.TypeReg}, {"/outside", tar.TypeReg}, {"payload/link", tar.TypeSymlink},
		{"payload/device", tar.TypeBlock}, {"payload/alias", tar.TypeLink}, {"payload/file", tar.TypeReg},
		{"payload/missing/file", tar.TypeReg}, {"payload/file/child", tar.TypeReg}, {"payload/a\\b", tar.TypeReg},
	} {
		var buf bytes.Buffer
		w := tar.NewWriter(&buf)
		for _, h := range []*tar.Header{{Name: "payload/", Typeflag: tar.TypeDir}, {Name: "payload/file", Typeflag: tar.TypeReg}, {Name: v.name, Typeflag: v.typ}} {
			if err := w.WriteHeader(h); err != nil {
				t.Fatal(err)
			}
		}
		w.Close()
		if _, err := ReadVolume(buf.Bytes()); err == nil {
			t.Fatal(v.name)
		}
	}
}

func TestPackageBindsImageRuntimeAndVolume(t *testing.T) {
	img := sample(true)
	tree := Tree{{Path: ".", Directory: true, Mode: 0755}, {Path: "file", Mode: 0600, Data: []byte("captured")}}
	pkg := Bundle{Version: 1, Source: "src", Container: strings.Repeat("a", 64), Image: img, Pin: img.Pin("linux/amd64"),
		Runtime: Runtime{Entrypoint: []string{"/app"}, Healthcheck: &Healthcheck{Test: []string{"CMD", "/app", "health"}}},
		Volumes: []Volume{{Mount: Mount{"demo", "/data", true}, Tree: tree, Digest: tree.Digest()}}}
	data, err := pkg.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(data, Sum(data)); err != nil {
		t.Fatal(err)
	}
	extra := append(bytes.Clone(data), ' ')
	if _, err := Decode(extra, Sum(extra)); err == nil {
		t.Fatal("noncanonical")
	}
	for _, mutate := range []func(*Bundle){
		func(b *Bundle) { b.Image.Config[0] ^= 1 },
		func(b *Bundle) { b.Runtime.Healthcheck = nil },
		func(b *Bundle) { b.Runtime.Labels = map[string]string{"io.matrestra.operation": "forged"} },
		func(b *Bundle) { b.Volumes[0].Tree[1].Data[0] ^= 1 },
		func(b *Bundle) { b.Volumes[0].Tree[1].UID++ },
		func(b *Bundle) { b.Volumes[0].Tree[1].Mode = 04755 },
		func(b *Bundle) { b.Volumes[0].Mount.Destination = "/proc/1" },
		func(b *Bundle) { b.Volumes = append(b.Volumes, b.Volumes[0]) },
	} {
		b, _ := Decode(data, Sum(data))
		mutate(&b)
		if _, err := b.Encode(); err == nil {
			t.Fatal("accepted invalid package")
		}
	}
}
