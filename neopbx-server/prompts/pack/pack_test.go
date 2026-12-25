package pack

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sample(version string) (*Manifest, map[string][]byte) {
	m := &Manifest{
		Format: Format, Kind: KindPrompts, Name: "de-test", Version: version, Language: "de",
		Formats: []string{"ulaw", "sln16"},
		Sounds: []Sound{
			{ID: "say.number.2", Key: "say.number.2", Text: "zwei", DurationMS: 300},
			{ID: "general.goodbye", Key: "general.goodbye", Text: "Auf Wiederhören.", DurationMS: 900},
		},
	}
	files := map[string][]byte{"NOTICE.md": []byte("test\n")}
	for _, s := range m.Sounds {
		for _, f := range m.Formats {
			files[m.FilePath(s.ID, f)] = []byte(s.ID + "." + f)
		}
	}
	return m, files
}

func archive(t *testing.T, version string) []byte {
	t.Helper()
	m, files := sample(version)
	var b bytes.Buffer
	if err := Write(&b, m, files); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestArchivesAreTheSameForTheSameFiles(t *testing.T) {
	a, b := archive(t, "0123456789ab"), archive(t, "0123456789ab")
	if !bytes.Equal(a, b) {
		t.Fatal("two archives of the same files differ")
	}
	m, files, err := Read(bytes.NewReader(a))
	if err != nil {
		t.Fatal(err)
	}
	// Sorted by id, with the checksums filled in
	if m.Sounds[0].ID != "general.goodbye" || m.Sounds[1].Files["ulaw"].SHA256 != Hash([]byte("say.number.2.ulaw")) {
		t.Errorf("manifest %+v", m.Sounds)
	}
	if string(files["sounds/say/number/2.sln16"]) != "say.number.2.sln16" {
		t.Errorf("files %v", files)
	}
	if name, err := Peek(bytes.NewReader(a)); err != nil || name != "de-test-0123456789ab" {
		t.Errorf("Peek: %q %v", name, err)
	}
}

// rewrite changes the entries of an archive.
func rewrite(t *testing.T, a []byte, change func(name string, data []byte) (string, []byte, bool), extra map[string][]byte) []byte {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(a))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	tw := tar.NewWriter(zw)
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		var data bytes.Buffer
		_, _ = data.ReadFrom(tr)
		name, body, keep := change(h.Name, data.Bytes())
		if !keep {
			continue
		}
		h.Name, h.Size = name, int64(len(body))
		if h.Typeflag == tar.TypeDir {
			h.Size = 0
		}
		_ = tw.WriteHeader(h)
		_, _ = tw.Write(body)
	}
	for name, body := range extra {
		_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0o644, Size: int64(len(body))})
		_, _ = tw.Write(body)
	}
	_ = tw.Close()
	_ = zw.Close()
	return out.Bytes()
}

func TestReadRefusesBrokenArchives(t *testing.T) {
	good := archive(t, "0123456789ab")
	same := func(n string, d []byte) (string, []byte, bool) { return n, d, true }
	for name, bad := range map[string][]byte{
		"a changed sound": rewrite(t, good, func(n string, d []byte) (string, []byte, bool) {
			if strings.HasSuffix(n, "goodbye.ulaw") {
				// The same size, so only the checksum tells
				changed := bytes.Clone(d)
				changed[0] ^= 0xff
				return n, changed, true
			}
			return n, d, true
		}, nil),
		"a missing sound": rewrite(t, good, func(n string, d []byte) (string, []byte, bool) {
			return n, d, !strings.HasSuffix(n, "goodbye.sln16")
		}, nil),
		"a file the manifest does not name": rewrite(t, good, same, map[string][]byte{"de-test-0123456789ab/sounds/extra.ulaw": []byte("x")}),
		"a path out of the folder":          rewrite(t, good, same, map[string][]byte{"de-test-0123456789ab/../../etc/x": []byte("x")}),
		"a second folder":                   rewrite(t, good, same, map[string][]byte{"other/x": []byte("x")}),
		"a folder of another version": rewrite(t, good, func(n string, d []byte) (string, []byte, bool) {
			return strings.Replace(n, "0123456789ab", "ffffffffffff", 1), d, true
		}, nil),
		"not gzip": []byte("plain text"),
	} {
		if _, _, err := Read(bytes.NewReader(bad)); !errors.Is(err, ErrArchive) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A link is refused
	withLink := rewrite(t, good, func(n string, d []byte) (string, []byte, bool) { return n, d, true }, nil)
	gz, _ := gzip.NewReader(bytes.NewReader(withLink))
	_ = gz
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	tw := tar.NewWriter(zw)
	_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeSymlink, Name: "de-test-0123456789ab/sounds/x.ulaw", Linkname: "/etc/passwd"})
	_ = tw.Close()
	_ = zw.Close()
	if _, _, err := Read(bytes.NewReader(out.Bytes())); !errors.Is(err, ErrArchive) {
		t.Errorf("a link: %v", err)
	}
}

