// Package toolenv prepares the environment and resource limits for external tools (Calibre, MuPDF,
// 7z, unar). Those tools parse untrusted files, so they get a minimal environment (no TSUNDOKU_*
// settings, no OIDC secrets) and, where util-linux prlimit is installed, hard resource limits.
package toolenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

// Limits applied through prlimit(1). They are package-level variables so they are documented in
// one place and can be changed in tests.
var (
	// FileSizeBytes is RLIMIT_FSIZE: the largest file a tool may write (4 GiB). It stops a
	// decompression bomb from filling the disk with one file.
	FileSizeBytes int64 = 4 << 30
	// CPUSeconds is RLIMIT_CPU: CPU time (not wall-clock time) per tool run, generous enough for
	// large Calibre conversions (2 hours). Callers still bound the wall-clock time with a context.
	CPUSeconds int64 = 2 * 60 * 60
	// SmallToolAddressSpaceBytes is RLIMIT_AS for the light tools (mutool, 7z, unar): 4 GiB. Never
	// use it for Calibre: Qt WebEngine reserves far more virtual memory than it uses.
	SmallToolAddressSpaceBytes int64 = 4 << 30
)

// Env returns a minimal environment for a tool. It carries PATH, a private writable HOME (Calibre
// needs one for its config), TMPDIR, a UTF-8 locale and the offscreen Qt platform, and nothing else.
func Env() []string {
	tmp := os.TempDir()
	home := filepath.Join(tmp, "tsundoku-tools-home-"+strconv.Itoa(os.Getuid()))
	if err := os.MkdirAll(home, 0o700); err != nil {
		home = tmp
	}
	path := os.Getenv("PATH")
	if path == "" {
		path = "/usr/local/bin:/usr/bin:/bin"
	}
	return []string{
		"PATH=" + path,
		"HOME=" + home,
		"TMPDIR=" + tmp,
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
		"QT_QPA_PLATFORM=offscreen",
		"QTWEBENGINE_CHROMIUM_FLAGS=--no-sandbox", // Calibre's WebEngine cannot sandbox without user namespaces
	}
}

// Command returns the command line for running path with args, wrapped in prlimit(1) when it is
// installed. limitAS adds the address-space limit (only for light tools, never for Calibre).
func Command(path string, args []string, limitAS bool) (string, []string) {
	prlimit, err := exec.LookPath("prlimit")
	if err != nil {
		return path, args
	}
	argv := []string{
		"--fsize=" + strconv.FormatInt(FileSizeBytes, 10),
		"--cpu=" + strconv.FormatInt(CPUSeconds, 10),
	}
	if limitAS {
		argv = append(argv, "--as="+strconv.FormatInt(SmallToolAddressSpaceBytes, 10))
	}
	argv = append(argv, "--", path)
	return prlimit, append(argv, args...)
}
