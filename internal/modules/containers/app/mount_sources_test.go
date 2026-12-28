package app

import (
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
)

func TestMountSharedLayersOnce(t *testing.T) {
	data := engine.MountCatalog{Images: []engine.MountImage{
		{ID: "A", Size: 90, Referenced: true, Layers: []string{"/a", "/common", "/base"}},
		{ID: "B", Size: 120, Layers: []string{"/b", "/common", "/base"}},
		{ID: "C", Size: 40, Layers: []string{"/base"}},
		{ID: "D", Size: 400},
	}, Volumes: []engine.MountVolume{{Name: "external"}}}
	out := mountSources(data)
	if len(out.Objects) != 7 || out.Objects[2].Item.State != "shared" || out.Objects[3].Item.State != "unverified" ||
		out.Objects[4].Item.State != "unverified" || !slices.Equal(out.Objects[5].Item.SharedBy, []string{"A", "B"}) ||
		!out.Objects[6].Item.Referenced || !slices.Equal(out.Objects[6].Item.SharedBy, []string{"A", "B", "C"}) {
		t.Fatal(out)
	}
	var paths []string
	for _, obj := range out.Objects {
		if obj.Item.Bytes != nil {
			t.Fatal("logical bytes used as observed bytes")
		}
		paths = append(paths, obj.Paths...)
	}
	slices.Sort(paths)
	if !slices.Equal(paths, []string{"/a", "/b", "/base", "/common"}) {
		t.Fatal(paths)
	}
}
