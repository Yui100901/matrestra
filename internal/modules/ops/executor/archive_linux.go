package executor

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
	"github.com/Yui100901/matrestra/internal/modules/ops/wire"
	"github.com/Yui100901/matrestra/internal/platform/target"
	"golang.org/x/sys/unix"
)

var archiveName = regexp.MustCompile("^image-[A-Z2-7]{26}[.]tar$")

// Archive writes a private, generated name under an existing managed directory.
// Never unpack an archive, traverse links, create parents or replace a file.
func Archive(input io.Reader, output io.Writer) error {
	r := bufio.NewReaderSize(input, 2048)
	header, err := r.ReadSlice('\n')
	var req wire.Archive
	if err != nil || json.Unmarshal(header, &req) != nil || !constraints.ValidRoot(req.Root) || !constraints.Relative(req.Path) || req.Bytes <= 0 || len(req.Digest) != 71 || !strings.HasPrefix(req.Digest, "sha256:") {
		return target.ErrUnsafe
	}
	parts := strings.Split(req.Path, "/")
	name := parts[len(parts)-1]
	if !archiveName.MatchString(name) {
		return target.ErrUnsafe
	}
	root, err := target.Root(req.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	dir, err := root.Walk(parts[:len(parts)-1], false)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err = unix.Flock(dir.FD(), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return err
	}
	if _, err = dir.StatAt(name); !errors.Is(err, unix.ENOENT) {
		return target.ErrUnsafe
	}
	tmp := ".matrestra-" + rand.Text()
	h := sha256.New()
	err = dir.Write(tmp, io.TeeReader(r, h), req.Bytes, false, true)
	if errors.Is(err, unix.EEXIST) {
		return err
	}
	defer unix.Unlinkat(dir.FD(), tmp, 0)
	if err != nil {
		return err
	}
	if marker, err := r.ReadByte(); err != nil || marker != 1 {
		return target.ErrUnsafe
	}
	if _, err = r.ReadByte(); err != io.EOF || "sha256:"+hex.EncodeToString(h.Sum(nil)) != req.Digest {
		return target.ErrUnsafe
	}
	if err = unix.Renameat2(dir.FD(), tmp, dir.FD(), name, unix.RENAME_NOREPLACE); err != nil {
		return err
	}
	if err = dir.Sync(); err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(req)
}
