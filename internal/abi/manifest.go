package abi

import (
	"fmt"
	"runtime"
	"strings"
)

// Pinned HiGHS release metadata.
//
// Artifacts are sourced from the official ERGO-Code MIT-licensed NuGet package
// Highs.Native (https://www.nuget.org/packages/Highs.Native/1.16.0), which
// bundles self-contained shared libraries for macOS, Linux, and Windows.
const (
	PinnedVersion          = "1.16.0"
	PinnedMajor   HighsInt = 1
	PinnedMinor   HighsInt = 16
	PinnedPatch   HighsInt = 0
	PinnedCommit           = "f3f113d230429a8c0014b12ab0dd1a3847e58c55"

	DefaultDownloadBaseURL = "https://api.nuget.org/v3-flatcontainer/highs.native"
	PinnedArchiveName      = "highs.native.1.16.0.nupkg"
	PinnedArchiveSHA256    = "4adf6e561276b8c29a4e25b068a603109ef8e950ce21a52ced0e20cb4fae04ff"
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
		SHA256:             "6df2c529ec865c12912bc25d0517bbb329acd4d10d7348e2963855642362dc8c",
	},
	"darwin/amd64": {
		GOOS:               "darwin",
		GOARCH:             "amd64",
		ArchiveEntry:       "runtimes/osx-x64/native/highs.dylib",
		LibraryFileName:    "libhighs.dylib",
		CandidateFileNames: []string{"libhighs.dylib", "highs.dylib"},
		SHA256:             "d1467df3066d62512967bb93f4acb82d3619abca75d2c3a82d5d1bd0728cce5d",
	},
	"linux/amd64": {
		GOOS:               "linux",
		GOARCH:             "amd64",
		ArchiveEntry:       "runtimes/linux-x64/native/highs.so",
		LibraryFileName:    "libhighs.so",
		CandidateFileNames: []string{"libhighs.so", "libhighs.so.1", "highs.so"},
		SHA256:             "c36f5d1c44f2a1c2c6e910132ad284086e5e123b00fb77b0cc8ed2ae09c17877",
	},
	"linux/arm64": {
		GOOS:               "linux",
		GOARCH:             "arm64",
		ArchiveEntry:       "runtimes/linux-arm64/native/highs.so",
		LibraryFileName:    "libhighs.so",
		CandidateFileNames: []string{"libhighs.so", "libhighs.so.1", "highs.so"},
		SHA256:             "83d1ebd43a1ee107549af061aba716bc9ab554ab4e4bcf211a5bd993019324b0",
	},
	"windows/amd64": {
		GOOS:               "windows",
		GOARCH:             "amd64",
		ArchiveEntry:       "runtimes/win-x64/native/highs.dll",
		LibraryFileName:    "highs.dll",
		CandidateFileNames: []string{"highs.dll", "libhighs.dll"},
		SHA256:             "d09f3928e1809d3506e9047762afe37f1b386bfea32172730b14bca90ec7613d",
	},
	"windows/arm64": {
		GOOS:               "windows",
		GOARCH:             "arm64",
		ArchiveEntry:       "runtimes/win-arm64/native/highs.dll",
		LibraryFileName:    "highs.dll",
		CandidateFileNames: []string{"highs.dll", "libhighs.dll"},
		SHA256:             "eddd49ceeff11ff8ed2322bfb66d74c62dae9e5b2a097a3e0067e49bc21bbec9",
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
