package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// These tests cover the moment of saving, and answers too long to show at once.

func during(t *testing.T, step string, do func() error) {
	t.Helper()
	beforeStep = func(at string) error {
		if at == step {
			return do()
		}
		return nil
	}
	t.Cleanup(func() { beforeStep = func(string) error { return nil } })
}

// bothKindsOfDrive runs a test as on an ordinary drive and as on FAT or exFAT.
func bothKindsOfDrive(t *testing.T, test func(t *testing.T)) {
	t.Run("ordinary drive", test)
	t.Run("FAT or exFAT", func(t *testing.T) {
		usual := secondName
		secondName = func(*os.Root, string, string) error { return syscall.EPERM }
		defer func() { secondName = usual }()
		test(t)
	})
}

// holding counts the files in the history that hold some text.
func holding(t *testing.T, root, text string) (names []string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, historyFolder))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if bytes.Contains(readFile(t, filepath.Join(root, historyFolder, e.Name())), []byte(text)) {
			names = append(names, e.Name())
		}
	}
	return names
}

// Another program saves in the last instant, after every check has passed.
func TestAnEditInTheLastInstantIsNeverLost(t *testing.T) {
	bothKindsOfDrive(t, func(t *testing.T) {
		for _, how := range []string{"writes into the file", "replaces the file"} {
			root := smallLibrary(t)
			s := inside(t)
			s.commit(root, heron())
			at := filepath.Join(root, catalogueFile)
			preview := s.ask("preview_catalogue", inFolder(root, confirm(onDisk(t, root).Works[1].ID, "Mine")))
			late := bytes.Replace(readFile(t, at), []byte(`"The Made-Up Heron"`), []byte(`"Edited Just Now"`), 1)
			during(t, "replace", func() error {
				if how == "writes into the file" {
					return os.WriteFile(at, late, 0o644)
				}
				if err := os.WriteFile(at+".new", late, 0o644); err != nil {
					return err
				}
				return os.Rename(at+".new", at)
			})
			s.refused("changed since the preview", "save_catalogue", approval(root, preview))
			if !bytes.Equal(readFile(t, at), late) {
				t.Errorf("%s: the edit is not in place", how)
			}
			if state := s.ask("open_catalogue", m{"folder": root})["state"]; state != stateEditedOutside {
				t.Errorf("%s: state = %v", how, state)
			}
		}
	})
}

// Another program saves while the catalogue has no file under its name.
func TestAFileThatAppearsDuringASaveIsLeftAlone(t *testing.T) {
	bothKindsOfDrive(t, func(t *testing.T) {
		root := smallLibrary(t)
		s := inside(t)
		s.commit(root, heron())
		at := filepath.Join(root, catalogueFile)
		before := readFile(t, at)
		preview := s.ask("preview_catalogue", inFolder(root, confirm(onDisk(t, root).Works[1].ID, "Mine")))
		other := bytes.Replace(before, []byte(`"The Made-Up Heron"`), []byte(`"Edited Just Now"`), 1)
		during(t, "gap", func() error { return os.WriteFile(at, other, 0o644) })
		s.refused("at the same moment", "save_catalogue", approval(root, preview))
		if !bytes.Equal(readFile(t, at), other) {
			t.Error("the other program's file was replaced")
		}
		if len(holding(t, root, "The Made-Up Heron")) == 0 {
			t.Error("the earlier version is gone")
		}
	})
}

// A program that still has the old file open writes to it after it was moved.
func TestALateWriteToTheReplacedFileIsKept(t *testing.T) {
	root := smallLibrary(t)
	s := inside(t)
	s.commit(root, heron())
	c := onDisk(t, root)
	preview := s.ask("preview_catalogue", inFolder(root, confirm(c.Works[1].ID, "Mine")))
	original := readFile(t, filepath.Join(root, catalogueFile))
	during(t, "keep", func() error {
		aside, err := filepath.Glob(filepath.Join(root, historyFolder, "*-edited-*.json"))
		if err != nil || len(aside) != 1 {
			return fmt.Errorf("moved aside: %v %v", aside, err)
		}
		return os.WriteFile(aside[0], bytes.Replace(original, []byte("The Made-Up Heron"), []byte("Written Late"), 1), 0o644)
	})
	saved := s.ask("save_catalogue", approval(root, preview))
	names := holding(t, root, "Written Late")
	if notes, _ := saved["notes"].([]any); len(names) != 1 || len(notes) != 1 || !strings.Contains(notes[0].(string), names[0]) {
		t.Errorf("the late change is in %v, and the reader was told %v", names, saved["notes"])
	}
	if kept := readFile(t, filepath.Join(root, historyFolder, c.historyName())); !bytes.Equal(kept, original) {
		t.Error("the version before was changed")
	}
}

