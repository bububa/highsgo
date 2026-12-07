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
