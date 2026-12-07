package abi

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"unsafe"
)

func TestSymbolsCoverEveryAPIField(t *testing.T) {
	var api API
	apiVal := reflect.ValueOf(&api).Elem()
	apiType := apiVal.Type()

	specs := api.symbols()
	seenFieldPtrs := make(map[uintptr]string, len(specs))
	seenNames := make(map[string]bool, len(specs))

	for _, spec := range specs {
		if spec.name == "" {
			t.Fatal("symbolSpec has empty C symbol name")
		}
		if seenNames[spec.name] {
			t.Fatalf("duplicate C symbol name in symbols(): %q", spec.name)
		}
		seenNames[spec.name] = true

		ptrVal := reflect.ValueOf(spec.fptr)
		if ptrVal.Kind() != reflect.Pointer {
			t.Fatalf("symbolSpec %q fptr is %s, want pointer to func field", spec.name, ptrVal.Kind())
		}
		if ptrVal.Elem().Kind() != reflect.Func {
			t.Fatalf("symbolSpec %q target is %s, want func", spec.name, ptrVal.Elem().Kind())
		}
		addr := ptrVal.Pointer()
		if prev, dup := seenFieldPtrs[addr]; dup {
			t.Fatalf("API field registered twice: %q and %q", prev, spec.name)
		}
		seenFieldPtrs[addr] = spec.name
	}

	for i := 0; i < apiType.NumField(); i++ {
		field := apiType.Field(i)
		if field.Type.Kind() != reflect.Func {
			t.Fatalf("API.%s has kind %s, every API field must be a func", field.Name, field.Type.Kind())
		}
		addr := apiVal.Field(i).Addr().Pointer()
		if _, ok := seenFieldPtrs[addr]; !ok {
			t.Fatalf("API.%s is missing from (*API).symbols()", field.Name)
		}
	}

	if len(specs) != apiType.NumField() {
		t.Fatalf("symbols() has %d entries, API struct has %d fields", len(specs), apiType.NumField())
	}
}

func TestConstantsAndLayout(t *testing.T) {
	if got := unsafe.Sizeof(HighsInt(0)); got != uintptr(ExpectedSizeofHighsInt) {
		t.Fatalf("sizeof(HighsInt) = %d, want %d", got, ExpectedSizeofHighsInt)
	}
	if off := unsafe.Offsetof(CallbackDataIn{}.UserInterrupt); off != 0 {
		t.Fatalf("CallbackDataIn.UserInterrupt offset = %d, want 0", off)
	}
	if StatusError != -1 || StatusOK != 0 || StatusWarning != 1 {
		t.Fatalf("unexpected Status constants: err=%d ok=%d warn=%d", StatusError, StatusOK, StatusWarning)
	}
	if ObjSenseMinimize != 1 || ObjSenseMaximize != -1 {
		t.Fatalf("unexpected ObjSense constants: min=%d max=%d", ObjSenseMinimize, ObjSenseMaximize)
	}
	if ModelStatusOptimal != 7 || ModelStatusInfeasible != 8 || ModelStatusUnbounded != 10 || ModelStatusTimeLimit != 13 || ModelStatusInterrupt != 17 {
		t.Fatalf("unexpected ModelStatus constants")
	}
	if CallbackSimplexInterrupt != 1 || CallbackIpmInterrupt != 2 || CallbackMipInterrupt != 6 || CallbackQpInterrupt != 11 || CallbackPdlpInterrupt != 12 {
		t.Fatalf("unexpected Callback interrupt constants")
	}
}

