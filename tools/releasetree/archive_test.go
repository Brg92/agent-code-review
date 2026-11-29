package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

const archiveVersion = "0.9.0-beta.1"

func buildArchivesReal(t *testing.T) (map[string][]byte, []archive) {
	t.Helper()
	files := buildReal(t, func(o *options) { o.Version = archiveVersion; o.Binaries = fakeBinaries() })
	archives, err := buildArchives(files, archiveVersion)
	if err != nil {
		t.Fatal(err)
	}
	return files, archives
}

func archiveNames(as []archive) []string {
	var names []string
	for _, a := range as {
		names = append(names, a.Name)
	}
	return names
}

func TestArchiveNames(t *testing.T) {
	_, archives := buildArchivesReal(t)
	want := []string{
		"agent-code-review_0.9.0-beta.1_linux_amd64.tar.gz",
		"agent-code-review_0.9.0-beta.1_linux_arm64.tar.gz",
		"agent-code-review_0.9.0-beta.1_darwin_amd64.tar.gz",
		"agent-code-review_0.9.0-beta.1_darwin_arm64.tar.gz",
		"agent-code-review_0.9.0-beta.1_windows_amd64.zip",
		"agent-code-review_0.9.0-beta.1_windows_arm64.zip",
		"agent-code-review-plugin_0.9.0-beta.1.zip",
	}
	if got := archiveNames(archives); !slices.Equal(got, want) {
		t.Errorf("archives = %v\nwant       %v", got, want)
	}
}

func TestArchivesAreReproducible(t *testing.T) {
	files, first := buildArchivesReal(t)
	second, err := buildArchives(files, archiveVersion)
	if err != nil {
		t.Fatal(err)
	}
	for i := range first {
		if first[i].Name != second[i].Name || !bytes.Equal(first[i].Data, second[i].Data) {
			t.Errorf("%s differs between two builds of the same tree", first[i].Name)
		}
	}
}

// Entries are in path order, owned by nobody, dated at the fixed time and
// carry an explicit mode, in tar and in zip alike.
func TestArchiveEntriesAreFixed(t *testing.T) {
	_, archives := buildArchivesReal(t)
	for _, a := range archives {
		entries, err := readArchive(a)
		if err != nil {
			t.Fatalf("%s: %v", a.Name, err)
		}
		if len(entries) == 0 {
			t.Fatalf("%s is empty", a.Name)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name)
			if e.UID != 0 || e.GID != 0 || e.Owner != "" {
				t.Errorf("%s: %s is owned by %d:%d %q, want 0:0 and no name", a.Name, e.Name, e.UID, e.GID, e.Owner)
			}
			if !e.ModTime.Equal(archiveTime) {
				t.Errorf("%s: %s has time %v, want %v", a.Name, e.Name, e.ModTime, archiveTime)
			}
			wantMode := uint32(0o644)
			if rest := strings.SplitN(e.Name, "/", 2)[1]; rest == exeBase || rest == exeBase+".exe" || isExecutable(rest) {
				wantMode = 0o755
			}
			if e.Mode != wantMode {
				t.Errorf("%s: %s has mode %o, want %o", a.Name, e.Name, e.Mode, wantMode)
			}
		}
		if !sort.StringsAreSorted(names) {
			t.Errorf("%s: entries are not in path order", a.Name)
		}
		top := strings.SplitN(names[0], "/", 2)[0]
		for _, n := range names {
			if !strings.HasPrefix(n, top+"/") {
				t.Errorf("%s: %s is outside the folder %s", a.Name, n, top)
			}
		}
		if want := strings.TrimSuffix(strings.TrimSuffix(a.Name, ".zip"), ".tar.gz"); top != want {
			t.Errorf("%s: folder %q, want %q", a.Name, top, want)
		}
	}
}

func TestPlatformArchiveHoldsWhatTheReleaseLayoutNeeds(t *testing.T) {
	files, archives := buildArchivesReal(t)
	for i, a := range archives[:6] {
		entries, err := readArchive(a)
		if err != nil {
			t.Fatal(err)
		}
		tg := targets[i]
		got := map[string][]byte{}
		for _, e := range entries {
			got[strings.SplitN(e.Name, "/", 2)[1]] = e.Data
		}
		if !bytes.Equal(got[tg.exeName()], files[tg.treePath()]) {
			t.Errorf("%s: %s is not the executable of the tree", a.Name, tg.exeName())
		}
		for _, p := range []string{"LICENSE", "README.md", "schemas/judgement.schema.json"} {
			if !bytes.Equal(got[p], files[p]) {
				t.Errorf("%s: %s is missing or differs from the tree", a.Name, p)
			}
		}
		var packs, exes int
		for p := range got {
			switch {
			case strings.HasPrefix(p, "packs/"):
				packs++
			case strings.HasPrefix(p, exeBase):
				exes++
			}
		}
		if packs == 0 || exes != 1 {
			t.Errorf("%s: %d pack files and %d executables, want packs and exactly one executable", a.Name, packs, exes)
		}
	}
}

func TestPluginArchiveIsTheReleaseTree(t *testing.T) {
	files, archives := buildArchivesReal(t)
	entries, err := readArchive(archives[6])
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]byte{}
	for _, e := range entries {
		got[strings.SplitN(e.Name, "/", 2)[1]] = e.Data
	}
	if len(got) != len(files) {
		t.Errorf("plugin archive has %d files, the tree %d", len(got), len(files))
	}
	for p, data := range files {
		if !bytes.Equal(got[p], data) {
			t.Errorf("plugin archive: %s is missing or differs from the tree", p)
		}
	}
}

