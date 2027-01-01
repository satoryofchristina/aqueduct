package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// These tests cover four ways a save could lose something or claim too much:
// taking a name from another file, sharing a file with an open program, hiding a
// drive's error, and counting a line as shown when it never arrived.

func naming(t *testing.T, do func(root *os.Root, from, to string) error) {
	t.Helper()
	giveName = do
	t.Cleanup(func() { giveName = renameNew })
}

func TestARenameNeverTakesAName(t *testing.T) {
	folder := t.TempDir()
	root, err := os.OpenRoot(folder)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	checkRename(t, root, folder)
}

func checkRename(t *testing.T, root *os.Root, folder string) {
	t.Helper()
	writeFile(t, filepath.Join(folder, "one"), []byte("one"))
	writeFile(t, filepath.Join(folder, "two"), []byte("two"))
	if err := renameNew(root, "one", "two"); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a taken name gave %v", err)
	}
	if string(readFile(t, filepath.Join(folder, "one"))) != "one" || string(readFile(t, filepath.Join(folder, "two"))) != "two" {
		t.Error("a file was changed")
	}
	if err := os.Mkdir(filepath.Join(folder, "in"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, step := range [][2]string{{"one", "in/three"}, {"in/three", "four"}, {"four", "five"}} {
		if err := renameNew(root, step[0], step[1]); err != nil {
			t.Fatalf("%v: %v", step, err)
		}
	}
	if string(readFile(t, filepath.Join(folder, "five"))) != "one" {
		t.Error("the file did not arrive")
	}
	if err := renameNew(root, "five", "in"); err == nil {
		t.Error("a folder's name was taken")
	}
	if err := renameNew(root, "gone", "six"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file gave %v", err)
	}
}

// Another program takes the name in the last instant, at each rename in turn.
func TestANameTakenInTheLastInstantIsLeftAlone(t *testing.T) {
	theirs := []byte("another program's file")
	for turn := 0; ; turn++ {
		root := smallLibrary(t)
		s := inside(t)
		s.commit(root, heron())
		at := filepath.Join(root, catalogueFile)
		// An edit by hand makes the save store that version too.
		base := bytes.Replace(readFile(t, at), []byte(`"The Made-Up Heron"`), []byte(`"By Hand"`), 1)
		writeFile(t, at, base)
		preview := s.ask("preview_catalogue", m{"folder": root, "keep_outside_edits": true})
		calls, taken := 0, ""
		naming(t, func(r *os.Root, from, to string) error {
			if calls == turn {
				taken = to
				writeFile(t, filepath.Join(root, filepath.FromSlash(to)), theirs)
			}
			calls++
			return renameNew(r, from, to)
		})
		answer, refused := s.try("save_catalogue", approval(root, preview))
		giveName = renameNew
		if taken == "" {
			if turn != 5 {
				t.Errorf("a save takes %d renames, so this test may miss one", turn)
			}
			return
		}
		if !bytes.Equal(readFile(t, filepath.Join(root, filepath.FromSlash(taken))), theirs) {
			t.Errorf("rename %d replaced another program's %s", turn, taken)
		}
		if !inHistory(t, root, base) && !bytes.Equal(readFile(t, at), base) {
			t.Errorf("rename %d: the version before is gone", turn)
		}
		if early := turn < 3; refused != early {
			t.Errorf("rename %d, to %s: refused = %v: %s", turn, taken, refused, answer)
		}
		if turn == 3 && !strings.Contains(answer, "spare copy is not") {
			t.Errorf("the reader was not told about the spare copy: %s", answer)
		}
	}
}

// A drive without such a rename is refused. There is no weaker way around it.
func TestADriveThatCannotNameSafelyIsNotUsed(t *testing.T) {
	for _, first := range []bool{true, false} {
		root := smallLibrary(t)
		s := inside(t)
		proposal := heron()
		if !first {
			s.commit(root, heron())
			proposal = confirm(onDisk(t, root).Works[1].ID, "Mine")
		}
		at := filepath.Join(root, catalogueFile)
		before, _ := os.ReadFile(at)
		preview := s.ask("preview_catalogue", inFolder(root, proposal))
		naming(t, func(*os.Root, string, string) error { return errors.ErrUnsupported })
		s.refused("does not save a catalogue on it", "save_catalogue", approval(root, preview))
		giveName = renameNew
		if after, err := os.ReadFile(at); !bytes.Equal(after, before) || first && !errors.Is(err, fs.ErrNotExist) {
			t.Error("the catalogue was changed")
		}
		want := stateReady
		if first {
			want = stateNone
		}
		if state := s.ask("open_catalogue", m{"folder": root})["state"]; state != want {
			t.Errorf("state = %v", state)
		}
	}
}

// A program that still has the replaced file open writes after the save ended.
func TestAnOldOpenFileCannotChangeAKeptVersion(t *testing.T) {
	folder := smallLibrary(t)
	s := inside(t)
	s.commit(folder, heron())
	c, before := onDisk(t, folder), readFile(t, filepath.Join(folder, catalogueFile))
	root, err := os.OpenRoot(folder)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	open, err := root.OpenFile(catalogueFile, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	s.commit(folder, confirm(c.Works[1].ID, "Mine"))
	after := readFile(t, filepath.Join(folder, catalogueFile))
	if _, err := open.WriteAt(bytes.Replace(before, []byte("The Made-Up Heron"), []byte("The Changed Heron"), 1), 0); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readFile(t, filepath.Join(folder, historyFolder, c.historyName())), before) {
		t.Error("the version that was kept has changed")
	}
	if !bytes.Equal(readFile(t, filepath.Join(folder, catalogueFile)), after) {
		t.Error("the new catalogue has changed")
	}
	if names := holding(t, folder, "The Changed Heron"); len(names) != 1 || !strings.HasPrefix(names[0], "replaced-") {
		t.Errorf("the late writing is in %v", names)
	}
}

func TestADriveErrorIsNeverHidden(t *testing.T) {
	failure, lacking := syscall.EIO, syscall.EINVAL
	for _, c := range []struct {
		synced, closed error
		confirmed, bad bool
	}{
		{nil, nil, true, false},
		{lacking, nil, false, false},
		{errors.ErrUnsupported, nil, false, false},
		{failure, nil, false, true},
		{nil, failure, false, true},
		{lacking, failure, false, true},
		{failure, lacking, false, true},
		{nil, lacking, false, true},
	} {
		if confirmed, err := flushed(c.synced, c.closed); confirmed != c.confirmed || (err != nil) != c.bad {
			t.Errorf("flushed(%v, %v) = %v, %v", c.synced, c.closed, confirmed, err)
		}
	}
	if !flushesFolders {
		return // Windows is never asked, so there is nothing to hide.
	}
	root := smallLibrary(t)
	s := inside(t)
	s.commit(root, heron())
	preview := s.ask("preview_catalogue", inFolder(root, confirm(onDisk(t, root).Works[1].ID, "Mine")))
	usual, calls := flushFolder, 0
	flushFolder = func(f *os.File) (error, error) {
		f.Close()
		if calls++; calls == 1 {
			return nil, nil // The version before was stored.
		}
		return lacking, failure
	}
	defer func() { flushFolder = usual }()
	s.refused("could still undo it", "save_catalogue", approval(root, preview))
}

// A part that is too long to arrive must not count as shown.
func TestALineThatNeverArrivedIsNotCounted(t *testing.T) {
	long := strings.Repeat("x", answerBytes+1)
	w := &preview{lines: []string{"short", long, "short"}, folder: t.TempDir(), data: []byte("x")}
	d := &desk{waiting: w}
	ask := func(from int) (*previewReport, error) {
		raw, err := json.Marshal(m{"folder": w.folder, "continue_from": from})
		if err != nil {
			t.Fatal(err)
		}
		return d.preview(raw)
	}
	if first, err := w.give(0); err != nil || len(first.Changes) != 1 || first.NextFrom != 1 || first.Code != "" {
		t.Fatalf("first part = %+v, %v", first, err)
	}
	for range 2 {
		if _, err := ask(1); err == nil || !strings.Contains(err.Error(), "too long to show whole") {
			t.Errorf("the long line gave %v", err)
		}
		if _, err := ask(2); err == nil || !strings.Contains(err.Error(), "no line is skipped") {
			t.Errorf("the long line could be skipped: %v", err)
		}
		if w.shown != 1 || w.code != "" {
			t.Errorf("shown = %d, code = %q", w.shown, w.code)
		}
	}
	raw, _ := json.Marshal(m{"folder": w.folder, "revision": 0, "approval_code": digest(w.data)[:12]})
	if _, err := d.save(raw); err == nil || !strings.Contains(err.Error(), "not been shown to the end") {
		t.Errorf("save gave %v", err)
	}

	// Such a preview is not even started.
	if err := w.showable(); err == nil {
		t.Error("a line nobody can see was accepted")
	}
	w.lines = []string{"short", "short"}
	if err := w.showable(); err != nil {
		t.Error(err)
	}
	w.answer.Notes = []string{long}
	if err := w.showable(); err == nil {
		t.Error("notes nobody can see were accepted")
	}
}

// A hand-edited catalogue can hold a line that is too long to show.
func TestAVersionWithALineTooLongToShowCannotComeBack(t *testing.T) {
	root := smallLibrary(t)
	s := inside(t)
	s.commit(root, heron())
	c := onDisk(t, root)
	c.Files[0].LocalOnly.Path = strings.Repeat("x", answerBytes) + ".epub"
	data, err := c.encode()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, historyFolder, c.historyName()), data)
	before := readFile(t, filepath.Join(root, catalogueFile))
	s.refused("nobody could check it", "preview_catalogue", m{"folder": root, "restore_revision": c.historyName()})
	s.refused("no preview", "preview_catalogue", m{"folder": root, "continue_from": 1})
	if !bytes.Equal(readFile(t, filepath.Join(root, catalogueFile)), before) {
		t.Error("the catalogue was changed")
	}
}

