//go:build unix

package media

import (
	"os"
	"syscall"
)

// chownLike gives f the owner and group of st, as far as the process may (best effort).
func chownLike(f *os.File, st os.FileInfo) {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		_ = f.Chown(int(s.Uid), int(s.Gid))
	}
}
