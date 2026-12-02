package abi

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
)

// NormalizeSHA256 validates and normalizes a 64-character hex SHA-256 digest.
func NormalizeSHA256(digest string) (string, error) {
	s := strings.TrimSpace(strings.ToLower(digest))
	if len(s) != 64 {
		return "", fmt.Errorf("%w: expected 64 hex characters, got %d", ErrChecksumMismatch, len(s))
	}
	if _, err := hex.DecodeString(s); err != nil {
		return "", fmt.Errorf("%w: invalid hex digest: %v", ErrChecksumMismatch, err)
	}
	return s, nil
}

// HashFile computes the lowercase hex SHA-256 digest of a regular file.
func HashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%w: %q is not a regular file", ErrUnsafeLibraryPath, path)
	}

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ChecksumsEqual compares two normalized lowercase hex SHA-256 digests in constant time.
func ChecksumsEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// Load validates path safety, verifies the SHA-256 digest before dlopen, binds
// all required HiGHS C symbols all-or-nothing, and verifies the library version
// and HighsInt ABI width.
//
// Loaded libraries are intentionally never unloaded (no dlclose/FreeLibrary)
// and remain mapped for the process lifetime.
func Load(path, wantSHA256 string) (*API, string, error) {
	if !IsPlatformAccepted(runtime.GOOS, runtime.GOARCH) {
		return nil, "", fmt.Errorf("%w: %s/%s has not passed native acceptance", ErrUnsupportedPlatform, runtime.GOOS, runtime.GOARCH)
	}

	want, err := NormalizeSHA256(wantSHA256)
	if err != nil {
		return nil, "", err
	}

	resolved, err := ValidateLibraryPath(path)
	if err != nil {
		return nil, "", err
	}

	got, err := HashFile(resolved)
	if err != nil {
		return nil, "", fmt.Errorf("%w: hash %q: %v", ErrUnsafeLibraryPath, resolved, err)
	}
	if !ChecksumsEqual(got, want) {
		return nil, "", fmt.Errorf("%w: %q has sha256 %s, want %s", ErrChecksumMismatch, resolved, got, want)
	}

	handle, err := openLibrary(resolved)
	if err != nil {
		return nil, "", err
	}

	api := &API{}
	if err := api.bindAll(handle); err != nil {
		return nil, "", err
	}

	if err := verifyLoadedABI(api); err != nil {
		return nil, "", err
	}
	return api, resolved, nil
}

func verifyLoadedABI(api *API) error {
	verStr := GoString(api.Version())
	major := api.VersionMajor()
	minor := api.VersionMinor()
	patch := api.VersionPatch()

	if verStr != PinnedVersion || major != PinnedMajor || minor != PinnedMinor || patch != PinnedPatch {
		return fmt.Errorf(
			"%w: loaded libhighs %q (%d.%d.%d), want %q (%d.%d.%d)",
			ErrVersionMismatch,
			verStr, major, minor, patch,
			PinnedVersion, PinnedMajor, PinnedMinor, PinnedPatch,
		)
	}

	h := api.Create()
	if h == 0 {
		return fmt.Errorf("%w: Highs_create returned NULL during ABI verification", ErrLibraryOpen)
	}
	sizeofInt := api.GetSizeofHighsInt(h)
	api.Destroy(h)

	if sizeofInt != ExpectedSizeofHighsInt {
		return fmt.Errorf(
			"%w: loaded libhighs sizeof(HighsInt)=%d, want %d",
			ErrVersionMismatch,
			sizeofInt,
			ExpectedSizeofHighsInt,
		)
	}
	return nil
}
