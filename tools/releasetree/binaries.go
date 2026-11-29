package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// exeBase is the name of the executable, without the extension of a system.
const exeBase = "agent-code-review"

// target is a system the executable is built for.
type target struct{ OS, Arch string }

// targets are the six systems of a release, in the order of the archives.
var targets = []target{
	{"linux", "amd64"}, {"linux", "arm64"},
	{"darwin", "amd64"}, {"darwin", "arm64"},
	{"windows", "amd64"}, {"windows", "arm64"},
}

func (t target) String() string { return t.OS + "-" + t.Arch }

// exeName is the file name of the executable on the system.
func (t target) exeName() string {
	if t.OS == "windows" {
		return exeBase + ".exe"
	}
	return exeBase
}

// treePath is where the launcher of bin/ looks for the executable.
func (t target) treePath() string { return launcherTreeDir + t.String() + "/" + t.exeName() }

// isExecutable reports whether the file at path of the tree has git mode
// 100755: the shell launcher and the executables.
func isExecutable(path string) bool {
	for _, l := range launchers {
		if l.Executable && path == launcherTreeDir+l.Name {
			return true
		}
	}
	for _, t := range targets {
		if path == t.treePath() {
			return true
		}
	}
	return false
}

// readBinaries reads the executables of a build from dir, one folder per
// system, <os>-<arch>/agent-code-review[.exe], keyed by their path in the tree.
// All six must be there.
func readBinaries(dir string) (map[string][]byte, error) {
	out := map[string][]byte{}
	var missing []string
	for _, t := range targets {
		data, err := os.ReadFile(filepath.Join(dir, t.String(), t.exeName()))
		switch {
		case errors.Is(err, os.ErrNotExist):
			missing = append(missing, t.String())
		case err != nil:
			return nil, err
		default:
			out[t.treePath()] = data
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("no executable in %s for %s", dir, strings.Join(missing, ", "))
	}
	return out, nil
}

// addBinaries puts the executables in the tree, byte for byte. It takes exactly
// the six of targets, none of them empty.
func addBinaries(files map[string][]byte, bins map[string][]byte) error {
	want := map[string]bool{}
	for _, t := range targets {
		want[t.treePath()] = true
	}
	var problems []string
	for _, p := range sortedKeys(bins) {
		if !want[p] {
			problems = append(problems, p+": not an executable of a supported system")
		}
	}
	for _, t := range targets {
		switch data, ok := bins[t.treePath()]; {
		case !ok:
			problems = append(problems, t.String()+": no executable")
		case len(data) == 0:
			problems = append(problems, t.String()+": the executable is empty")
		}
	}
	if len(problems) > 0 {
		return errors.New("executables: " + strings.Join(problems, "; "))
	}
	for p, data := range bins {
		files[p] = data
	}
	return nil
}

// checkManifestVersions reports every manifest whose version is not v: the
// same string must be in all of them.
func checkManifestVersions(files map[string][]byte, v string) error {
	var problems []string
	seen := map[string]bool{}
	for _, h := range hosts {
		if seen[h.Manifest] {
			continue
		}
		seen[h.Manifest] = true
		m, ok := manifestJSON(files, h.Manifest, func(p string, msgs ...string) {
			problems = append(problems, p+": "+strings.Join(msgs, "; "))
		})
		if !ok {
			continue
		}
		if got, _ := m["version"].(string); got != v {
			problems = append(problems, fmt.Sprintf("%s: version %q, want %q", h.Manifest, got, v))
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "\n"))
	}
	return nil
}
