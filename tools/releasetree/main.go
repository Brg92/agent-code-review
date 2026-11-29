// Command releasetree writes the tree of the release branch: the manifests of
// every host with the version injected, one agent per host translated from the
// neutral source, the skills, the packs, the schemas, the licence and the
// README and the two launchers of bin/, restricted to
// docs/release-allowlist.txt. It builds no executable: those come from
// tools/releasebuild through -binaries. It is a development tool and never
// ships.
//
// Usage:
//
//	go run ./tools/releasetree -tag v<semver>
//	go run ./tools/releasetree -out <dir> [-src <repository>] [-version <semver>] [-digest <file>] [-modes <file>] [-binaries <dir> [-archives <dir>]]
//
// <dir> must not exist or be empty. The version defaults to 0.0.0-dev. The
// output is the same, byte for byte, on every run and every system; the
// last line printed ends with the SHA-256 of the tree, to compare runs, and
// -digest writes it alone to a file once the tree is written. -modes writes
// the git mode of every file, "100755 bin/agent-code-review" for the
// executable launcher and the executables and 100644 for the rest, for whoever
// builds the commit on a file system without an executable bit. The
// optional MCP server entry of the hosts is not reachable from the command
// line: it is never part of a release.
//
// -binaries <dir> adds the six executables of a build, <dir>/<os>-<arch>/
// agent-code-review[.exe] as tools/releasebuild writes them, to the tree.
// -archives <dir> then writes the seven archives of the release and SHA256SUMS
// there, after checking that the executables of the archives are the ones of
// the tree; it needs -binaries and a version that is a release version (SemVer
// without build metadata). The archives are the same, byte for byte, for the
// same inputs and the same Go release.
//
// -tag v<semver> alone checks a release tag and prints "version=<semver>" and
// "prerelease=<true|false>", one per line, for the release workflow.
//
// Exit codes: 0 the tree was written, 1 it could not be built or written,
// 2 usage error.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const usage = "usage: releasetree -tag v<semver>\n       releasetree -out <dir> [-src <repository>] [-version <semver>] [-digest <file>] [-modes <file>] [-binaries <dir> [-archives <dir>]]\n"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fl := flag.NewFlagSet("releasetree", flag.ContinueOnError)
	fl.SetOutput(stderr)
	src := fl.String("src", ".", "root of the repository")
	out := fl.String("out", "", "directory to write the tree to; it must not exist or be empty")
	version := fl.String("version", "0.0.0-dev", "SemVer string put in every manifest")
	digest := fl.String("digest", "", "file to write the SHA-256 of the tree to, as one line")
	modes := fl.String("modes", "", "file to write the git mode and path of every file to, one per line")
	tag := fl.String("tag", "", "print the version of a release tag, v<semver>, and whether it is a pre-release, as lines of $GITHUB_OUTPUT; nothing else is done")
	binaries := fl.String("binaries", "", "directory with the executables, <os>-<arch>/agent-code-review[.exe], to put in the tree")
	archives := fl.String("archives", "", "directory to write the seven archives and SHA256SUMS to; needs -binaries")
	if err := fl.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *tag != "" {
		return runTag(*tag, *out != "" || fl.NArg() > 0, stdout, stderr)
	}
	if *out == "" || fl.NArg() > 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	if !validVersion(*version) {
		fmt.Fprintf(stderr, "releasetree: version %q is not a SemVer string\n", *version)
		return 2
	}
	if *archives != "" {
		if *binaries == "" {
			fmt.Fprint(stderr, "releasetree: -archives needs -binaries\n")
			return 2
		}
		if _, err := releaseVersion(*version); err != nil {
			fmt.Fprintf(stderr, "releasetree: %v\n", err)
			return 2
		}
	}

	root := os.DirFS(*src)
	allowlist, err := readAllowlist(root)
	if err != nil {
		fmt.Fprintf(stderr, "releasetree: %v\n", err)
		return 1
	}
	o := options{Src: root, Version: *version, Allowlist: allowlist}
	if *binaries != "" {
		if o.Binaries, err = readBinaries(*binaries); err != nil {
			fmt.Fprintf(stderr, "releasetree: %v\n", err)
			return 1
		}
	}
	if *archives != "" {
		if err := checkEmptyDir(*archives); err != nil {
			fmt.Fprintf(stderr, "releasetree: %v\n", err)
			return 1
		}
	}
	files, err := buildTree(o)
	if err != nil {
		fmt.Fprintf(stderr, "releasetree: %v\n", err)
		return 1
	}
	if err := writeTree(*out, files); err != nil {
		fmt.Fprintf(stderr, "releasetree: %v\n", err)
		return 1
	}
	sum := treeDigest(files)
	if *digest != "" {
		if err := os.WriteFile(*digest, []byte(sum+"\n"), 0o644); err != nil {
			fmt.Fprintf(stderr, "releasetree: %v\n", err)
			return 1
		}
	}
	if *modes != "" {
		if err := os.WriteFile(*modes, []byte(treeModes(files)), 0o644); err != nil {
			fmt.Fprintf(stderr, "releasetree: %v\n", err)
			return 1
		}
	}
	fmt.Fprintf(stdout, "wrote %d files, version %s, to %s, sha256 %s\n", len(files), *version, *out, sum)
	if *archives != "" {
		if err := writeArchives(stdout, *archives, files, *version); err != nil {
			fmt.Fprintf(stderr, "releasetree: %v\n", err)
			return 1
		}
	}
	return 0
}

// writeArchives builds the archives of the tree, checks them against it and
// writes them and SHA256SUMS to dir, listing each with its size.
func writeArchives(stdout io.Writer, dir string, files map[string][]byte, version string) error {
	built, err := buildArchives(files, version)
	if err != nil {
		return err
	}
	if err := verifyArchives(files, built); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, a := range built {
		if err := os.WriteFile(filepath.Join(dir, a.Name), a.Data, 0o644); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "archive %s %d bytes\n", a.Name, len(a.Data))
	}
	return os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sha256sums(built)), 0o644)
}

// runTag checks a release tag and prints what the release workflow needs from
// it. It takes no other option.
func runTag(tag string, others bool, stdout, stderr io.Writer) int {
	if others {
		fmt.Fprint(stderr, "releasetree: -tag takes no other option\n")
		return 2
	}
	v, err := tagVersion(tag)
	if err != nil {
		fmt.Fprintf(stderr, "releasetree: %v\n", err)
		return 2
	}
	pre, _ := releaseVersion(v) // tagVersion has checked it
	fmt.Fprintf(stdout, "version=%s\nprerelease=%t\n", v, pre)
	return 0
}
