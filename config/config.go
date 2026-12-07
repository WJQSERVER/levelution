// Package config finds where Levelution keeps its settings and presets, and
// reads and writes them as JSON.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Dir is where settings and presets live:
//
//  1. LEVELUTION_CONFIG_DIR, when set;
//  2. for a portable install - a "portable" marker file or an existing
//     "config" directory next to the executable - a config directory beside
//     the app, so a clean archive install stays inside its folder;
//  3. otherwise the user's config directory, <user config>/levelution.
func Dir() string {
	return resolve(os.Getenv("LEVELUTION_CONFIG_DIR"), executableDir(), userConfigDir())
}

func resolve(env, exeDir, userDir string) string {
	if env != "" {
		return env
	}
	if exeDir != "" {
		if _, err := os.Stat(filepath.Join(exeDir, "portable")); err == nil {
			return filepath.Join(exeDir, "config")
		}
		if fi, err := os.Stat(filepath.Join(exeDir, "config")); err == nil && fi.IsDir() {
			return filepath.Join(exeDir, "config")
		}
	}
	if userDir != "" {
		return filepath.Join(userDir, "levelution")
	}
	return "."
}

func executableDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(exe)
}

func userConfigDir() string {
	d, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return d
}

// Path joins names under Dir.
func Path(elem ...string) string {
	return filepath.Join(append([]string{Dir()}, elem...)...)
}

// PresetDir is where export presets live.
func PresetDir() string { return Path("presets") }

// LoadJSON reads name under Dir into v. ok is false when the file is absent.
func LoadJSON(name string, v any) (ok bool, err error) {
	data, err := os.ReadFile(Path(name))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return false, err
	}
	return true, nil
}

// SaveJSON writes v as name under Dir, making parent directories.
func SaveJSON(name string, v any) error {
	path := Path(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
