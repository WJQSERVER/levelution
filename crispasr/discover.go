package crispasr

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// LibraryName is the shared library's file name on this platform.
func LibraryName() string {
	if runtime.GOOS == "windows" {
		return "crispasr.dll"
	}
	return "libcrispasr.so"
}

// CandidatePaths lists where the library may live, most specific first.
func CandidatePaths() []string {
	var out []string
	if p := os.Getenv("CRISPASR_LIB"); p != "" {
		out = append(out, p)
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		name := LibraryName()
		out = append(out,
			filepath.Join(dir, name),
			filepath.Join(dir, "lib", name),
			filepath.Join(dir, "resources", name),
			filepath.Join(dir, "resources", "lib", name),
		)
	}
	// Development layout: `go run` from the project root.
	name := LibraryName()
	out = append(out,
		filepath.Join("resources", name),
		filepath.Join("resources", "lib", name),
	)
	// The system loader's own search path.
	out = append(out, LibraryName())
	return out
}

// LoadDefault opens the first candidate path that loads.
func LoadDefault() (*Lib, string, error) {
	var errs []string
	for _, p := range CandidatePaths() {
		lib, err := Load(p)
		if err == nil {
			return lib, p, nil
		}
		errs = append(errs, err.Error())
	}
	return nil, "", fmt.Errorf("libcrispasr not found (%s)", strings.Join(errs, "; "))
}
