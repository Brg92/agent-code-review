package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runTool(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestRunWritesTheTree(t *testing.T) {
	out := filepath.Join(t.TempDir(), "tree")
	code, stdout, stderr := runTool(t, "-src", repoRoot, "-out", out)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if !strings.Contains(stdout, "0.0.0-dev") || !strings.Contains(stdout, out) {
		t.Errorf("stdout = %q, want the version and the directory", stdout)
	}
	want := treeDigest(buildReal(t, func(o *options) { o.Version = "0.0.0-dev" }))
	if !strings.Contains(stdout, "sha256 "+want) {
		t.Errorf("stdout = %q, want the digest of the tree, sha256 %s", stdout, want)
	}
	data, err := os.ReadFile(filepath.Join(out, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil || m["version"] != "0.0.0-dev" {
		t.Errorf("plugin.json = %s (%v), want the default version", data, err)
	}

	code, _, stderr = runTool(t, "-src", repoRoot, "-out", out)
	if code != 1 || !strings.Contains(stderr, "not empty") {
		t.Errorf("second run: exit %d, stderr %q, want 1 and a refusal", code, stderr)
	}
}

func TestRunTakesAVersion(t *testing.T) {
	out := filepath.Join(t.TempDir(), "tree")
	if code, _, stderr := runTool(t, "-src", repoRoot, "-out", out, "-version", "1.4.0-rc.1"); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	data, _ := os.ReadFile(filepath.Join(out, ".claude-plugin", "plugin.json"))
	if !strings.Contains(string(data), `"version": "1.4.0-rc.1"`) {
		t.Errorf("claude manifest = %s", data)
	}
}

func TestRunUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"no output directory", nil},
		{"unknown flag", []string{"-out", "x", "-bogus"}},
		{"no way to turn MCP on", []string{"-out", "x", "-mcp"}},
		{"argument", []string{"-out", "x", "extra"}},
		{"bad version", []string{"-out", "x", "-version", "one"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if code, _, stderr := runTool(t, tt.args...); code != 2 || stderr == "" {
				t.Errorf("exit %d, stderr %q, want 2 and a message", code, stderr)
			}
		})
	}
	if code, _, _ := runTool(t, "-h"); code != 0 {
		t.Errorf("-h: exit %d, want 0", code)
	}
}

func TestRunFailures(t *testing.T) {
	out := filepath.Join(t.TempDir(), "tree")
	if code, _, stderr := runTool(t, "-src", t.TempDir(), "-out", out); code != 1 || stderr == "" {
		t.Errorf("empty source: exit %d, stderr %q, want 1", code, stderr)
	}

	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "docs", "release-allowlist.txt"), []byte("nothing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runTool(t, "-src", src, "-out", out); code != 1 || stderr == "" {
		t.Errorf("no plugin sources: exit %d, stderr %q, want 1", code, stderr)
	}

	// A file where the output directory should be.
	file := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runTool(t, "-src", repoRoot, "-out", filepath.Join(file, "tree")); code != 1 {
		t.Errorf("output below a file: exit %d, want 1", code)
	}
}

func TestRunWritesTheDigestFile(t *testing.T) {
	dir := t.TempDir()
	digest := filepath.Join(dir, "digest.txt")
	out := filepath.Join(dir, "tree")
	if code, _, stderr := runTool(t, "-src", repoRoot, "-out", out, "-digest", digest); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	got, err := os.ReadFile(digest)
	if err != nil {
		t.Fatal(err)
	}
	want := treeDigest(buildReal(t, func(o *options) { o.Version = "0.0.0-dev" })) + "\n"
	if string(got) != want {
		t.Errorf("digest file = %q, want %q", got, want)
	}

	// A tree that is not written leaves no digest behind.
	other := filepath.Join(dir, "other.txt")
	if code, _, _ := runTool(t, "-src", repoRoot, "-out", out, "-digest", other); code != 1 {
		t.Fatalf("second run: exit %d, want 1", code)
	}
	if _, err := os.Stat(other); err == nil {
		t.Error("a digest file was written for a tree that was refused")
	}

	// A digest file that cannot be written is a failure.
	if code, _, _ := runTool(t, "-src", repoRoot, "-out", filepath.Join(dir, "tree2"), "-digest", filepath.Join(dir, "no", "such", "digest.txt")); code != 1 {
		t.Errorf("unwritable digest: exit %d, want 1", code)
	}
}

