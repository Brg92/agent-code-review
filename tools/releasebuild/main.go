// Command releasebuild builds the six executables of a release, one per
// system, the way a release is built: CGO_ENABLED=0, -trimpath,
// -buildvcs=false, the version injected with -ldflags and the file dated at a
// fixed time. It then reads the build information of each executable back and
// checks it, so that the version in the binary is the one asked for. It is a
// development tool and never ships.
//
// Usage:
//
//	go run ./tools/releasebuild -out <dir> -version <semver> [-src <repository>]
//
// <dir> must not exist or be empty; it gets <os>-<arch>/agent-code-review[.exe]
// for linux, darwin and windows on amd64 and arm64, which is what
// tools/releasetree -binaries reads. One line per executable is printed,
// "<sha256>  <path>". The version is SemVer without build metadata. Two builds
// of the same sources with the same Go release give the same bytes.
// Exit codes: 0 built, 1 a build or a check failed, 2 usage error.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Brg92/agent-code-review/internal/version"
)

const (
	usage       = "usage: releasebuild -out <dir> -version <semver> [-src <repository>]\n"
	exeBase     = "agent-code-review"
	versionVar  = "github.com/Brg92/agent-code-review/internal/version.Version"
	mainPackage = "./cmd/agent-code-review"
)

// fixedTime dates every executable; it is the time of the archives too.
var fixedTime = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

type target struct{ OS, Arch string }

func (t target) String() string { return t.OS + "/" + t.Arch }

func (t target) exeName() string {
	if t.OS == "windows" {
		return exeBase + ".exe"
	}
	return exeBase
}

// allTargets are the six systems of a release. Tests narrow it to this system.
var allTargets = []target{
	{"linux", "amd64"}, {"linux", "arm64"},
	{"darwin", "amd64"}, {"darwin", "arm64"},
	{"windows", "amd64"}, {"windows", "arm64"},
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fl := flag.NewFlagSet("releasebuild", flag.ContinueOnError)
	fl.SetOutput(stderr)
	src := fl.String("src", ".", "root of the repository")
	out := fl.String("out", "", "directory to write the executables to; it must not exist or be empty")
	ver := fl.String("version", "", "SemVer string of the release, without build metadata")
	if err := fl.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *out == "" || *ver == "" || fl.NArg() > 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	if err := checkVersion(*ver); err != nil {
		fmt.Fprintf(stderr, "releasebuild: %v\n", err)
		return 2
	}
	if err := buildAll(stdout, *src, *out, *ver); err != nil {
		fmt.Fprintf(stderr, "releasebuild: %v\n", err)
		return 1
	}
	return 0
}

// checkVersion accepts a SemVer string without build metadata. It also keeps
// anything that could change the meaning of the -ldflags argument out.
func checkVersion(v string) error {
	if !version.IsValidSemVer(v) {
		return fmt.Errorf("version %q is not a SemVer string", v)
	}
	if strings.Contains(v, "+") {
		return fmt.Errorf("version %q has build metadata, which a release does not take", v)
	}
	return nil
}

// buildArgs are the arguments of `go build` for one executable.
func buildArgs(v, out string) []string {
	return []string{
		"build", "-trimpath", "-buildvcs=false",
		"-ldflags", "-s -w -X " + versionVar + "=" + v,
		"-o", out, mainPackage,
	}
}

// buildEnv is the environment of one build: the one given, minus everything
// that changes what is built, plus the target and no cgo.
func buildEnv(base []string, t target) []string {
	drop := map[string]bool{"GOOS": true, "GOARCH": true, "CGO_ENABLED": true, "GOFLAGS": true, "GOAMD64": true, "GOARM64": true}
	var env []string
	for _, kv := range base {
		if name, _, _ := strings.Cut(kv, "="); !drop[name] {
			env = append(env, kv)
		}
	}
	return append(env, "CGO_ENABLED=0", "GOOS="+t.OS, "GOARCH="+t.Arch, "GOFLAGS=")
}

// checkBuildInfo checks the output of `go version -m` of an executable: it
// was built with -trimpath and without cgo, and no version control information
// is in it.
func checkBuildInfo(info string) error {
	var problems []string
	for _, want := range []string{"-trimpath=true", "CGO_ENABLED=0"} {
		if !strings.Contains(info, want) {
			problems = append(problems, "the build information has no "+want)
		}
	}
	if strings.Contains(info, "vcs.") {
		problems = append(problems, "the build information holds version control data")
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

// checkEmbedded checks that the version is in the executable. The build
// information does not record the -ldflags of a build with -s -w, so this is
// the check for the systems this one cannot run; the executable of this system
// is also run, see checkRuns. The default version stays in the file as an unused
// literal, so its presence says nothing.
func checkEmbedded(exe []byte, v string) error {
	if !bytes.Contains(exe, []byte(v)) {
		return fmt.Errorf("the version %s is not in the executable", v)
	}
	return nil
}

func buildAll(stdout io.Writer, src, out, v string) error {
	entries, err := os.ReadDir(out)
	switch {
	case err == nil && len(entries) > 0:
		return fmt.Errorf("%s is not empty", out)
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return err
	}
	absOut, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	for _, t := range allTargets {
		rel := t.OS + "-" + t.Arch + "/" + t.exeName()
		exe := filepath.Join(absOut, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
			return err
		}
		if err := goCommand(src, buildEnv(os.Environ(), t), buildArgs(v, exe)...); err != nil {
			return fmt.Errorf("%s: %w", t, err)
		}
		if err := os.Chtimes(exe, fixedTime, fixedTime); err != nil {
			return err
		}
		info, err := goOutput(src, os.Environ(), "version", "-m", exe)
		if err != nil {
			return fmt.Errorf("%s: %w", t, err)
		}
		if err := checkBuildInfo(info); err != nil {
			return fmt.Errorf("%s: %w", t, err)
		}
		data, err := os.ReadFile(exe)
		if err != nil {
			return err
		}
		if err := checkEmbedded(data, v); err != nil {
			return fmt.Errorf("%s: %w", t, err)
		}
		if t.OS == runtime.GOOS && t.Arch == runtime.GOARCH {
			if err := checkRuns(exe, v); err != nil {
				return fmt.Errorf("%s: %w", t, err)
			}
		}
		sum := sha256.Sum256(data)
		fmt.Fprintf(stdout, "%s  %s\n", hex.EncodeToString(sum[:]), rel)
	}
	return nil
}

// checkRuns starts the executable, with no shell, and checks what `version`
// prints.
func checkRuns(exe, v string) error {
	got, err := exec.Command(exe, "version").Output()
	if err != nil {
		return fmt.Errorf("%s version: %w", filepath.Base(exe), err)
	}
	if strings.TrimSpace(string(got)) != v {
		return fmt.Errorf("the executable prints version %q, want %q", strings.TrimSpace(string(got)), v)
	}
	return nil
}

// goCommand runs `go` with separate arguments, never through a shell.
func goCommand(dir string, env []string, args ...string) error {
	_, err := goOutput(dir, env, args...)
	return err
}

func goOutput(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("go %s: %w\n%s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}
