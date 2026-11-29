package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// fakeBinaries returns one distinct byte string per target, keyed like the
// release tree. The content has CRLF and NUL bytes so a copy that treats it as
// text shows.
func fakeBinaries() map[string][]byte {
	out := map[string][]byte{}
	for _, tg := range targets {
		out[tg.treePath()] = []byte("exe " + tg.String() + "\r\n\x00\x01")
	}
	return out
}

func TestTargets(t *testing.T) {
	var names []string
	for _, tg := range targets {
		names = append(names, tg.String())
	}
	want := []string{"linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64", "windows-amd64", "windows-arm64"}
	if !slices.Equal(names, want) {
		t.Errorf("targets = %v, want %v", names, want)
	}
	if got := (target{"windows", "amd64"}).treePath(); got != "bin/windows-amd64/agent-code-review.exe" {
		t.Errorf("windows path = %q", got)
	}
	if got := (target{"linux", "arm64"}).treePath(); got != "bin/linux-arm64/agent-code-review" {
		t.Errorf("linux path = %q", got)
	}
}

func TestTreeHoldsTheExecutables(t *testing.T) {
	bins := fakeBinaries()
	files := buildReal(t, func(o *options) { o.Binaries = bins })
	for p, want := range bins {
		got, ok := files[p]
		if !ok {
			t.Errorf("%s is not in the tree", p)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s was changed on its way into the tree", p)
		}
		if !isExecutable(p) || gitMode(p) != "100755" {
			t.Errorf("%s: executable = %v, mode %s, want an executable, 100755", p, isExecutable(p), gitMode(p))
		}
	}
	if gitMode("skills/code-review/SKILL.md") != "100644" || gitMode("bin/linux-amd64/other") != "100644" {
		t.Error("only the launchers and the executables have mode 100755")
	}
	if modes := treeModes(files); !strings.Contains(modes, "100755 bin/windows-arm64/agent-code-review.exe\n") {
		t.Errorf("treeModes does not list the executables:\n%s", modes)
	}
}

func TestTreeWithoutExecutablesIsUnchanged(t *testing.T) {
	files := buildReal(t, nil)
	for p := range files {
		if strings.HasPrefix(p, "bin/") && strings.Count(p, "/") > 1 {
			t.Errorf("%s: a tree built without executables holds one", p)
		}
	}
}

func TestBuildRefusesIncompleteExecutables(t *testing.T) {
	bins := fakeBinaries()
	delete(bins, "bin/darwin-arm64/agent-code-review")
	o := realOptions(t)
	o.Binaries = bins
	if _, err := buildTree(o); err == nil || !strings.Contains(err.Error(), "darwin-arm64") {
		t.Errorf("buildTree error = %v, want a refusal that names darwin-arm64", err)
	}

	bins = fakeBinaries()
	bins["bin/plan9-386/agent-code-review"] = []byte("x")
	o.Binaries = bins
	if _, err := buildTree(o); err == nil || !strings.Contains(err.Error(), "plan9-386") {
		t.Errorf("buildTree error = %v, want a refusal that names plan9-386", err)
	}

	bins = fakeBinaries()
	bins["bin/linux-amd64/agent-code-review"] = nil
	o.Binaries = bins
	if _, err := buildTree(o); err == nil || !strings.Contains(err.Error(), "linux-amd64") {
		t.Errorf("buildTree error = %v, want a refusal of an empty executable", err)
	}
}

func TestReadBinaries(t *testing.T) {
	dir := t.TempDir()
	want := fakeBinaries()
	for _, tg := range targets {
		full := filepath.Join(dir, tg.String(), tg.exeName())
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, want[tg.treePath()], 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got, err := readBinaries(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("readBinaries returned %d files, want %d", len(got), len(want))
	}
	for p, w := range want {
		if !bytes.Equal(got[p], w) {
			t.Errorf("%s differs", p)
		}
	}

	if err := os.Remove(filepath.Join(dir, "linux-arm64", "agent-code-review")); err != nil {
		t.Fatal(err)
	}
	if _, err := readBinaries(dir); err == nil || !strings.Contains(err.Error(), "linux-arm64") {
		t.Errorf("readBinaries error = %v, want a refusal that names linux-arm64", err)
	}
	if _, err := readBinaries(filepath.Join(dir, "nowhere")); err == nil {
		t.Error("readBinaries of a missing directory = nil error")
	}
}

func TestWriteTreeMarksTheExecutables(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit; the modes file records it")
	}
	out := filepath.Join(t.TempDir(), "tree")
	files := buildReal(t, func(o *options) { o.Binaries = fakeBinaries() })
	if err := writeTree(out, files); err != nil {
		t.Fatal(err)
	}
	for _, tg := range targets {
		info, err := os.Stat(filepath.Join(out, filepath.FromSlash(tg.treePath())))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o755 {
			t.Errorf("%s has mode %v, want 0755", tg, info.Mode().Perm())
		}
	}
}

func TestManifestsCarryTheVersion(t *testing.T) {
	const v = "0.9.0-beta.1"
	files := buildReal(t, func(o *options) { o.Version = v })
	for _, p := range []string{"plugin.json", ".claude-plugin/plugin.json"} {
		if got := parseJSON(t, files, p)["version"]; got != v {
			t.Errorf("%s version = %v, want %s", p, got, v)
		}
	}
	if err := checkManifestVersions(files, v); err != nil {
		t.Errorf("checkManifestVersions = %v, want none", err)
	}
	if err := checkManifestVersions(files, "1.0.0"); err == nil {
		t.Error("checkManifestVersions accepted manifests of another version")
	}
}

// D267, D273: the six executables and both launchers are 0755, and nothing
// else. The release workflow checks the same number of files.
func TestTreeHasEightExecutableFiles(t *testing.T) {
	files := buildReal(t, func(o *options) { o.Binaries = fakeBinaries() })
	var got []string
	for _, p := range sortedPaths(files) {
		if gitMode(p) == "100755" {
			got = append(got, p)
		}
	}
	if len(got) != 8 {
		t.Errorf("%d files have mode 100755: %v, want the six executables and both launchers", len(got), got)
	}
	if want := "bin/agent-code-review.cmd"; !slices.Contains(got, want) {
		t.Errorf("%s is not executable", want)
	}
}
