package executor

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/wire"
	"github.com/Yui100901/matrestra/internal/platform/target"
)

const platform = "linux/" + runtime.GOARCH

func header(r *bufio.Reader, v any) error {
	raw, err := r.ReadBytes('\n')
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err = d.Decode(v); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return target.ErrUnsafe
	}
	return nil
}

func Build(input io.Reader, output io.Writer) error {
	in := bufio.NewReader(input)
	var r wire.Build
	if err := header(in, &r); err != nil {
		return err
	}
	filter, err := domain.WorkspacePaths(r.Products, r.ExcludePaths)
	if err != nil || r.SourceWorkspace && r.WorkspaceDigest == "" || !r.SourceWorkspace && len(r.SourceExcludes) > 0 {
		return target.ErrUnsafe
	}
	if r.Timeout < 1 || r.Timeout > 1800 || len(r.Secret) != 0 && len(r.Products) != 0 {
		return target.ErrUnsafe
	}
	reject := func(failure string) error {
		// Drain rejected uploads before replying so a broken pipe cannot mask a
		// definite pre-execution failure as a missing receipt.
		if _, e := io.Copy(io.Discard, in); e != nil {
			return e
		}
		return json.NewEncoder(output).Encode(wire.Reply{Status: "failed", Exit: -1, Failure: failure})
	}
	fail := func(err error) error { return reject(sourceFailure(err)) }
	base, cleanup, err := buildWorkspace(r)
	if err != nil {
		if full(err) {
			return fail(err)
		}
		return reject("workspace_unavailable")
	}
	defer cleanup()
	d, err := target.Root(base)
	if err != nil {
		return fail(err)
	}
	defer d.Close()
	if r.WorkspaceDigest != "" {
		if r.ArchiveSize != 0 || r.ArchiveDigest != "" || len(r.Pins) != 0 {
			return fail(target.ErrUnsafe)
		}
		var source domain.WorkspaceFilter
		if r.SourceWorkspace {
			source, err = domain.NewWorkspaceFilter(r.SourceExcludes)
			if err != nil {
				return fail(err)
			}
		}
		if err = restoreWorkspace(d, in, r.WorkspaceDigest, source); err != nil {
			if errors.Is(err, domain.ErrWorkspaceExcluded) {
				return reject("workspace_excluded")
			}
			return fail(err)
		}
	}
	work, err := d.Walk([]string{"work"}, r.WorkspaceDigest == "")
	if err != nil {
		return fail(err)
	}
	defer work.Close()
	if r.WorkspaceDigest == "" {
		if err = checkout(work, in, r.ArchiveSize, r.ArchiveDigest); err != nil {
			return fail(err)
		}
	}
	reply := execute(r, base, seal)
	if reply.Status != "success" || len(r.Secret) > 0 {
		return json.NewEncoder(output).Encode(reply)
	}
	// A later invalid product must not publish the earlier ones. Capture to
	// one anonymous file, then stream all of it after a complete success header.
	var archive *os.File
	if len(r.Products) > 0 {
		archive, err = os.CreateTemp(base, "capture-")
		if err == nil {
			defer archive.Close()
			err = os.Remove(archive.Name())
		}
	}
	if err == nil {
		err = capture(d, work, r, archive, &reply, filter)
	}
	if err != nil {
		reply.Status, reply.Failure, reply.Output = "failed", "product_capture", ""
		if full(err) {
			reply.Failure = "product_full"
		}
	} else {
		reply.Platform, reply.ProductCount = platform, len(r.Products)
	}
	if err = json.NewEncoder(output).Encode(reply); err != nil {
		return err
	}
	if reply.ProductCount != 0 {
		_, err = io.Copy(output, archive)
	}
	return err
}

func capture(base, root target.Dir, r wire.Build, archive *os.File, reply *wire.Reply, filter domain.WorkspaceFilter) error {
	// Private dotenv values may be printed or transformed by any command.
	// Suppress both output channels but retain all declared artifact streams.
	if !r.PrivateEnvironment {
		value, err := base.ReadFile("value", 4097)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if !utf8.Valid(value) {
			return target.ErrUnsafe
		}
		reply.Output = strings.TrimSuffix(string(value), "\n")
	}
	if archive == nil {
		return nil
	}
	out := bufio.NewWriterSize(archive, 128<<10)
	for i, p := range r.Products {
		reply.FailedProduct = i + 1
		// The workspace is the work child, never the parent containing
		// parameters, captures or the executor's other control files.
		at, path := root, p.Path
		if filter != nil {
			at, path = base, "work"
		}
		m, err := scanFiltered(at, path, p.Kind, out, filter)
		if err != nil {
			return err
		}
		digest, err := hex.DecodeString(m.Digest)
		if err != nil {
			return err
		}
		if err = domain.End(out); err != nil {
			return err
		}
		if _, err = out.Write(digest); err != nil {
			return err
		}
	}
	if err := out.Flush(); err != nil {
		return err
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return err
	}
	reply.FailedProduct = 0
	return nil
}
