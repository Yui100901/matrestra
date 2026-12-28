package executor

import (
	"bytes"
	"crypto/rand"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
	"github.com/Yui100901/matrestra/internal/modules/ops/wire"
	"github.com/Yui100901/matrestra/internal/platform/target"
	"golang.org/x/sys/unix"
)

func savePrior(dir target.Dir, name string, body []byte) error {
	path := backupName(name)
	// Never overwrite an unrelated object, even at a reserved name.
	prior, err := dir.ReadFile(path, target.LogLimit+512)
	if err == nil && !bytes.HasPrefix(prior, []byte(backupHeader+"\n")) {
		return target.ErrUnsafe
	}
	if err != nil && !errors.Is(err, unix.ENOENT) {
		return err
	}
	tmp := ".matrestra-" + rand.Text()
	err = dir.Write(tmp, bytes.NewReader(body), int64(len(body)), false, true)
	if errors.Is(err, unix.EEXIST) {
		return err
	}
	defer unix.Unlinkat(dir.FD(), tmp, 0)
	if err != nil {
		return err
	}
	if err = unix.Renameat(dir.FD(), tmp, dir.FD(), path); err != nil {
		return err
	}
	return dir.Sync()
}

func readFile(dir target.Dir, name string) (string, []byte, error) {
	content, err := dir.ReadFile(name, target.LogLimit)
	if errors.Is(err, unix.ENOENT) {
		return "missing", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	return digest(content), content, nil
}

func files(req wire.Request, result *api.OpsResult) error {
	parts := strings.Split(req.Path, "/")
	name := parts[len(parts)-1]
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
	before, content, err := readFile(dir, name)
	if err != nil {
		return err
	}
	if req.Kind == "command" {
		// Keep our parent-directory lock through the reviewed command. Other
		// Matrestra writers must not replace the file between check and use.
		result.Before = before
		if req.ReloadPath == "" || req.Expected != before {
			result.Status, result.Exit = "blocked", -1
			return nil
		}
		return command(req, result)
	}
	result.Before, result.After = before, before
	if req.Kind == "read" {
		if before == "missing" {
			return target.ErrUnsafe
		}
		result.Changed = req.Baseline != "" && req.Baseline != before
		if !req.Check {
			if !utf8.Valid(content) {
				return target.ErrUnsafe
			}
			result.Output = string(content)
		}
		return nil
	}
	// A comparison may already pin each target to a distinct observed
	// version. Reject drift even during preflight, before issuing approval.
	if (!req.Check || req.Expected != "") && req.Expected != before || req.Baseline != "" && req.Baseline != before {
		result.Status, result.Exit = "blocked", -1
		return nil
	}
	next := req.ContentDigest
	if req.RestoreRun != "" {
		if req.Content != "" || req.BackupRun != "" || !constraints.ID.MatchString(req.RestoreRun) || req.RestoreDigest == "" || before == "missing" || req.Baseline != before {
			result.Status, result.Exit = "blocked", -1
			return nil
		}
		body, err := dir.ReadFile(backupName(name), target.LogLimit+512)
		original, ok := previous(body, req.RestoreRun, req.RestoreDigest, before)
		if err != nil || !ok || len(original) > target.LogLimit {
			result.Status, result.Exit = "blocked", -1
			return nil
		}
		req.Content = string(original)
		next = req.RestoreDigest
	} else if req.RestoreDigest != "" || req.BackupRun != "" && !constraints.ID.MatchString(req.BackupRun) {
		return target.ErrUnsafe
	}
	result.Changed = before != next
	if req.Check {
		return unix.Faccessat(dir.FD(), ".", unix.W_OK, 0)
	}
	if !result.Changed {
		return nil
	}

	if next == "missing" {
		// This operation can only undo an earlier creation, never a generic
		// delete. Move aside without replacing another file, then check the
		// displaced bytes before removing anything.
		tmp := ".matrestra-" + rand.Text()
		if err := unix.Renameat2(dir.FD(), name, dir.FD(), tmp, unix.RENAME_NOREPLACE); err != nil {
			return err
		}
		displaced, _, err := readFile(dir, tmp)
		if err != nil || displaced != before {
			if err := unix.Renameat2(dir.FD(), tmp, dir.FD(), name, unix.RENAME_NOREPLACE); err != nil {
				return err
			}
			result.Status, result.Exit = "blocked", -1
			return nil
		}
		if err := unix.Unlinkat(dir.FD(), tmp, 0); err != nil {
			return err
		}
		result.After = "missing"
		return dir.Sync()
	}

	// Stage under the same locked parent. Re-read the approved revision just
	// before publication and verify the installed bytes before acknowledging.
	tmp := ".matrestra-" + rand.Text()
	err = dir.Write(tmp, strings.NewReader(req.Content), int64(len(req.Content)), false, true)
	if errors.Is(err, unix.EEXIST) {
		return err
	}
	removeTemp := true
	defer func() {
		if removeTemp {
			_ = unix.Unlinkat(dir.FD(), tmp, 0)
		}
	}()
	if err != nil {
		return err
	}
	latest, _, err := readFile(dir, name)
	if err != nil {
		return err
	}
	if latest != before {
		result.Status, result.Exit = "blocked", -1
		return nil
	}
	if req.BackupRun != "" {
		if err := savePrior(dir, name, encodePrior(req.BackupRun, before, next, content)); err != nil {
			return err
		}
		result.Backup = true
	}
	if before == "missing" {
		if err = unix.Renameat2(dir.FD(), tmp, dir.FD(), name, unix.RENAME_NOREPLACE); err != nil {
			return err
		}
	} else {
		if err = unix.Renameat2(dir.FD(), tmp, dir.FD(), name, unix.RENAME_EXCHANGE); err != nil {
			return err
		}
		// After exchanging, tmp belongs to the previous writer until verified.
		// Keep those bytes if rollback races with a further external edit.
		removeTemp = false
		displaced, _, e := readFile(dir, tmp)
		if e != nil || displaced != before {
			current, _, e := readFile(dir, name)
			if e != nil || current != next {
				return target.ErrUnsafe
			}
			if err = unix.Renameat2(dir.FD(), tmp, dir.FD(), name, unix.RENAME_EXCHANGE); err != nil {
				return err
			}
			reverted, _, e := readFile(dir, tmp)
			if e != nil || reverted != next {
				return target.ErrUnsafe
			}
			removeTemp = true
			result.Status, result.Exit = "blocked", -1
			return nil
		}
		removeTemp = true
	}
	if err = dir.Sync(); err != nil {
		return err
	}
	result.After, _, err = readFile(dir, name)
	if err != nil {
		return err
	}
	if result.After != next {
		return target.ErrUnsafe
	}
	return nil
}