// On the project's own checks, this uses small real drives in the formats that
// external drives often have. It makes disk images, so it never runs by itself
// on a person's computer.
func TestRealExternalDriveFormats(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") == "" || runtime.GOOS == "linux" {
		t.Skip("only on the project's own Mac and Windows checks")
	}
	for _, format := range []string{"exfat", "fat32"} {
		t.Run(format, func(t *testing.T) {
			folder := smallDrive(t, format)
			root, err := os.OpenRoot(folder)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			facts, err := driveFacts(folder)
			if want := map[string]string{"darwin/fat32": "msdos"}[runtime.GOOS+"/"+format]; err != nil || !strings.EqualFold(facts.Format, format) && facts.Format != want {
				t.Fatalf("the drive is %+v, %v", facts, err)
			}
			writeFile(t, filepath.Join(folder, "a"), []byte("a"))
			safe := renameNew(root, "a", "b")
			library := filepath.Join(folder, "Books")
			write(t, library, "scan0001.pdf", "x")
			s := inside(t)
			preview := s.ask("preview_catalogue", m{"folder": library, "loose_files": []string{"scan0001.pdf"}})
			// Macs do not offer a safe rename on exFAT. If that changes, the limits
			// in docs/catalogue-format.md have to change too.
			if runtime.GOOS == "darwin" && format == "exfat" {
				if !notOffered(safe) {
					t.Errorf("a safe rename gave %v", safe)
				}
				s.refused("does not save a catalogue on it", "save_catalogue", approval(library, preview))
				if _, err := os.Stat(filepath.Join(library, catalogueFile)); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("there is a catalogue: %v", err)
				}
				return
			}
			if safe != nil {
				t.Fatal(safe)
			}
			tests := filepath.Join(folder, "rename")
			if err := os.Mkdir(tests, 0o755); err != nil {
				t.Fatal(err)
			}
			inner, err := root.OpenRoot("rename")
			if err != nil {
				t.Fatal(err)
			}
			defer inner.Close()
			checkRename(t, inner, tests)
			s.ask("save_catalogue", approval(library, preview))
			write(t, library, "scan0002.pdf", "x")
			s.commit(library, m{"loose_files": []string{"scan0002.pdf"}})
			if c := onDisk(t, library); c.Revision != 2 || len(c.Files) != 2 {
				t.Errorf("revision %d has %d files", c.Revision, len(c.Files))
			}
		})
	}
}