func TestManifestMetadata(t *testing.T) {
	if _, err := NormalizeSHA256(PinnedArchiveSHA256); err != nil {
		t.Fatalf("invalid PinnedArchiveSHA256: %v", err)
	}
	for key, art := range pinnedArtifacts {
		if art.ArchiveEntry == "" {
			t.Fatalf("artifact %s missing ArchiveEntry", key)
		}
		if art.LibraryFileName == "" || len(art.CandidateFileNames) == 0 {
			t.Fatalf("artifact %s missing filename metadata", key)
		}
		if _, err := NormalizeSHA256(art.SHA256); err != nil {
			t.Fatalf("artifact %s has invalid SHA256: %v", key, err)
		}
	}
	wantURL := "https://example.test/mirror/1.16.1/highs.native.1.16.1.nupkg"
	if got := DownloadURL("https://example.test/mirror/"); got != wantURL {
		t.Fatalf("DownloadURL = %q, want %q", got, wantURL)
	}

	if _, err := NormalizeSHA256(PinnedExtrasArchiveSHA256); err != nil {
		t.Fatalf("invalid PinnedExtrasArchiveSHA256: %v", err)
	}
	for key, art := range pinnedExtrasArtifacts {
		if art.ArchiveEntry == "" {
			t.Fatalf("extras artifact %s missing ArchiveEntry", key)
		}
		if art.LibraryFileName == "" || len(art.CandidateFileNames) == 0 {
			t.Fatalf("extras artifact %s missing filename metadata", key)
		}
		if _, err := NormalizeSHA256(art.SHA256); err != nil {
			t.Fatalf("extras artifact %s has invalid SHA256: %v", key, err)
		}
	}
	wantExtrasURL := "https://example.test/extras/1.16.1/highs.native.extras.1.16.1.nupkg"
	if got := ExtrasDownloadURL("https://example.test/extras/"); got != wantExtrasURL {
		t.Fatalf("ExtrasDownloadURL = %q, want %q", got, wantExtrasURL)
	}
}

func TestStringsAndUNC(t *testing.T) {
	cstr, err := CString("time_limit")
	if err != nil {
		t.Fatalf("CString valid: %v", err)
	}
	if got := GoString(&cstr[0]); got != "time_limit" {
		t.Fatalf("GoString = %q, want %q", got, "time_limit")
	}
	if got := GoString(nil); got != "" {
		t.Fatalf("GoString(nil) = %q, want empty", got)
	}
	if _, err := CString("bad\x00name"); err == nil {
		t.Fatal("CString accepted embedded NUL byte")
	}
	if got := GoStringFromBuffer([]byte{'o', 'k', 0, 'x'}); got != "ok" {
		t.Fatalf("GoStringFromBuffer = %q, want %q", got, "ok")
	}

	for _, unc := range []string{`\\server\share\highs.dll`, `//server/share/highs.dll`, `\??\C:\highs.dll`} {
		if !isWindowsUNCPath(unc) {
			t.Fatalf("expected %q to be detected as UNC/device path", unc)
		}
	}
	if isWindowsUNCPath(`C:\Program Files\highs\highs.dll`) {
		t.Fatal("local Windows path falsely detected as UNC")
	}
}

func TestNormalizeSHA256(t *testing.T) {
	valid := "6DF2C529EC865C12912BC25D0517BBB329ACD4D10D7348E2963855642362DC8C"
	got, err := NormalizeSHA256("  " + valid + "\n")
	if err != nil {
		t.Fatalf("NormalizeSHA256 valid: %v", err)
	}
	if got != "6df2c529ec865c12912bc25d0517bbb329acd4d10d7348e2963855642362dc8c" {
		t.Fatalf("NormalizeSHA256 = %q", got)
	}

	for _, bad := range []string{"", "deadbeef", "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"} {
		if _, err := NormalizeSHA256(bad); !errors.Is(err, ErrChecksumMismatch) {
			t.Fatalf("NormalizeSHA256(%q) err = %v, want ErrChecksumMismatch", bad, err)
		}
	}
}

