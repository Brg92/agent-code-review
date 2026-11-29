package main

import (
	"errors"
	"fmt"
	"strings"
)

// releaseVersion checks the version of a release and reports whether it is a
// pre-release: any SemVer string with a "-" part, such as 0.9.0-beta.1, is one.
// Build metadata ("+...") is refused: two releases that differ only in it would
// be the same release for SemVer, and the same name for a tag and an archive.
func releaseVersion(v string) (prerelease bool, err error) {
	if !validVersion(v) {
		return false, fmt.Errorf("version %q is not a SemVer string", v)
	}
	if strings.Contains(v, "+") {
		return false, fmt.Errorf("version %q has build metadata, which a release does not take", v)
	}
	return strings.Contains(v, "-"), nil
}

// tagVersion is the version a release tag names: "v" and a release version.
func tagVersion(tag string) (string, error) {
	v, ok := strings.CutPrefix(tag, "v")
	if !ok {
		return "", fmt.Errorf("tag %q does not start with v", tag)
	}
	if _, err := releaseVersion(v); err != nil {
		return "", errors.New("tag " + tag + ": " + err.Error())
	}
	return v, nil
}