func TestManifestCheck(t *testing.T) {
	m, files := sample("0123456789ab")
	var b bytes.Buffer
	if err := Write(&b, m, files); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(m *Manifest){
		"version":         func(m *Manifest) { m.Version = "1" },
		"kind":            func(m *Manifest) { m.Kind = "video" },
		"duration":        func(m *Manifest) { m.Sounds[0].DurationMS = 0 },
		"id":              func(m *Manifest) { m.Sounds[0].ID = "../x" },
		"unsorted":        func(m *Manifest) { m.Sounds[0], m.Sounds[1] = m.Sounds[1], m.Sounds[0] },
		"format missing":  func(m *Manifest) { delete(m.Sounds[0].Files, "ulaw") },
		"no language":     func(m *Manifest) { m.Language = "" },
		"bad file digest": func(m *Manifest) { m.Sounds[1].Files["ulaw"] = File{SHA256: "x", SizeBytes: 1} },
	} {
		c := *m
		c.Sounds = append([]Sound(nil), m.Sounds...)
		for i := range c.Sounds {
			f := map[string]File{}
			for k, v := range c.Sounds[i].Files {
				f[k] = v
			}
			c.Sounds[i].Files = f
		}
		change(&c)
		if err := c.Check(); err == nil {
			t.Errorf("%s: no problem found", name)
		}
	}
}

func TestSyncInstallsAndReplacesVersions(t *testing.T) {
	from, dir := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(from, "de-test-000000000001.tar.gz"), archive(t, "000000000001"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A pack no archive names stays
	other := filepath.Join(dir, "en-other-000000000009")
	if err := os.MkdirAll(other, 0o750); err != nil {
		t.Fatal(err)
	}
	done, err := Sync(from, dir)
	if err != nil || len(done) != 1 {
		t.Fatalf("first sync: %v %v", done, err)
	}
	p := done[0]
	if b, err := os.ReadFile(p.Path("say.number.2") + ".ulaw"); err != nil || string(b) != "say.number.2.ulaw" {
		t.Fatalf("installed file: %q %v", b, err)
	}
	st, err := os.Stat(p.Path("say.number.2") + ".ulaw")
	if err != nil || st.Mode().Perm() != 0o640 {
		t.Errorf("file mode %v", st.Mode())
	}
	// Nothing to do the second time
	if done, err := Sync(from, dir); err != nil || len(done) != 0 {
		t.Errorf("second sync: %v %v", done, err)
	}
	// A new version replaces the old one
	_ = os.Remove(filepath.Join(from, "de-test-000000000001.tar.gz"))
	if err := os.WriteFile(filepath.Join(from, "de-test-000000000002.tar.gz"), archive(t, "000000000002"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(from, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "de-test-000000000001")); !os.IsNotExist(err) {
		t.Error("the old version is still there")
	}
	if _, err := os.Stat(other); err != nil {
		t.Error("a pack no archive names was removed")
	}
	list, err := List(dir)
	if len(list) != 1 || list[0].Manifest.Version != "000000000002" {
		t.Errorf("list: %v (the folder without a manifest is reported: %v)", list, err)
	}
	// Leftovers of a stopped install are not listed
	if err := os.MkdirAll(filepath.Join(dir, ".install-123"), 0o750); err != nil {
		t.Fatal(err)
	}
	if list, _ := List(dir); len(list) != 1 {
		t.Errorf("list with a temporary folder: %v", list)
	}
}

// The packs go into the media folder, which is setgid with Asterisk's
// group: every folder of an installed pack keeps the bit, so its files get
// Asterisk's group and Asterisk can read them (the music on hold of the
// Docker install was refused without it).
func TestAnInstalledPackKeepsTheGroupOfItsFolder(t *testing.T) {
	// The native unit refuses to set the bit (#3065)
	chmod = func(name string, mode os.FileMode) error {
		if mode&os.ModeSetgid != 0 {
			return &os.PathError{Op: "chmod", Path: name, Err: os.ErrPermission}
		}
		return os.Chmod(name, mode)
	}
	defer func() { chmod = os.Chmod }()
	dir := filepath.Join(t.TempDir(), "sounds")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o750|os.ModeSetgid); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(dir); err != nil || st.Mode()&os.ModeSetgid == 0 {
		t.Skipf("this file system keeps no setgid bit: %v", err)
	}
	p, _, err := Install(archive(t, "000000000001"), dir)
	if err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(p.Dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		st, err := os.Stat(path)
		if err != nil {
			return err
		}
		if st.Mode()&os.ModeSetgid == 0 || st.Mode().Perm() != 0o750 {
			t.Errorf("%s: %v, want setgid and 0750", path, st.Mode())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