func smallDrive(t *testing.T, format string) string {
	t.Helper()
	run := func(name string, args ...string) {
		t.Helper()
		if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s %v: %v: %s", name, args, err, out)
		}
	}
	if runtime.GOOS == "darwin" {
		at := t.TempDir()
		image, mounted := filepath.Join(at, "drive.dmg"), filepath.Join(at, "drive")
		kind := map[string]string{"exfat": "ExFAT", "fat32": "MS-DOS FAT32"}[format]
		run("hdiutil", "create", "-size", "64m", "-fs", kind, "-volname", "AQTEST", image)
		run("hdiutil", "attach", image, "-nobrowse", "-mountpoint", mounted)
		t.Cleanup(func() { run("hdiutil", "detach", mounted, "-force") })
		return mounted
	}
	// Windows lets go of the image late, so it is left to the computer, which is
	// thrown away after the checks.
	at, err := os.MkdirTemp("", "aqueduct-drive")
	if err != nil {
		t.Fatal(err)
	}
	image, script := filepath.Join(at, "drive.vhdx"), filepath.Join(at, "steps.txt")
	letter := map[string]string{"exfat": "R", "fat32": "S"}[format]
	writeFile(t, script, fmt.Appendf(nil, "create vdisk file=\"%s\" maximum=64 type=expandable\r\nattach vdisk\r\ncreate partition primary\r\nformat fs=%s quick\r\nassign letter=%s\r\n", image, format, letter))
	run("diskpart", "/s", script)
	return letter + `:\`
}
