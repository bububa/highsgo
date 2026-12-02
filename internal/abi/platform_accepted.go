package abi

import "slices"

// acceptedPlatforms lists the GOOS/GOARCH targets that have been verified with
// real native libhighs integration and race tests.
//
// Add a platform here only after running the full native test suite on real
// hardware or CI for that target.
var acceptedPlatforms = map[string]bool{
	"darwin/arm64":  true,
	"linux/amd64":   true,
	"linux/arm64":   true,
	"windows/amd64": true,
}

// IsPlatformAccepted reports whether goos/goarch has passed native acceptance.
func IsPlatformAccepted(goos, goarch string) bool {
	return acceptedPlatforms[goos+"/"+goarch]
}

// AcceptedPlatforms returns a sorted copy of all accepted GOOS/GOARCH targets.
func AcceptedPlatforms() []string {
	out := make([]string, 0, len(acceptedPlatforms))
	for k, ok := range acceptedPlatforms {
		if ok {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}