// freeze copies a library in the middle of a save. The lock is left out, because
// Windows does not let anyone read it while it is in use.
func freeze(from, to string) error {
	return filepath.WalkDir(from, func(at string, entry os.DirEntry, err error) error {
		if err != nil || entry.Name() == "in-use.lock" {
			return err
		}
		inside, err := filepath.Rel(from, at)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return os.MkdirAll(filepath.Join(to, inside), 0o755)
		}
		data, err := os.ReadFile(at)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, inside), data, 0o644)
	})
}

// The folder is copied at each step, as if the power had failed there.
func TestNothingIsLostWhereverASaveStops(t *testing.T) {
	bothKindsOfDrive(t, func(t *testing.T) {
		for _, step := range []string{"write", "replace", "gap", "keep"} {
			root, frozen := smallLibrary(t), filepath.Join(t.TempDir(), "frozen")
			s := inside(t)
			s.commit(root, heron())
			before, id := readFile(t, filepath.Join(root, catalogueFile)), onDisk(t, root).Works[1].ID
			preview := s.ask("preview_catalogue", inFolder(root, confirm(id, "Mine")))
			done := false
			during(t, step, func() error {
				if done {
					return nil
				}
				done = true
				return freeze(root, frozen)
			})
			s.ask("save_catalogue", approval(root, preview))
			if !done {
				t.Fatalf("%s was never reached", step)
			}

			fresh := inside(t)
			name := onDiskFrom(t, before).historyName()
			if !bytes.Equal(readFile(t, filepath.Join(frozen, historyFolder, name)), before) {
				t.Errorf("%s: the version before is not whole", step)
			}
			opened := fresh.ask("open_catalogue", m{"folder": frozen})
			want := stateReady
			if step == "gap" {
				want = stateMissing
			}
			if opened["state"] != want {
				t.Errorf("%s: state = %v", step, opened["state"])
			}
			if step == "gap" || step == "keep" {
				fresh.commit(frozen, m{"restore_revision": name})
			}
			want = onDiskFrom(t, before).Works[1].Title.Value
			if got := onDisk(t, frozen).Works[1].Title.Value; got != want {
				t.Errorf("%s: after going back, the title is %q", step, got)
			}
		}
	})
}

func TestASaveLeavesOneSeparateCopyOfEachVersion(t *testing.T) {
	bothKindsOfDrive(t, func(t *testing.T) {
		root := smallLibrary(t)
		s := inside(t)
		s.commit(root, heron())
		id := onDisk(t, root).Works[1].ID
		s.commit(root, confirm(id, "Two"))
		s.commit(root, confirm(id, "Three"))
		var names []string
		entries, err := os.ReadDir(filepath.Join(root, historyFolder))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.Name() != "in-use.lock" {
				names = append(names, e.Name())
			}
		}
		if len(names) != 3 || strings.Contains(strings.Join(names, " "), "edited") || strings.Contains(strings.Join(names, " "), ".part") {
			t.Errorf("history = %v", names)
		}
		// Editing the catalogue must not change its spare copy.
		c := onDisk(t, root)
		at, spare := filepath.Join(root, catalogueFile), filepath.Join(root, historyFolder, c.historyName())
		writeFile(t, at, bytes.Replace(readFile(t, at), []byte(`"Three"`), []byte(`"Four"`), 1))
		if bytes.Contains(readFile(t, spare), []byte(`"Four"`)) {
			t.Error("the catalogue and its spare copy are the same file")
		}
	})
}

