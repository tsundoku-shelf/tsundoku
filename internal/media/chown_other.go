//go:build !unix

package media

import "os"

func chownLike(*os.File, os.FileInfo) {}
