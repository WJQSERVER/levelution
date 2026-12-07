package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolve(t *testing.T) {
	cases := []struct {
		name    string
		env     string
		exeDir  string
		userDir string
		want    string
	}{
		{"env wins", "/custom", "/app", "/home/u/.config", "/custom"},
		{"user config", "", "/app", "/home/u/.config", filepath.Join("/home/u/.config", "levelution")},
		{"no user dir", "", "/app", "", "."},
		{"no exe", "", "", "/home/u/.config", filepath.Join("/home/u/.config", "levelution")},
	}
	for _, c := range cases {
		if got := resolve(c.env, c.exeDir, c.userDir); got != c.want {
			t.Errorf("%s: resolve = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPortableBase(t *testing.T) {
	dir := t.TempDir()
	if _, ok := portableBase(dir); ok {
		t.Error("a plain directory is portable")
	}
	if err := os.WriteFile(filepath.Join(dir, "portable"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, ok := portableBase(dir); !ok || got != dir {
		t.Errorf("portableBase = %q, %v", got, ok)
	}
}

func TestPortableBaseReadOnly(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "portable"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	// Windows does not make a directory unwritable this way.
	if f, err := os.CreateTemp(dir, "probe"); err == nil {
		f.Close()
		os.Remove(f.Name())
		t.Skip("this platform does not enforce directory permissions")
	}
	if _, ok := portableBase(dir); ok {
		t.Error("a read-only directory was taken for a portable install")
	}
}

func TestResolvePortable(t *testing.T) {
	dir := t.TempDir()
	// An existing config directory makes the install portable.
	if err := os.MkdirAll(filepath.Join(dir, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := resolve("", dir, "/home/u/.config"); got != filepath.Join(dir, "config") {
		t.Errorf("portable with config dir = %q", got)
	}
}

func TestResolvePortableMarker(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "portable"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resolve("", dir, "/home/u/.config"); got != filepath.Join(dir, "config") {
		t.Errorf("portable with marker = %q", got)
	}
}

func TestJSONRoundTrip(t *testing.T) {
	t.Setenv("LEVELUTION_CONFIG_DIR", t.TempDir())
	type settings struct {
		A string `json:"a"`
		B int    `json:"b"`
	}
	if ok, err := LoadJSON("settings.json", &settings{}); ok || err != nil {
		t.Fatalf("missing file: ok=%v err=%v", ok, err)
	}
	in := settings{A: "x", B: 2}
	if err := SaveJSON("settings.json", in); err != nil {
		t.Fatal(err)
	}
	var out settings
	if ok, err := LoadJSON("settings.json", &out); !ok || err != nil {
		t.Fatalf("load: ok=%v err=%v", ok, err)
	}
	if out != in {
		t.Errorf("round trip = %+v, want %+v", out, in)
	}
}