func TestBuildArchivesNeedsTheExecutables(t *testing.T) {
	files := buildReal(t, nil)
	if _, err := buildArchives(files, "1.0.0"); err == nil || !strings.Contains(err.Error(), "linux-amd64") {
		t.Errorf("buildArchives without executables: error %v, want one that names the system", err)
	}
	files, _ = buildArchivesReal(t)
	if _, err := buildArchives(files, "v1"); err == nil {
		t.Error("buildArchives accepted a version that is not SemVer")
	}
}

// D259: the executables of the release tree are the ones in the archives.
func TestExecutablesOfTreeAndArchivesAreIdentical(t *testing.T) {
	files, archives := buildArchivesReal(t)
	if err := verifyArchives(files, archives); err != nil {
		t.Fatalf("verifyArchives = %v, want none", err)
	}

	tampered := slices.Clone(archives)
	other := cloneFiles(files)
	other[targets[0].treePath()] = []byte("another executable")
	rebuilt, err := buildArchives(other, archiveVersion)
	if err != nil {
		t.Fatal(err)
	}
	tampered[0] = rebuilt[0]
	err = verifyArchives(files, tampered)
	if err == nil || !strings.Contains(err.Error(), targets[0].String()) {
		t.Errorf("verifyArchives with another executable: %v, want a mismatch that names %s", err, targets[0])
	}

	if err := verifyArchives(files, archives[:6]); err == nil {
		t.Error("verifyArchives accepted six archives")
	}
	broken := slices.Clone(archives)
	broken[0] = archive{Name: archives[0].Name, Data: []byte("not an archive")}
	if err := verifyArchives(files, broken); err == nil {
		t.Error("verifyArchives accepted an archive that cannot be read")
	}
}

func cloneFiles(m map[string][]byte) map[string][]byte {
	out := make(map[string][]byte, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func TestSHA256Sums(t *testing.T) {
	archives := []archive{{Name: "b.zip", Data: []byte("two")}, {Name: "a.tar.gz", Data: []byte("one")}}
	sum := func(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
	want := sum("one") + "  a.tar.gz\n" + sum("two") + "  b.zip\n"
	if got := sha256sums(archives); got != want {
		t.Errorf("sha256sums = %q, want %q", got, want)
	}
	if archives[0].Name != "b.zip" {
		t.Error("sha256sums reordered its argument")
	}
}

func TestArchiveTimeIsFixed(t *testing.T) {
	if want := time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC); !archiveTime.Equal(want) {
		t.Errorf("archiveTime = %v, want %v", archiveTime, want)
	}
}

// extractGo unpacks a zip the way an extractor that honours the stored mode
// does, and returns the folder holding the files, without the top folder.
func extractGo(t *testing.T, a archive) string {
	t.Helper()
	entries, err := readArchive(a)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, e := range entries {
		_, rest, _ := strings.Cut(e.Name, "/")
		full := filepath.Join(dir, filepath.FromSlash(rest))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, e.Data, os.FileMode(e.Mode)); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(full, os.FileMode(e.Mode)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// extractUnzip unpacks it with unzip, which the release workflow uses.
func extractUnzip(t *testing.T, a archive) string {
	t.Helper()
	zipFile := filepath.Join(t.TempDir(), a.Name)
	if err := os.WriteFile(zipFile, a.Data, 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if out, err := exec.Command("unzip", "-q", zipFile, "-d", dir).CombinedOutput(); err != nil {
		t.Fatalf("unzip: %v\n%s", err, out)
	}
	top, err := os.ReadDir(dir)
	if err != nil || len(top) != 1 {
		t.Fatalf("unzip wrote %v, %v, want one folder", top, err)
	}
	return filepath.Join(dir, top[0].Name())
}

// The release commit is built from the plugin archive: after the archive is
// unpacked, git must see 100755 on both launchers and the six executables and
// 100644 on everything else.
func TestPluginArchiveKeepsTheModesThroughGit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	files, archives := buildArchivesReal(t)
	plugin := archives[len(archives)-1]
	if !strings.HasSuffix(plugin.Name, ".zip") {
		t.Fatalf("the plugin archive is %s, want a zip", plugin.Name)
	}
	extractors := map[string]func(*testing.T, archive) string{"entries": extractGo}
	if _, err := exec.LookPath("unzip"); err == nil {
		extractors["unzip"] = extractUnzip
	}
	for name, extract := range extractors {
		t.Run(name, func(t *testing.T) {
			dir := extract(t, plugin)
			for _, args := range [][]string{{"init", "--quiet"}, {"add", "--all"}} {
				if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
			}
			out, err := exec.Command("git", "-C", dir, "ls-files", "--stage").Output()
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]string{}
			for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
				meta, path, _ := strings.Cut(line, "\t")
				got[path] = strings.Fields(meta)[0]
			}
			if len(got) != len(files) {
				t.Errorf("git sees %d files, the tree has %d", len(got), len(files))
			}
			var exec755 int
			for p := range files {
				if got[p] != gitMode(p) {
					t.Errorf("%s: git mode %s, want %s", p, got[p], gitMode(p))
				}
				if got[p] == "100755" {
					exec755++
				}
			}
			if exec755 != 8 {
				t.Errorf("%d files at 100755, want 8: both launchers and the six executables", exec755)
			}
		})
	}
}