func writeFakeBinaries(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for p, data := range fakeBinaries() {
		full := filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(p, "bin/")))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestRunWritesTheArchives(t *testing.T) {
	dir := t.TempDir()
	tree, archives := filepath.Join(dir, "tree"), filepath.Join(dir, "archives")
	code, stdout, stderr := runTool(t, "-src", repoRoot, "-out", tree, "-version", "0.9.0-beta.1",
		"-binaries", writeFakeBinaries(t), "-archives", archives)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	entries, err := os.ReadDir(archives)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(names) != 8 || names[0] != "SHA256SUMS" {
		t.Fatalf("archives directory = %v, want SHA256SUMS and the seven archives", names)
	}
	sums, err := os.ReadFile(filepath.Join(archives, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(sums), "\n") != 7 {
		t.Errorf("SHA256SUMS = %q, want seven lines", sums)
	}
	for _, name := range names[1:] {
		if !strings.Contains(string(sums), "  "+name+"\n") || !strings.Contains(stdout, name) {
			t.Errorf("%s is missing from SHA256SUMS or from the output", name)
		}
	}
	// The executables of the written tree are the ones of the archives.
	data, err := os.ReadFile(filepath.Join(tree, "bin", "linux-amd64", "agent-code-review"))
	if err != nil || !bytes.Equal(data, fakeBinaries()["bin/linux-amd64/agent-code-review"]) {
		t.Errorf("tree executable = %q, %v", data, err)
	}
}

func TestRunArchivesUsageAndFailures(t *testing.T) {
	bins := writeFakeBinaries(t)
	dir := t.TempDir()
	tests := []struct {
		name string
		args []string
		code int
	}{
		{"archives without binaries", []string{"-out", filepath.Join(dir, "a"), "-archives", filepath.Join(dir, "x")}, 2},
		{"build metadata", []string{"-out", filepath.Join(dir, "b"), "-version", "1.0.0+x", "-binaries", bins, "-archives", filepath.Join(dir, "y")}, 2},
		{"missing executables", []string{"-src", repoRoot, "-out", filepath.Join(dir, "c"), "-binaries", filepath.Join(dir, "none")}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if code, _, stderr := runTool(t, tt.args...); code != tt.code || stderr == "" {
				t.Errorf("exit %d, stderr %q, want %d and a message", code, stderr, tt.code)
			}
		})
	}

	occupied := filepath.Join(dir, "occupied")
	if err := os.MkdirAll(occupied, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(occupied, "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := runTool(t, "-src", repoRoot, "-out", filepath.Join(dir, "d"), "-binaries", bins, "-archives", occupied)
	if code != 1 || !strings.Contains(stderr, "not empty") {
		t.Errorf("archives into a directory with files: exit %d, stderr %q, want 1 and a refusal", code, stderr)
	}
}

func TestRunTagPrintsTheVersionOfATag(t *testing.T) {
	tests := []struct {
		tag, want string
	}{
		{"v1.0.0", "version=1.0.0\nprerelease=false\n"},
		{"v0.9.0-beta.1", "version=0.9.0-beta.1\nprerelease=true\n"},
	}
	for _, tt := range tests {
		code, stdout, stderr := runTool(t, "-tag", tt.tag)
		if code != 0 || stdout != tt.want || stderr != "" {
			t.Errorf("-tag %s: exit %d, stdout %q, stderr %q; want 0, %q", tt.tag, code, stdout, stderr, tt.want)
		}
	}
	for _, args := range [][]string{
		{"-tag", "1.0.0"},
		{"-tag", "v1"},
		{"-tag", "v1.0.0+build"},
		{"-tag", "v1.0.0", "-out", "x"},
		{"-tag", "v1.0.0", "extra"},
	} {
		if code, stdout, stderr := runTool(t, args...); code != 2 || stdout != "" || stderr == "" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q; want 2, nothing on stdout and a message", args, code, stdout, stderr)
		}
	}
}