func TestADriveThatFailsIsNotCalledSaved(t *testing.T) {
	failure := errors.New("the drive failed")
	for _, folder := range []string{historyFolder, "."} {
		root := smallLibrary(t)
		s := inside(t)
		s.commit(root, heron())
		preview := s.ask("preview_catalogue", inFolder(root, confirm(onDisk(t, root).Works[1].ID, "Mine")))
		calls := 0
		during(t, "flush "+folder, func() error {
			if calls++; folder == historyFolder && calls == 1 {
				return nil // The version before was stored. The failure comes later.
			}
			return failure
		})
		s.refused("could still undo it", "save_catalogue", approval(root, preview))
		s.refused("no preview", "save_catalogue", approval(root, preview))
		beforeStep = func(string) error { return nil }
	}

	// When the version before cannot be stored for certain, nothing is changed.
	root := smallLibrary(t)
	s := inside(t)
	s.commit(root, heron())
	before := readFile(t, filepath.Join(root, catalogueFile))
	preview := s.ask("preview_catalogue", inFolder(root, confirm(onDisk(t, root).Works[1].ID, "Mine")))
	during(t, "flush "+historyFolder, func() error { return failure })
	s.refused("nothing was changed", "save_catalogue", approval(root, preview))
	if !bytes.Equal(readFile(t, filepath.Join(root, catalogueFile)), before) {
		t.Error("the catalogue was changed")
	}

	// The same goes for a version that was edited by hand and is not stored yet.
	beforeStep = func(string) error { return nil }
	at := filepath.Join(root, catalogueFile)
	edited := bytes.Replace(before, []byte(`"The Made-Up Heron"`), []byte(`"By Hand"`), 1)
	writeFile(t, at, edited)
	byHand := s.ask("preview_catalogue", m{"folder": root, "keep_outside_edits": true})
	during(t, "flush "+historyFolder, func() error { return failure })
	s.refused("nothing was changed", "save_catalogue", approval(root, byHand))
	if !bytes.Equal(readFile(t, at), edited) {
		t.Error("the edited catalogue was changed")
	}
	writeFile(t, at, before)
	beforeStep = func(string) error { return nil }
	preview = s.ask("preview_catalogue", inFolder(root, confirm(onDisk(t, root).Works[1].ID, "Mine")))

	// A drive that does not offer this is no failure, but nothing is promised.
	during(t, "flush .", func() error { return syscall.EINVAL })
	if saved := s.ask("save_catalogue", approval(root, preview)); saved["saved"] != true || saved["drive_confirmed_it_is_permanent"] != false {
		t.Errorf("saved = %v", saved)
	}
}

func sameDate(t *testing.T, root, at string) {
	t.Helper()
	when := time.Date(2024, 3, 1, 10, 0, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(root, filepath.FromSlash(at)), when, when); err != nil {
		t.Fatal(err)
	}
}

// bigLibrary has one book in many files, and as many files without a book.
func bigLibrary(t *testing.T, files int) (root string, s *session) {
	t.Helper()
	root, s = t.TempDir(), inside(t)
	var parts, loose []string
	for i := range files {
		parts = append(parts, fmt.Sprintf("A Made-Up Series of Pamphlets/Part %04d.pdf", i))
		loose = append(loose, fmt.Sprintf("Unsorted Made-Up Papers/Paper %04d.pdf", i))
		write(t, root, parts[i], "x")
		write(t, root, loose[i], "y")
		sameDate(t, root, parts[i])
	}
	book := m{"title": suggest("Pamphlets")}
	for at := 0; at < files; at += 100 {
		to := min(at+100, files)
		book["files"] = parts[at:to]
		s.commit(root, m{"books": []m{book}, "loose_files": loose[at:to]})
		c := onDisk(t, root)
		book = m{"work": c.Works[0].ID, "edition": c.Editions[0].ID}
	}
	return root, s
}

func (s *session) short(tool string, args m) m {
	s.t.Helper()
	text, refused := s.try(tool, args)
	if refused || len(text) > answerBytes {
		s.t.Fatalf("%s: refused %v, %d bytes: %.300s", tool, refused, len(text), text)
	}
	return s.ask(tool, args)
}

func TestLongListsComeInParts(t *testing.T) {
	const files = 300
	root, s := bigLibrary(t, files)
	opened := s.short("open_catalogue", m{"folder": root})
	book := opened["books"].([]any)[0].(m)
	if book["more_lines_from"] == nil || opened["files_without_a_book_next_from"] == nil {
		t.Fatalf("a long answer does not say that there is more: %v", opened)
	}
	seen := map[string]bool{}
	for from := 0.0; ; {
		book = s.short("open_catalogue", m{"folder": root, "work": book["work"], "from": from})["books"].([]any)[0].(m)
		for _, line := range append(book["recorded"].([]any), book["unknown"].([]any)...) {
			seen[line.(string)] = true
		}
		next, more := book["more_lines_from"].(float64)
		if !more {
			break
		}
		from = next
	}
	if total := book["lines_total"].(float64); len(seen) != int(total) || total < files {
		t.Errorf("%d lines were shown of %v", len(seen), total)
	}
	loose := map[string]bool{}
	for from := 0.0; ; {
		part := s.short("open_catalogue", m{"folder": root, "show": "files_without_a_book", "from": from})
		for _, line := range part["files_without_a_book"].([]any) {
			loose[line.(string)] = true
		}
		next, more := part["files_without_a_book_next_from"].(float64)
		if !more {
			break
		}
		from = next
	}
	if len(loose) != files {
		t.Errorf("%d loose files were shown", len(loose))
	}

	// All the files go missing, and one new file could be any of them.
	for _, name := range []string{"A Made-Up Series of Pamphlets", "Unsorted Made-Up Papers"} {
		if err := os.Rename(filepath.Join(root, name), filepath.Join(t.TempDir(), "away")); err != nil {
			t.Fatal(err)
		}
	}
	write(t, root, "New.pdf", "x")
	sameDate(t, root, "New.pdf")
	listed := s.short("list_books", m{"folder": root})
	if b := listed["books"].([]any)[0].(m); len(b["possible_move_of"].([]any)) != movesShown || b["possible_moves_total"].(float64) != files {
		t.Errorf("possible moves = %v", b)
	}
	changes := map[string]bool{}
	for from := 0.0; ; {
		part := s.short("list_books", m{"folder": root, "show": "changes", "from": from})
		for _, line := range part["changes_to_catalogued_files"].([]any) {
			changes[line.(string)] = true
		}
		next, more := part["changes_next_from"].(float64)
		if !more {
			break
		}
		from = next
	}
	if len(changes) != 2*files {
		t.Errorf("%d changes were shown", len(changes))
	}
}

