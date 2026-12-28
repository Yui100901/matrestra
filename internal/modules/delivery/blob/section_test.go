package blob

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestReadSectionAtChunkBoundary(t *testing.T) {
	db, dir, _ := storage(t)
	k := Key{Space: "space", ID: "source"}
	data := bytes.Repeat([]byte("A"), chunkSize*2+31)
	copy(data[chunkSize-3:], []byte("left to right"))
	ref := put(t, db, k, data)
	for _, descriptor := range [][]byte{data, ref} {
		for _, pair := range [][2]int64{{0, 21}, {chunkSize - 3, 15}, {chunkSize, chunkSize}, {2 * chunkSize, 31}} {
			got, err := k.ReadSection(t.Context(), db, descriptor, pair[0], pair[1])
			if err != nil || !bytes.Equal(got, data[pair[0]:pair[0]+pair[1]]) {
				t.Fatal("section", err)
			}
		}
		for _, pair := range [][2]int64{{-1, 10}, {0, -1}, {0, 0}, {0, chunkSize + 1}, {1, math.MaxInt64}, {math.MaxInt64, 2}, {2 * chunkSize, 32}} {
			if _, err := k.ReadSection(t.Context(), db, descriptor, pair[0], pair[1]); err == nil {
				t.Fatal("accepted invalid bounds")
			}
		}
	}
	name := filepath.Join(dir, "live", "files", directory, k.name())
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	raw[chunkSize+100] ^= 1
	if err = os.WriteFile(name, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = k.ReadSection(t.Context(), db, ref, chunkSize-3, 13); err == nil {
		t.Fatal("accepted damaged second chunk")
	}
}
