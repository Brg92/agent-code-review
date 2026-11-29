package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// archiveTime dates every entry of every archive: the earliest time a zip can
// hold. It never depends on the clock, the checkout or the system.
var archiveTime = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

// archive is a file of the release: its name and its bytes.
type archive struct {
	Name string
	Data []byte
}

// item is a file to put in an archive. Exec gives it mode 0755, else 0644.
type item struct {
	Path string
	Data []byte
	Exec bool
}

// platformBase and pluginBase are the names of the archives without their
// extension, which are also the folder everything in them is under, so that an
// archive does not unpack into the current directory.
func platformBase(version string, t target) string {
	return exeBase + "_" + version + "_" + t.OS + "_" + t.Arch
}

func pluginBase(version string) string { return exeBase + "-plugin_" + version }

// buildArchives returns the seven archives of a release, in the order of the
// targets and the plugin last: one per system with the executable, the packs,
// the schemas, the licence and the README, laid out as docs/runtime-layout.md
// describes for a release archive, and one zip of the whole release tree,
// agent-code-review-plugin_<version>.zip, from which the release branch is
// built. Linux and macOS get tar.gz, Windows zip. Every entry keeps an explicit
// mode, 0755 for the executables and both launchers. Equal inputs give equal
// bytes.
func buildArchives(files map[string][]byte, version string) ([]archive, error) {
	if _, err := releaseVersion(version); err != nil {
		return nil, err
	}
	var out []archive
	for _, t := range targets {
		exe, ok := files[t.treePath()]
		if !ok {
			return nil, fmt.Errorf("the tree has no executable for %s", t)
		}
		items := []item{{Path: t.exeName(), Data: exe, Exec: true}}
		for _, p := range sortedKeys(files) {
			if strings.HasPrefix(p, "packs/") || strings.HasPrefix(p, "schemas/") || p == "LICENSE" || p == "README.md" {
				items = append(items, item{Path: p, Data: files[p]})
			}
		}
		base := platformBase(version, t)
		a, err := writeArchive(base, t.OS == "windows", items)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	var items []item
	for _, p := range sortedKeys(files) {
		items = append(items, item{Path: p, Data: files[p], Exec: isExecutable(p)})
	}
	a, err := writeArchive(pluginBase(version), true, items)
	if err != nil {
		return nil, err
	}
	return append(out, a), nil
}

// writeArchive packs items, in path order, below the folder base.
func writeArchive(base string, asZip bool, items []item) (archive, error) {
	sort.Slice(items, func(i, j int) bool { return items[i].Path < items[j].Path })
	var buf bytes.Buffer
	var err error
	if asZip {
		err = writeZip(&buf, base, items)
	} else {
		err = writeTarGz(&buf, base, items)
	}
	if err != nil {
		return archive{}, fmt.Errorf("%s: %w", base, err)
	}
	ext := ".tar.gz"
	if asZip {
		ext = ".zip"
	}
	return archive{Name: base + ext, Data: buf.Bytes()}, nil
}

func entryMode(it item) int64 {
	if it.Exec {
		return 0o755
	}
	return 0o644
}

func writeTarGz(w io.Writer, base string, items []item) error {
	gz, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(gz)
	for _, it := range items {
		h := &tar.Header{
			Typeflag: tar.TypeReg,
			Name:     base + "/" + it.Path,
			Mode:     entryMode(it),
			Size:     int64(len(it.Data)),
			ModTime:  archiveTime,
		}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if _, err := tw.Write(it.Data); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func writeZip(w io.Writer, base string, items []item) error {
	zw := zip.NewWriter(w)
	for _, it := range items {
		h := &zip.FileHeader{Name: base + "/" + it.Path, Method: zip.Deflate, Modified: archiveTime}
		h.SetMode(0o644)
		if it.Exec {
			h.SetMode(0o755)
		}
		fw, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		if _, err := fw.Write(it.Data); err != nil {
			return err
		}
	}
	return zw.Close()
}

// entry is a file read back from an archive.
type entry struct {
	Name     string
	Mode     uint32
	UID, GID int
	Owner    string
	ModTime  time.Time
	Data     []byte
}

// readArchive reads every file of an archive, in the order they are stored.
func readArchive(a archive) ([]entry, error) {
	if strings.HasSuffix(a.Name, ".zip") {
		return readZip(a.Data)
	}
	return readTarGz(a.Data)
}

func readTarGz(data []byte) ([]entry, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	var out []entry
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			return nil, err
		}
		out = append(out, entry{
			Name: h.Name, Mode: uint32(h.Mode), UID: h.Uid, GID: h.Gid,
			Owner: h.Uname + h.Gname, ModTime: h.ModTime, Data: body,
		})
	}
}

func readZip(data []byte) ([]entry, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	var out []entry
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, err
		}
		out = append(out, entry{Name: f.Name, Mode: uint32(f.Mode().Perm()), ModTime: f.Modified, Data: body})
	}
	return out, nil
}

// sha256sums is the content of SHA256SUMS: one line per archive in name order,
// "<hex>  <name>", which `sha256sum -c` reads.
func sha256sums(archives []archive) string {
	sorted := append([]archive(nil), archives...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	var b strings.Builder
	for _, a := range sorted {
		sum := sha256.Sum256(a.Data)
		fmt.Fprintf(&b, "%s  %s\n", hex.EncodeToString(sum[:]), a.Name)
	}
	return b.String()
}

// verifyArchives reads the archives back and checks that the executable of
// every system, in its archive and in the plugin archive, is byte for byte the
// one in the release tree, which is the one that is committed to the release
// branch. It returns every difference at once.
func verifyArchives(files map[string][]byte, archives []archive) error {
	if len(archives) != len(targets)+1 {
		return fmt.Errorf("%d archives, want %d", len(archives), len(targets)+1)
	}
	digest := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	var problems []string
	for i, a := range archives {
		entries, err := readArchive(a)
		if err != nil {
			problems = append(problems, a.Name+": "+err.Error())
			continue
		}
		found := map[string]string{}
		for _, e := range entries {
			if _, rest, ok := strings.Cut(e.Name, "/"); ok {
				found[rest] = digest(e.Data)
			}
		}
		for j, t := range targets {
			path, inArchive := t.exeName(), i == j
			if i == len(targets) {
				path, inArchive = t.treePath(), true
			}
			if !inArchive {
				continue
			}
			want := digest(files[t.treePath()])
			if got, ok := found[path]; !ok || got != want {
				problems = append(problems, fmt.Sprintf("%s: the executable for %s is not the one of the release tree", a.Name, t))
			}
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "\n"))
	}
	return nil
}
