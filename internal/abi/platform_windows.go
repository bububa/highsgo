//go:build windows

package abi

import (
	"fmt"
	"syscall"

	"github.com/ebitengine/purego"
)

func openLibrary(path string) (uintptr, error) {
	handle, err := syscall.LoadLibrary(path)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrLibraryOpen, err)
	}
	return uintptr(handle), nil
}

func lookupSymbol(handle uintptr, name string) (uintptr, error) {
	sym, err := syscall.GetProcAddress(syscall.Handle(handle), name)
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
