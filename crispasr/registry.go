package crispasr

import "strings"

// ModelEntry is one model the registry knows.
type ModelEntry struct {
	Backend  string
	Filename string
	URL      string
	Size     string
}

// BundleArtifact is one file of a backend's default `-m auto` bundle.
type BundleArtifact struct {
	Kind     int32 // 0 primary, 1 companion, 2 extra
	Filename string
	URL      string
	Size     string
}

// Bundle is a backend's default model bundle.
type Bundle struct {
	Backend            string
	License            string
	RequiresAcceptance bool
	Artifacts          []BundleArtifact
}

const outBufSize = 8192

// DetectBackend names the backend that can open path, or "".
func (l *Lib) DetectBackend(path string) string {
	if l.DetectBackendFromGGUF == nil {
		return ""
	}
	buf := make([]byte, 256)
	n := l.DetectBackendFromGGUF(path, buf, int32(len(buf)))
	if n <= 0 {
		return ""
	}
	return string(buf[:n])
}

// DetectBackends lists every backend that can open path.
func (l *Lib) DetectBackends(path string) []string {
	if l.DetectBackendsFromGGUF == nil {
		return nil
	}
	buf := make([]byte, outBufSize)
	n := l.DetectBackendsFromGGUF(path, buf, int32(len(buf)))
	if n <= 0 {
		return nil
	}
	return strings.Split(string(buf[:n]), "\n")
}

// ModelCacheDir is the model cache directory, with an optional override.
func (l *Lib) ModelCacheDir(override string) string {
	buf := make([]byte, outBufSize)
	if l.CacheDir(override, buf, int32(len(buf))) != 0 {
		return ""
	}
	return cString(buf)
}

// Lookup finds a registry entry by backend name.
func (l *Lib) Lookup(backend string) (ModelEntry, bool) {
	if l.RegistryLookup == nil {
		return ModelEntry{}, false
	}
	fn, url, size := make([]byte, outBufSize), make([]byte, outBufSize), make([]byte, 256)
	if l.RegistryLookup(backend, fn, int32(len(fn)), url, int32(len(url)), size, int32(len(size))) != 0 {
		return ModelEntry{}, false
	}
	return ModelEntry{Backend: backend, Filename: cString(fn), URL: cString(url), Size: cString(size)}, true
}

// LookupByFilename finds a registry entry by its file name.
func (l *Lib) LookupByFilename(filename string) (ModelEntry, bool) {
	if l.RegistryLookupByFile == nil {
		return ModelEntry{}, false
	}
	fn, url, size := make([]byte, outBufSize), make([]byte, outBufSize), make([]byte, 256)
	if l.RegistryLookupByFile(filename, fn, int32(len(fn)), url, int32(len(url)), size, int32(len(size))) != 0 {
		return ModelEntry{}, false
	}
	return ModelEntry{Filename: cString(fn), URL: cString(url), Size: cString(size)}, true
}

// RegistryBackends lists the backend names in the registry.
func (l *Lib) RegistryBackends() []string {
	if l.RegistryListBackends == nil {
		return nil
	}
	buf := make([]byte, outBufSize)
	n := l.RegistryListBackends(buf, int32(len(buf)))
	if n <= 0 {
		return nil
	}
	return strings.Split(string(buf[:n]), ",")
}

// DefaultBundle reads a backend's default `-m auto` bundle.
func (l *Lib) DefaultBundle(backend string) (Bundle, bool) {
	if l.RegistryBundleInfo == nil || l.RegistryBundleItem == nil {
		return Bundle{}, false
	}
	name, license := make([]byte, 256), make([]byte, 256)
	var needsAccept int32
	n := l.RegistryBundleInfo(backend, name, int32(len(name)), license, int32(len(license)), &needsAccept)
	if n <= 0 {
		return Bundle{}, false
	}
	b := Bundle{
		Backend:            cString(name),
		License:            cString(license),
		RequiresAcceptance: needsAccept != 0,
	}
	for i := int32(0); i < n; i++ {
		var kind int32
		fn, url, size := make([]byte, outBufSize), make([]byte, outBufSize), make([]byte, 256)
		if l.RegistryBundleItem(backend, i, &kind, fn, int32(len(fn)), url, int32(len(url)), size, int32(len(size))) != 0 {
			continue
		}
		b.Artifacts = append(b.Artifacts, BundleArtifact{
			Kind: kind, Filename: cString(fn), URL: cString(url), Size: cString(size),
		})
	}
	return b, true
}

// AvailableBackends lists the backends compiled into this library.
func (l *Lib) AvailableBackends() []string {
	if l.SessionAvailable == nil {
		return nil
	}
	buf := make([]byte, 64*1024)
	n := l.SessionAvailable(buf, int32(len(buf)))
	if n <= 0 {
		return nil
	}
	return strings.Split(string(buf[:n]), ",")
}

// Caps lists a backend's capabilities.
func (l *Lib) Caps(backend string) []string {
	if l.BackendCaps == nil {
		return nil
	}
	buf := make([]byte, outBufSize)
	n := l.BackendCaps(backend, buf, int32(len(buf)))
	if n <= 0 {
		return nil
	}
	return strings.Split(string(buf[:n]), ",")
}

func cString(buf []byte) string {
	for i, b := range buf {
		if b == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}
