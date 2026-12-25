package host

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

const initialRootFile = "initial-root-password.txt"

// InstallRoot is an offline operation. Open holds the instance lock and
// verifies the master key before any credentials are created.
func InstallRoot(ctx context.Context, c config.Config, out io.Writer) error {
	db, err := Open(ctx, c)
	if err != nil {
		return err
	}
	defer db.Close()
	accounts, err := app.New(work.New(db), installed())
	if err != nil {
		return err
	}
	return provisionRoot(ctx, accounts, c.Data, true, out)
}

func provisionRoot(ctx context.Context, accounts *app.Service, dir string, explicit bool, out io.Writer) error {
	password, supplied := os.LookupEnv("MATRESTRA_ROOT_PASSWORD")
	if !supplied {
		password, supplied = os.LookupEnv("ADMIN_PASSWORD")
	}
	// Neither value should be inherited by workers or child processes.
	if errors.Join(os.Unsetenv("MATRESTRA_ROOT_PASSWORD"), os.Unsetenv("ADMIN_PASSWORD")) != nil {
		return errors.New("could not clear installation environment")
	}
	pending, err := accounts.RootPending(ctx, explicit)
	if err != nil {
		return errors.New("root installation unavailable, check recovery state")
	}
	if !pending {
		if explicit {
			return errors.New("root already installed or setup-code pending, no password changed")
		}
		return nil
	}
	// HTML password fields strip line breaks. Reject an unusable injected
	// value instead of silently changing the password or locking out root.
	if strings.ContainsAny(password, "\r\n") {
		return errors.New("initial root password must be a single line")
	}
	if !supplied {
		password = rand.Text()
		// Publish a non-overwriting, private file before committing. It is
		// outside files/ so snapshots never include the initial secret.
		path := filepath.Join(dir, initialRootFile)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return errors.New("cannot create initial-root-password.txt in data directory, check permissions and existing files")
		}
		info, statErr := f.Stat()
		installed := false
		defer func() {
			if !installed && info != nil {
				if current, err := os.Lstat(path); err == nil && os.SameFile(info, current) {
					_ = os.Remove(path)
				}
			}
		}()
		_, writeErr := f.WriteString(password + "\n")
		if errors.Join(statErr, writeErr, f.Sync(), f.Close()) != nil {
			return errors.New("cannot save initial root password")
		}
		err = accounts.InstallRoot(ctx, password, explicit)
		installed = err == nil
		if installed {
			fmt.Fprintln(out, "root installed, retrieve initial-root-password.txt from the data directory and remove it after changing the password")
		}
		return rootError(err)
	}
	if err := accounts.InstallRoot(ctx, password, explicit); err != nil {
		return rootError(err)
	}
	fmt.Fprintln(out, "root installed with the supplied initial password")
	return nil
}

func rootError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, app.ErrInvalid):
		return errors.New("invalid initial root password, require at least 12 non-padding characters and at most 256 UTF-8 bytes")
	case errors.Is(err, app.ErrConflict):
		return errors.New("root installation cancelled, existing root handle or installation role name in a space")
	default:
		return errors.New("root installation failed, check initialization and recovery state")
	}
}
