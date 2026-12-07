//go:build windows

package crispasr

import "golang.org/x/sys/windows"

func openLibrary(path string) (uintptr, error) {
	// LOAD_WITH_ALTERED_SEARCH_PATH resolves the DLL's own dependencies from
	// the directory the DLL lives in (the app ships them side by side).
	handle, err := windows.LoadLibraryEx(path, 0, windows.LOAD_WITH_ALTERED_SEARCH_PATH)
	if err != nil {
		return 0, err
	}
	return uintptr(handle), nil
}

func symbol(handle uintptr, name string) (uintptr, error) {
	proc, err := windows.GetProcAddress(windows.Handle(handle), name)
	return uintptr(proc), err
}
