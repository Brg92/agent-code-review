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
	"strings"
	"testing"
)

// repoRoot is the module root, relative to this package's test directory.
var repoRoot = filepath.Join("..", "..")

func runTool(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestAllTargets(t *testing.T) {
	var got []string
	for _, tg := range allTargets {
		got = append(got, tg.String())
	}
	want := []string{"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64", "windows/amd64", "windows/arm64"}
	if !slices.Equal(got, want) {
		t.Errorf("allTargets = %v, want %v", got, want)
	}
	if (target{"windows", "arm64"}).exeName() != "agent-code-review.exe" || (target{"darwin", "arm64"}).exeName() != "agent-code-review" {
		t.Error("only the Windows executable has an extension")
	}
}

func TestBuildCommand(t *testing.T) {
	args := buildArgs("1.2.3-beta.4", "out/agent-code-review")
	want := []string{
		"build", "-trimpath", "-buildvcs=false",
		"-ldflags", "-s -w -X github.com/Brg92/agent-code-review/internal/version.Version=1.2.3-beta.4",
		"-o", "out/agent-code-review", "./cmd/agent-code-review",
	}
	if !slices.Equal(args, want) {
		t.Errorf("buildArgs = %q\nwant       %q", args, want)
	}

	env := buildEnv([]string{"PATH=/bin", "GOOS=plan9", "CGO_ENABLED=1", "GOFLAGS=-mod=mod", "GOARCH=386"}, target{"linux", "arm64"})
	for _, w := range []string{"PATH=/bin", "CGO_ENABLED=0", "GOOS=linux", "GOARCH=arm64", "GOFLAGS="} {
		if !slices.Contains(env, w) {
			t.Errorf("buildEnv = %q, want it to hold %s", env, w)
		}
	}
	for _, bad := range []string{"GOOS=plan9", "CGO_ENABLED=1", "GOARCH=386", "GOFLAGS=-mod=mod"} {
		if slices.Contains(env, bad) {
			t.Errorf("buildEnv = %q, must not hold %s", env, bad)
		}
	}
}

func TestCheckBuildInfo(t *testing.T) {
	const good = "agent-code-review: go1.27.3\n\tpath\tgithub.com/Brg92/agent-code-review/cmd/agent-code-review\n" +
		"\tbuild\t-buildmode=exe\n\tbuild\t-compiler=gc\n\tbuild\t-trimpath=true\n" +
		"\tbuild\tCGO_ENABLED=0\n\tbuild\tGOARCH=arm64\n\tbuild\tGOOS=linux\n"
	if err := checkBuildInfo(good); err != nil {
		t.Errorf("checkBuildInfo(good) = %v, want none", err)
	}
	for name, info := range map[string]string{
		"no trimpath": strings.Replace(good, "-trimpath=true", "-trimpath=false", 1),
		"cgo":         strings.Replace(good, "CGO_ENABLED=0", "CGO_ENABLED=1", 1),
		"vcs stamped": good + "\tbuild\tvcs.revision=abc\n",
		"empty":       "",
	} {
		t.Run(name, func(t *testing.T) {
			if err := checkBuildInfo(info); err == nil {
				t.Errorf("checkBuildInfo accepted %s", name)
			}
		})
	}
}

// -ldflags -s -w leaves the version out of the build information, so it is
// looked for in the executable itself.
func TestCheckEmbedded(t *testing.T) {
	with := func(v string) []byte { return []byte("\x00\x01data " + v + "\x00more") }
	if err := checkEmbedded(with("1.2.3"), "1.2.3"); err != nil {
		t.Errorf("checkEmbedded(1.2.3) = %v, want none", err)
	}
	if err := checkEmbedded(with("1.2.4"), "1.2.3"); err == nil {
		t.Error("checkEmbedded accepted another version")
	}
}

func TestCheckVersion(t *testing.T) {
	for _, v := range []string{"1.0.0", "0.9.0-beta.1", "0.0.0-dev"} {
		if err := checkVersion(v); err != nil {
			t.Errorf("checkVersion(%q) = %v, want none", v, err)
		}
	}
	for _, v := range []string{"", "v1.0.0", "1.0", "1.0.0+sha.abc", "1.0.0 -X x=y", "1.0.0\"; rm"} {
		if err := checkVersion(v); err == nil {
			t.Errorf("checkVersion(%q) = nil, want an error", v)
		}
	}
}

func TestUsage(t *testing.T) {
	for name, args := range map[string][]string{
		"no output":   {"-version", "1.0.0"},
		"no version":  {"-out", "x"},
		"bad version": {"-out", "x", "-version", "one"},
		"argument":    {"-out", "x", "-version", "1.0.0", "extra"},
		"unknown":     {"-bogus"},
	} {
		t.Run(name, func(t *testing.T) {
			if code, _, stderr := runTool(t, args...); code != 2 || stderr == "" {
				t.Errorf("exit %d, stderr %q, want 2 and a message", code, stderr)
			}
		})
	}
	if code, _, _ := runTool(t, "-h"); code != 0 {
		t.Errorf("-h: exit %d, want 0", code)
	}
}

func TestRefusesAnOccupiedDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runTool(t, "-src", repoRoot, "-out", dir, "-version", "1.0.0"); code != 1 || !strings.Contains(stderr, "not empty") {
		t.Errorf("exit %d, stderr %q, want 1 and a refusal", code, stderr)
	}
}

func fileDigest(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// A real build of this system's target, twice: the executables are the same
// byte for byte, report the version and carry the fixed time. CI builds all six.
func TestRealBuildIsReproducibleAndReportsItsVersion(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the executable")
	}
	host := target{runtime.GOOS, runtime.GOARCH}
	if !slices.Contains(allTargets, host) {
		t.Skipf("%s is not a release target", host)
	}
	old := allTargets
	allTargets = []target{host}
	defer func() { allTargets = old }()

	const version = "0.9.0-beta.1"
	var digests [2]string
	var exes [2]string
	for i := range digests {
		out := filepath.Join(t.TempDir(), "bins")
		code, stdout, stderr := runTool(t, "-src", repoRoot, "-out", out, "-version", version)
		if code != 0 {
			t.Fatalf("build %d: exit %d, stderr %q", i, code, stderr)
		}
		exes[i] = filepath.Join(out, host.OS+"-"+host.Arch, host.exeName())
		digests[i] = fileDigest(t, exes[i])
		if !strings.Contains(stdout, digests[i]) {
			t.Errorf("stdout = %q, want the sha256 %s", stdout, digests[i])
		}
		info, err := os.Stat(exes[i])
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(fixedTime) {
			t.Errorf("executable has time %v, want %v", info.ModTime(), fixedTime)
		}
	}
	if digests[0] != digests[1] {
		t.Errorf("two builds of the same inputs differ: %s and %s", digests[0], digests[1])
	}

	// No shell: the executable is started directly, with separate arguments.
	got, err := exec.Command(exes[0], "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != version {
		t.Errorf("version = %q, want %q", got, version)
	}
}