func TestValidateLibraryPath(t *testing.T) {
	if _, err := ValidateLibraryPath(""); !errors.Is(err, ErrUnsafeLibraryPath) {
		t.Fatalf("empty path err = %v, want ErrUnsafeLibraryPath", err)
	}
	if _, err := ValidateLibraryPath("relative/libhighs.dylib"); !errors.Is(err, ErrUnsafeLibraryPath) {
		t.Fatalf("relative path err = %v, want ErrUnsafeLibraryPath", err)
	}
	if _, err := ValidateLibraryPath("/tmp/bad\x00lib"); !errors.Is(err, ErrUnsafeLibraryPath) {
		t.Fatalf("NUL path err = %v, want ErrUnsafeLibraryPath", err)
	}

	dir := t.TempDir()
	libPath := filepath.Join(dir, "libhighs.test")
	if err := os.WriteFile(libPath, []byte("fake"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	resolved, err := ValidateLibraryPath(libPath)
	if err != nil {
		t.Fatalf("ValidateLibraryPath valid file: %v", err)
	}
	if !filepath.IsAbs(resolved) {
		t.Fatalf("resolved path not absolute: %q", resolved)
	}

	// Directory is not a regular file.
	if _, err := ValidateLibraryPath(dir); !errors.Is(err, ErrUnsafeLibraryPath) {
		t.Fatalf("directory path err = %v, want ErrUnsafeLibraryPath", err)
	}

	if runtime.GOOS != "windows" {
		// Symlink to valid file resolves to target.
		linkPath := filepath.Join(dir, "link.dylib")
		if err := os.Symlink(libPath, linkPath); err != nil {
			t.Fatalf("Symlink: %v", err)
		}
		got, err := ValidateLibraryPath(linkPath)
		if err != nil {
			t.Fatalf("ValidateLibraryPath symlink: %v", err)
		}
		if got != resolved {
			t.Fatalf("symlink resolved = %q, want %q", got, resolved)
		}

		// Group-writable file must be rejected.
		if err := os.Chmod(libPath, 0o660); err != nil {
			t.Fatalf("Chmod file: %v", err)
		}
		if _, err := ValidateLibraryPath(libPath); !errors.Is(err, ErrUnsafeLibraryPath) {
			t.Fatalf("group-writable file err = %v, want ErrUnsafeLibraryPath", err)
		}
		if err := os.Chmod(libPath, 0o600); err != nil {
			t.Fatalf("Chmod restore: %v", err)
		}

		// Group-writable parent directory must be rejected.
		badDir := filepath.Join(dir, "badparent")
		if err := os.Mkdir(badDir, 0o700); err != nil {
			t.Fatalf("Mkdir: %v", err)
		}
		badFile := filepath.Join(badDir, "libhighs.test")
		if err := os.WriteFile(badFile, []byte("fake"), 0o600); err != nil {
			t.Fatalf("WriteFile badFile: %v", err)
		}
		if err := os.Chmod(badDir, 0o770); err != nil {
			t.Fatalf("Chmod badDir: %v", err)
		}
		if _, err := ValidateLibraryPath(badFile); !errors.Is(err, ErrUnsafeLibraryPath) {
			t.Fatalf("group-writable parent err = %v, want ErrUnsafeLibraryPath", err)
		}
	}
}

func TestVerifyLoadedABI(t *testing.T) {
	verBytes := append([]byte(PinnedVersion), 0)
	base := func() *API {
		return &API{
			Version:           func() *byte { return &verBytes[0] },
			VersionMajor:      func() HighsInt { return PinnedMajor },
			VersionMinor:      func() HighsInt { return PinnedMinor },
			VersionPatch:      func() HighsInt { return PinnedPatch },
			Create:            func() uintptr { return 1 },
			Destroy:           func(uintptr) {},
			GetSizeofHighsInt: func(uintptr) HighsInt { return ExpectedSizeofHighsInt },
		}
	}

	if err := verifyLoadedABI(base()); err != nil {
		t.Fatalf("verifyLoadedABI valid: %v", err)
	}

	badVer := base()
	badVer.VersionPatch = func() HighsInt { return PinnedPatch + 1 }
	if err := verifyLoadedABI(badVer); !errors.Is(err, ErrVersionMismatch) {
		t.Fatalf("bad version err = %v, want ErrVersionMismatch", err)
	}

	badInt := base()
	badInt.GetSizeofHighsInt = func(uintptr) HighsInt { return 8 }
	if err := verifyLoadedABI(badInt); !errors.Is(err, ErrVersionMismatch) {
		t.Fatalf("bad sizeof(HighsInt) err = %v, want ErrVersionMismatch", err)
	}

	nilCreate := base()
	nilCreate.Create = func() uintptr { return 0 }
	if err := verifyLoadedABI(nilCreate); !errors.Is(err, ErrLibraryOpen) {
		t.Fatalf("nil Create err = %v, want ErrLibraryOpen", err)
	}
}
