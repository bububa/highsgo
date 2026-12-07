package abi

import (
	"fmt"
	"runtime"
	"strings"
)

// Pinned HiGHS release metadata.
//
// Artifacts are sourced from the official ERGO-Code MIT-licensed NuGet package
// Highs.Native (https://www.nuget.org/packages/Highs.Native/1.16.1), which
// bundles self-contained shared libraries for macOS, Linux, and Windows.
const (
	PinnedVersion          = "1.16.1"
	PinnedMajor   HighsInt = 1
	PinnedMinor   HighsInt = 16
	PinnedPatch   HighsInt = 1
	PinnedCommit           = "ae2dc9ee986af5687dc9c0bf2759f3d5e8b558da"

	DefaultDownloadBaseURL = "https://api.nuget.org/v3-flatcontainer/highs.native"
	PinnedArchiveName      = "highs.native.1.16.1.nupkg"
	PinnedArchiveSHA256    = "e3195f3930d61319747d749365624fa29e93c08bcd3e672cff823de7569401a5"

	// Optional HiPO interior-point solver extras (Apache-2.0 AND BSD-3-Clause).
	DefaultExtrasDownloadBaseURL = "https://api.nuget.org/v3-flatcontainer/highs.native.extras"
	PinnedExtrasArchiveName      = "highs.native.extras.1.16.1.nupkg"
	PinnedExtrasArchiveSHA256    = "49cf50d96af8aa86ab6d92b121733b2e2e39f9fdad2af6954633dc4a9a532bb0"
)

// Artifact describes a pinned prebuilt libhighs shared library for one target platform.
type Artifact struct {
	GOOS               string
	GOARCH             string
	ArchiveEntry       string
	LibraryFileName    string
	CandidateFileNames []string
	SHA256             string
}

// DownloadURL returns the full URL for downloading the pinned NuGet package archive.
func DownloadURL(baseURL string) string {
	base := strings.TrimRight(baseURL, "/")
	if base == "" {
		base = DefaultDownloadBaseURL
	}
	return fmt.Sprintf("%s/%s/%s", base, PinnedVersion, PinnedArchiveName)
}

// ExtrasDownloadURL returns the full URL for downloading the pinned optional
// Highs.Native.Extras NuGet archive (HiPO interior-point plugin).
func ExtrasDownloadURL(baseURL string) string {
	base := strings.TrimRight(baseURL, "/")
	if base == "" {
		base = DefaultExtrasDownloadBaseURL
	}
	return fmt.Sprintf("%s/%s/%s", base, PinnedVersion, PinnedExtrasArchiveName)
}

var pinnedArtifacts = map[string]Artifact{
	"darwin/arm64": {
		GOOS:               "darwin",
		GOARCH:             "arm64",
		ArchiveEntry:       "runtimes/osx-arm64/native/highs.dylib",
		LibraryFileName:    "libhighs.dylib",
		CandidateFileNames: []string{"libhighs.dylib", "highs.dylib"},
		SHA256:             "87aab0a5fcd5942179351d4121b7a5f92c3f8c3481859554d4a9208f78ae29cf",
	},
	"darwin/amd64": {
		GOOS:               "darwin",
		GOARCH:             "amd64",
		ArchiveEntry:       "runtimes/osx-x64/native/highs.dylib",
		LibraryFileName:    "libhighs.dylib",
		CandidateFileNames: []string{"libhighs.dylib", "highs.dylib"},
		SHA256:             "4457813d7697ac6a9082c7bc00ba0cc869ee63e80a4cc66c36f77e545016794b",
	},
	"linux/amd64": {
		GOOS:               "linux",
		GOARCH:             "amd64",
		ArchiveEntry:       "runtimes/linux-x64/native/highs.so",
		LibraryFileName:    "libhighs.so",
		CandidateFileNames: []string{"libhighs.so", "libhighs.so.1", "highs.so"},
		SHA256:             "8c87c005d4ec6fd47c29c7d38cb6d8d653922136b75d0d9ceadb0dd7bcc4a186",
	},
	"linux/arm64": {
		GOOS:               "linux",
		GOARCH:             "arm64",
		ArchiveEntry:       "runtimes/linux-arm64/native/highs.so",
		LibraryFileName:    "libhighs.so",
		CandidateFileNames: []string{"libhighs.so", "libhighs.so.1", "highs.so"},
		SHA256:             "23ffe7606aee851981a050509503c96d3f20cdc53556890be405f5a0d6ec0db3",
	},
	"windows/amd64": {
		GOOS:               "windows",
		GOARCH:             "amd64",
		ArchiveEntry:       "runtimes/win-x64/native/highs.dll",
		LibraryFileName:    "highs.dll",
		CandidateFileNames: []string{"highs.dll", "libhighs.dll"},
		SHA256:             "37877d8520e339fd3434d9cb6245b4355a0f9d50a6076debf9055845ae0a6872",
	},
	"windows/arm64": {
		GOOS:               "windows",
		GOARCH:             "arm64",
		ArchiveEntry:       "runtimes/win-arm64/native/highs.dll",
		LibraryFileName:    "highs.dll",
		CandidateFileNames: []string{"highs.dll", "libhighs.dll"},
		SHA256:             "d3ddd608dabb22687b87c9138854b71fcb8b352f06de7590f9691e447491a059",
	},
}

