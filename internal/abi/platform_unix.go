//go:build darwin || linux

package abi

import (
	"fmt"

	"github.com/ebitengine/purego"
)

func openLibrary(path string) (uintptr, error) {
	handle, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrLibraryOpen, err)
	}
	return handle, nil
}

func lookupSymbol(handle uintptr, name string) (uintptr, error) {
	sym, err := purego.Dlsym(handle, name)
	if err != nil {
		return 0, fmt.Errorf("%w: %s: %v", ErrMissingSymbol, name, err)
	}
	if sym == 0 {
		return 0, fmt.Errorf("%w: %s resolved to nil address", ErrMissingSymbol, name)
	}
	return sym, nil
}

func registerFunc(fptr any, sym uintptr) {
	purego.RegisterFunc(fptr, sym)
}
