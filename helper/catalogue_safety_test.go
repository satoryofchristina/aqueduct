package main

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// These tests cover ways a reader's decision or a newer version could be lost
// without anyone noticing.

func readFile(t *testing.T, at string) []byte {
	t.Helper()
	data, err := os.ReadFile(at)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeFile(t *testing.T, at string, data []byte) {
	t.Helper()
	if err := os.WriteFile(at, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// all joins a list from an answer, to search it.
func all(list any) string {
	var out strings.Builder
	for _, line := range list.([]any) {
		out.WriteString(line.(string) + "\n")
	}
	return out.String()
}

func confirm(id, title string) m {
	return m{"books": []m{{"work": id, "title": m{"value": title, "status": confirmed, "source": "reader"}}}}
}

func TestAnOlderCopyDoesNotQuietlyWin(t *testing.T) {
	for _, edited := range []bool{false, true} {
		root := smallLibrary(t)
		s := inside(t)
		s.commit(root, heron())
		at := filepath.Join(root, catalogueFile)
		first, id := readFile(t, at), onDisk(t, root).Works[1].ID
		s.commit(root, confirm(id, "Checked Title"))
		newer := onDisk(t, root).historyName()

		// An old window is saved over revision 2, as it was or with an edit.
		if edited {
			first = bytes.Replace(first, []byte(`"The Made-Up Heron"`), []byte(`"Edited Late"`), 1)
		}
		writeFile(t, at, first)
		if opened := s.ask("open_catalogue", m{"folder": root}); opened["state"] == stateReady || !strings.Contains(opened["problem"].(string), newer) {
			t.Errorf("the newer version was not mentioned: %v", opened["problem"])
		}
		change := m{"folder": root, "books": []m{{"work": id, "shelf": m{"value": "Scans", "status": chosen, "source": "reader"}}}}
		s.refused(newer, "preview_catalogue", change)
		change["keep_outside_edits"] = true
		if lines := all(s.ask("preview_catalogue", change)["changes"]); !strings.Contains(lines, "Checked Title") {
			t.Errorf("the preview does not say what would be left out: %v", lines)
		}
		s.commit(root, m{"restore_revision": newer})
		if c := onDisk(t, root); c.Revision != 3 || c.Works[1].Title.Value != "Checked Title" {
			t.Errorf("revision %d has %q", c.Revision, c.Works[1].Title.Value)
		}
		if s.ask("open_catalogue", m{"folder": root})["state"] != stateReady {
			t.Error("the conflict was not settled")
		}
	}
}

func TestTwoComputersSavingTheSameRevision(t *testing.T) {
	root := smallLibrary(t)
	s := inside(t)
	s.commit(root, heron())
	at := filepath.Join(root, catalogueFile)
	first, id := readFile(t, at), onDisk(t, root).Works[1].ID
	s.commit(root, confirm(id, "From One Computer"))
	writeFile(t, at, first)
	if err := os.Rename(filepath.Join(root, historyFolder, onDiskFrom(t, first).historyName()), filepath.Join(root, historyFolder, "aside")); err != nil {
		t.Fatal(err)
	}
	other := onDisk(t, root)
	other.Revision, other.RevisionID = 2, newID("rev")
	other.Previous = &previous{Revision: 1, File: "x", SHA256: "x"}
	data, err := other.encode()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, at, data)
	if opened := s.ask("open_catalogue", m{"folder": root}); opened["state"] != stateConflict {
		t.Errorf("two versions numbered 2 were not noticed: %v", opened["state"])
	}
	s.commit(root, m{"keep_outside_edits": true})
	if opened := s.ask("open_catalogue", m{"folder": root}); opened["state"] != stateReady || opened["revision"] != 3.0 {
		t.Errorf("after the choice: %v %v", opened["state"], opened["revision"])
	}
}

func TestOnlyTheReaderCanChangeADecision(t *testing.T) {
	root := smallLibrary(t)
	s := inside(t)
	s.commit(root, heron())
	id := onDisk(t, root).Works[0].ID
	s.commit(root, m{"books": []m{{"work": id, "title": m{"status": confirmed, "source": "reader"}, "shelf": m{"status": chosen, "source": "reader"}}}})

	// Claude cannot pass off its own value as the reader's.
	got := s.ask("preview_catalogue", m{"folder": root, "books": []m{{"work": id,
		"title": m{"value": "Claude's Idea", "status": confirmed, "source": "claude"},
		"shelf": m{"value": "Poultry", "status": suggested, "source": "claude", "reason": "A heron is a bird"}}}})
	if got["nothing_to_save"] != true || len(got["suggestions_not_used_because_the_reader_decided"].([]any)) != 2 {
		t.Errorf("a decision was changed, or a refused shelf was still added: %v", got)
	}

	// A title the reader emptied stays empty, whether here or in the file.
	s.commit(root, m{"books": []m{{"work": id, "title": m{"status": unknown, "source": "reader"}}}})
	if got := s.ask("preview_catalogue", m{"folder": root, "books": []m{{"work": id, "title": suggest("Again")}}}); got["nothing_to_save"] != true {
		t.Errorf("a guess filled a title the reader emptied: %v", got)
	}
}

func TestEditsByHandAreKeptAsTheReadersOwn(t *testing.T) {
	root := smallLibrary(t)
	s := inside(t)
	s.commit(root, heron())
	at := filepath.Join(root, catalogueFile)
	id := onDisk(t, root).Works[0].ID
	edit := func(change func(*catalogue)) {
		t.Helper()
		c := onDisk(t, root)
		change(c)
		data, err := c.encode()
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, at, data)
	}

	edit(func(c *catalogue) { c.Works[0].Title = detail{stated: stated{Status: unknown}} })
	s.commit(root, m{"keep_outside_edits": true, "books": []m{{"work": id, "title": suggest("The Made-Up Heron")}}})
	if w := onDisk(t, root).Works[0]; w.Title.Status != unknown || w.Title.Source != "reader" {
		t.Errorf("a title emptied by hand was filled again: %+v", w.Title)
	}

	s.commit(root, m{"books": []m{{"work": id, "title": m{"value": "One", "status": confirmed, "source": "reader", "reason": "On the cover"}}}})
	library, seen := onDisk(t, root).LibraryID, onDisk(t, root).Files[0].Observations[0].FirstSeen
	edit(func(c *catalogue) {
		c.Works[0].Title.Value = "Two"
		c.LibraryID = newID("lib")
		c.Files[0].Observations[0].FirstSeen = "2001-01-01T00:00:00Z"
	})
	preview := s.ask("preview_catalogue", m{"folder": root, "keep_outside_edits": true})
	if notes, _ := preview["notes"].([]any); len(notes) == 0 || !strings.Contains(notes[len(notes)-1].(string), "are not kept") {
		t.Errorf("the reader was not told which edits are not kept: %v", preview["notes"])
	}
	s.ask("save_catalogue", approval(root, preview))
	c := onDisk(t, root)
	if c.Works[0].Title.Value != "Two" || c.Works[0].Title.Reason != "" || c.Works[0].Title.Source != "reader" {
		t.Errorf("title = %+v", c.Works[0].Title)
	}
	if c.LibraryID != library || c.Files[0].Observations[0].FirstSeen != seen {
		t.Error("Aqueduct's own records were changed by the edit")
	}

	// A mark that some editors add is not a change.
	writeFile(t, at, append([]byte("\xef\xbb\xbf"), readFile(t, at)...))
	if state := s.ask("open_catalogue", m{"folder": root})["state"]; state != stateReady {
		t.Errorf("an invisible mark made the catalogue %v", state)
	}
}

func TestEarlierVersionsStoredOnlyInTheCloud(t *testing.T) {
	root := smallLibrary(t)
	s := inside(t)
	s.commit(root, heron())
	c := onDisk(t, root)
	kept := filepath.Join(root, historyFolder, c.historyName())
	if err := os.Rename(kept, filepath.Join(root, historyFolder, "."+c.historyName()+".icloud")); err != nil {
		t.Fatal(err)
	}
	opened := s.ask("open_catalogue", m{"folder": root})
	if opened["earlier_versions_total"] != 1.0 || !strings.Contains(opened["problem"].(string), "only in the cloud") {
		t.Errorf("opened = %v", opened)
	}
	s.refused("only in the cloud", "preview_catalogue", inFolder(root, confirm(c.Works[0].ID, "X")))
	if err := os.Rename(filepath.Join(root, catalogueFile), filepath.Join(t.TempDir(), "away")); err != nil {
		t.Fatal(err)
	}
	if state := s.ask("open_catalogue", m{"folder": root})["state"]; state != stateMissing {
		t.Errorf("a new catalogue would have started over the old one: %v", state)
	}
}

func TestAShortReferenceStandsForAPath(t *testing.T) {
	root := t.TempDir()
	write(t, root, "Ele\u0301gie inventée.epub", "x") // One accent of each kind.
	s := inside(t)
	book := s.ask("list_books", m{"folder": root})["books"].([]any)[0].(m)
	s.commit(root, m{"loose_files": []string{book["ref"].(string)}})
	if f := onDisk(t, root).Files[0]; f.LocalOnly.Path != book["path"] {
		t.Errorf("path = %q", f.LocalOnly.Path)
	}
}

type fakeInfo struct{ mode fs.FileMode }

func (f fakeInfo) Name() string       { return "x" }
func (f fakeInfo) Size() int64        { return 1 }
func (f fakeInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeInfo) Sys() any           { return nil }

func TestASyncedFileIsStillAnOrdinaryFile(t *testing.T) {
	for mode, want := range map[fs.FileMode]bool{0o644: true, fs.ModeIrregular | 0o644: true, fs.ModeSymlink: false, fs.ModeDir: false,
		fs.ModeDir | fs.ModeIrregular: false, fs.ModeNamedPipe: false, fs.ModeDevice: false} {
		if got := isOrdinary(fakeInfo{mode}); got != want {
			t.Errorf("isOrdinary(%v) = %v", mode, got)
		}
	}
}

// A junction needs no special rights on Windows, unlike a symbolic link.
func TestAJunctionIsNeverWrittenThrough(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows has junctions")
	}
	outside, root := t.TempDir(), smallLibrary(t)
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(root, historyFolder), outside).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	s := inside(t)
	s.refused("left alone", "open_catalogue", m{"folder": root})
	s.refused("left alone", "preview_catalogue", inFolder(root, heron()))
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Errorf("something was written outside the library: %v %v", entries, err)
	}
}

func TestAnEditDuringASaveIsNotReplaced(t *testing.T) {
	root := smallLibrary(t)
	s := inside(t)
	s.commit(root, heron())
	at := filepath.Join(root, catalogueFile)
	preview := s.ask("preview_catalogue", inFolder(root, confirm(onDisk(t, root).Works[1].ID, "Mine")))
	late := bytes.Replace(readFile(t, at), []byte(`"The Made-Up Heron"`), []byte(`"Edited Just Now"`), 1)
	beforeStep = func(step string) error {
		if step == "write" {
			return os.WriteFile(at, late, 0o644)
		}
		return nil
	}
	defer func() { beforeStep = func(string) error { return nil } }()
	s.refused("changed since the preview", "save_catalogue", approval(root, preview))
	if !bytes.Equal(readFile(t, at), late) {
		t.Error("an edit made during the save was replaced")
	}
}
