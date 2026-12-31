//go:build !windows

package nodeagent

import (
	"os"
	"syscall"
)

func protected(_ string, fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Uid == uint32(os.Geteuid()) && fi.Mode().Perm()&0077 == 0
}