// LookupArtifact returns the pinned artifact metadata for a GOOS/GOARCH pair.
func LookupArtifact(goos, goarch string) (Artifact, bool) {
	a, ok := pinnedArtifacts[goos+"/"+goarch]
	if !ok {
		return Artifact{}, false
	}
	a.CandidateFileNames = append([]string(nil), a.CandidateFileNames...)
	return a, true
}

// CurrentArtifact returns the pinned artifact for the current runtime platform
// if and only if the platform has passed the native acceptance gate.
func CurrentArtifact() (Artifact, error) {
	return ArtifactForPlatform(runtime.GOOS, runtime.GOARCH)
}

// ArtifactForPlatform returns the artifact for a platform after enforcing the acceptance gate.
func ArtifactForPlatform(goos, goarch string) (Artifact, error) {
	if !IsPlatformAccepted(goos, goarch) {
		return Artifact{}, fmt.Errorf("%w: %s/%s has not passed native acceptance", ErrUnsupportedPlatform, goos, goarch)
	}
	art, ok := LookupArtifact(goos, goarch)
	if !ok {
		return Artifact{}, fmt.Errorf("%w: no pinned artifact for %s/%s", ErrUnsupportedPlatform, goos, goarch)
	}
	return art, nil
}

var pinnedExtrasArtifacts = map[string]Artifact{
	"darwin/arm64": {
		GOOS:               "darwin",
		GOARCH:             "arm64",
		ArchiveEntry:       "runtimes/osx-arm64/native/libhighs_extras.dylib",
		LibraryFileName:    "libhighs_extras.dylib",
		CandidateFileNames: []string{"libhighs_extras.dylib"},
		SHA256:             "5a84a8ea5a29fd55bbccf27dd9b768074a9eed3451e9986ed4db846af8db11a0",
	},
	"darwin/amd64": {
		GOOS:               "darwin",
		GOARCH:             "amd64",
		ArchiveEntry:       "runtimes/osx-x64/native/libhighs_extras.dylib",
		LibraryFileName:    "libhighs_extras.dylib",
		CandidateFileNames: []string{"libhighs_extras.dylib"},
		SHA256:             "ba7720d7faa76cb65d849e13e4c58c8df3731bfa0e6fe356e229497e760b00cd",
	},
	"linux/amd64": {
		GOOS:               "linux",
		GOARCH:             "amd64",
		ArchiveEntry:       "runtimes/linux-x64/native/libhighs_extras.so",
		LibraryFileName:    "libhighs_extras.so",
		CandidateFileNames: []string{"libhighs_extras.so"},
		SHA256:             "905a45ed406c4a222fefe45789aa89b030e3089920c684a6fa687db3ec766783",
	},
	"linux/arm64": {
		GOOS:               "linux",
		GOARCH:             "arm64",
		ArchiveEntry:       "runtimes/linux-arm64/native/libhighs_extras.so",
		LibraryFileName:    "libhighs_extras.so",
		CandidateFileNames: []string{"libhighs_extras.so"},
		SHA256:             "0f537fdd7aabd2e279b525d31d7747cf730b9512d0c6cdf7af8a74e04f5bd645",
	},
	"windows/amd64": {
		GOOS:               "windows",
		GOARCH:             "amd64",
		ArchiveEntry:       "runtimes/win-x64/native/highs_extras.dll",
		LibraryFileName:    "highs_extras.dll",
		CandidateFileNames: []string{"highs_extras.dll"},
		SHA256:             "477b7f92f3a1dddd03fbb9ea98e0a202a3f87b62fec94d74e57a0ccc1a96a66c",
	},
	"windows/arm64": {
		GOOS:               "windows",
		GOARCH:             "arm64",
		ArchiveEntry:       "runtimes/win-arm64/native/highs_extras.dll",
		LibraryFileName:    "highs_extras.dll",
		CandidateFileNames: []string{"highs_extras.dll"},
		SHA256:             "2743e2c548c63579f661bc86a4ef626f2e25a0ed3fbc8c541ad404cc0be1d113",
	},
}

// LookupExtrasArtifact returns the pinned HiPO extras artifact metadata for a GOOS/GOARCH pair.
func LookupExtrasArtifact(goos, goarch string) (Artifact, bool) {
	a, ok := pinnedExtrasArtifacts[goos+"/"+goarch]
	if !ok {
		return Artifact{}, false
	}
	a.CandidateFileNames = append([]string(nil), a.CandidateFileNames...)
	return a, true
}

// CurrentExtrasArtifact returns the pinned HiPO extras artifact for the current
// runtime platform if and only if the platform has passed the native acceptance gate.
func CurrentExtrasArtifact() (Artifact, error) {
	return ExtrasArtifactForPlatform(runtime.GOOS, runtime.GOARCH)
}

// ExtrasArtifactForPlatform returns the HiPO extras artifact for a platform
// after enforcing the acceptance gate.
func ExtrasArtifactForPlatform(goos, goarch string) (Artifact, error) {
	if !IsPlatformAccepted(goos, goarch) {
		return Artifact{}, fmt.Errorf("%w: %s/%s has not passed native acceptance", ErrUnsupportedPlatform, goos, goarch)
	}
	art, ok := LookupExtrasArtifact(goos, goarch)
	if !ok {
		return Artifact{}, fmt.Errorf("%w: no pinned extras artifact for %s/%s", ErrUnsupportedPlatform, goos, goarch)
	}
	return art, nil
}
