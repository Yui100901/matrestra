package gitstore

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
)

func TestSourceCapacity(t *testing.T) {
	reject := func(files []File, code string, used int64) {
		t.Helper()
		data, err := Archive(files)
		var limit *CapacityError
		if data != nil || !errors.Is(err, ErrSource) || !errors.As(err, &limit) {
			t.Fatal("missing diagnostic", len(data), err)
		}
		c := limit.Check
		if !c.Blocked || c.Code != code || c.AtLeast || c.Used == nil || *c.Used != used {
			t.Fatal(c)
		}
	}
	// One regular short name has a 512-byte header and a 1,024-byte
	// trailer. One more byte forces the payload into another 512-byte block.
	file := File{"src/v", 0644, make([]byte, MaxContent-1536)}
	if data, err := Archive([]File{file}); err != nil || len(data) != MaxContent {
		t.Fatal("inclusive archive boundary", len(data), err)
	}
	file.Data = append(file.Data, 'x')
	reject([]File{file}, "source_bytes", MaxContent+512)
	files := make([]File, domain.MaxSourceFiles+1)
	for i := range files {
		files[i] = File{fmt.Sprintf("unit%d/f%d", i%2, i), 0644, nil}
	}
	if _, err := Archive(files[:domain.MaxSourceFiles]); err != nil {
		t.Fatal("inclusive file count", err)
	}
	reject(files, "source_files", 4097)
}