// Going back can change more than fits in one answer. Every line has to be
// given out before a yes is possible.
func TestALongRestoreIsShownToTheEnd(t *testing.T) {
	root, s := bigLibrary(t, 600)
	first := s.ask("open_catalogue", m{"folder": root, "show": "earlier_versions"})["earlier_versions"].([]any)
	oldest := first[len(first)-1].(m)["file"].(string)
	for _, broken := range []bool{false, true} {
		at := filepath.Join(root, catalogueFile)
		target := oldest
		if broken {
			target = first[0].(m)["file"].(string) // A version that holds a lot.
			writeFile(t, at, []byte("{ broken by hand"))
		}
		before := readFile(t, at)
		part := s.short("preview_catalogue", m{"folder": root, "restore_revision": target})
		if part["approval_code"] != nil || part["next_from"] == nil {
			t.Fatalf("a yes was possible before everything was shown: %v lines", len(part["changes"].([]any)))
		}
		s.refused("not been shown to the end", "save_catalogue", m{"folder": root, "revision": part["revision"], "approval_code": ""})
		s.refused("no line is skipped", "preview_catalogue", m{"folder": root, "continue_from": part["next_from"].(float64) + 1})
		s.refused("nothing else", "preview_catalogue", m{"folder": root, "continue_from": part["next_from"], "loose_files": []string{"x"}})
		lines := len(part["changes"].([]any))
		for part["next_from"] != nil {
			part = s.ask("preview_catalogue", m{"folder": root, "continue_from": part["next_from"]})
			lines += len(part["changes"].([]any))
		}
		if float64(lines) != part["change_count"] {
			t.Errorf("%d of %v lines were shown", lines, part["change_count"])
		}
		if !bytes.Equal(readFile(t, at), before) {
			t.Error("a preview changed the catalogue")
		}
		s.ask("save_catalogue", approval(root, part))
		if broken && len(holding(t, root, "broken by hand")) != 1 {
			t.Error("the unreadable catalogue was not kept once")
		}
		if n := len(onDisk(t, root).Changes); n != 1 {
			t.Errorf("the catalogue stores %d lines about one restore", n)
		}
	}
}

// What is written is exactly what the yes was for, however long that took.
func TestAnApprovalIsForExactBytes(t *testing.T) {
	root := smallLibrary(t)
	s := inside(t)
	preview := s.ask("preview_catalogue", inFolder(root, heron()))
	time.Sleep(1100 * time.Millisecond)
	s.ask("save_catalogue", approval(root, preview))
	if code := digest(readFile(t, filepath.Join(root, catalogueFile)))[:12]; code != preview["approval_code"] {
		t.Errorf("approved %v, saved %v", preview["approval_code"], code)
	}
}

func TestASmallChangeOfDateIsNoticed(t *testing.T) {
	root := smallLibrary(t)
	at := filepath.Join(root, "scan0001.pdf")
	when := time.Date(2024, 3, 1, 10, 0, 0, 250_000_000, time.UTC)
	touch := func(when time.Time) {
		t.Helper()
		if err := os.Chtimes(at, when, when); err != nil {
			t.Fatal(err)
		}
	}
	touch(when)
	s := inside(t)
	s.commit(root, m{"loose_files": []string{"scan0001.pdf"}})
	changes := func() any { return s.ask("list_books", m{"folder": root})["changes_to_catalogued_files_total"] }
	if changes() != 0.0 {
		t.Error("an unchanged file was called changed")
	}
	// Steps of 10 milliseconds are the finest that exFAT can store.
	for _, later := range []time.Duration{10 * time.Millisecond, 1900 * time.Millisecond} {
		touch(when.Add(later))
		if changes() != 1.0 {
			t.Errorf("a change of %v was missed", later)
		}
	}
}
