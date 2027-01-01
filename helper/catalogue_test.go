package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

// With this set, the test program behaves as the helper itself. That lets a
// test start the helper afresh, as Claude does.
const asHelper = "AQUEDUCT_TEST_AS_HELPER"

func TestMain(m *testing.M) {
	if os.Getenv(asHelper) != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

// session talks to one running helper.
type session struct {
	t   *testing.T
	in  io.WriteCloser
	out *bufio.Reader
	end func()
}

func startHelper(t *testing.T) *session {
	t.Helper()
	command := exec.Command(os.Args[0])
	command.Env = append(os.Environ(), asHelper+"=1")
	command.Stderr = os.Stderr
	in, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	s := &session{t: t, in: in, out: bufio.NewReader(out)}
	s.end = func() {
		in.Close()
		if err := command.Wait(); err != nil {
			t.Error(err)
		}
	}
	return s
}

// inside runs the tools in this program, for tests that need to interfere.
func inside(t *testing.T) *session {
	inRead, inWrite := io.Pipe()
	outRead, outWrite := io.Pipe()
	go func() { outWrite.CloseWithError(serve(inRead, outWrite, tools())) }()
	t.Cleanup(func() { inWrite.Close() })
	return &session{t: t, in: inWrite, out: bufio.NewReader(outRead)}
}

type m = map[string]any

// inFolder adds the folder to a request.
func inFolder(root string, args m) m {
	args["folder"] = root
	return args
}

// try calls a tool and returns its answer, and whether it was refused.
func (s *session) try(tool string, args m) (string, bool) {
	s.t.Helper()
	request, err := json.Marshal(m{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": m{"name": tool, "arguments": args}})
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.in.Write(append(request, '\n')); err != nil {
		s.t.Fatal(err)
	}
	line, err := s.out.ReadBytes('\n')
	if err != nil {
		s.t.Fatal(err)
	}
	var reply struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool
		}
		Error *rpcError
	}
	if err := json.Unmarshal(line, &reply); err != nil || reply.Error != nil {
		s.t.Fatalf("%s: %s", tool, line)
	}
	return reply.Result.Content[0].Text, reply.Result.IsError
}

func (s *session) ask(tool string, args m) m {
	s.t.Helper()
	text, refused := s.try(tool, args)
	if refused {
		s.t.Fatalf("%s was refused: %s", tool, text)
	}
	answer := m{}
	if err := json.Unmarshal([]byte(text), &answer); err != nil {
		s.t.Fatal(err)
	}
	return answer
}

func (s *session) refused(want, tool string, args m) {
	s.t.Helper()
	text, refused := s.try(tool, args)
	if !refused || !strings.Contains(text, want) {
		s.t.Errorf("%s should be refused with %q, but answered: %s", tool, want, text)
	}
}

func approval(root string, preview m) m {
	return m{"folder": root, "revision": preview["revision"], "approval_code": preview["approval_code"]}
}

func (s *session) commit(root string, proposal m) m {
	s.t.Helper()
	proposal["folder"] = root
	preview := s.ask("preview_catalogue", proposal)
	if preview["approval_code"] == nil {
		s.t.Fatalf("nothing to approve: %v", preview)
	}
	return s.ask("save_catalogue", approval(root, preview))
}

func suggest(value string) m {
	return m{"value": value, "status": suggested, "source": "file_name", "reason": "In the file name"}
}

func smallLibrary(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, "Birds/The Made-Up Heron.epub", "heron")
	write(t, root, "Birds/The Made-Up Heron.pdf", "heron pdf")
	write(t, root, "scan0001.pdf", "?")
	write(t, root, "notes.txt", "mine")
	return root
}

// books is everything in the folder except Aqueduct's own two names. The folder
// itself is left out too, because its date changes when a catalogue is added.
func books(t *testing.T, root string) string {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, entry := range entries {
		if entry.Name() != catalogueFile && entry.Name() != historyFolder {
			out.WriteString(snapshot(t, filepath.Join(root, entry.Name())))
		}
	}
	return out.String()
}

func onDisk(t *testing.T, root string) *catalogue {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, catalogueFile))
	if err != nil {
		t.Fatal(err)
	}
	c, err := parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func heron() m {
	return m{"books": []m{{
		"key": "heron", "title": suggest("The Made-Up Heron"),
		"files":    []string{"Birds/The Made-Up Heron.epub"},
		"shelf":    m{"value": "Birds", "status": suggested, "source": "folder_name", "reason": "It is in the folder Birds"},
		"subjects": []m{{"value": "Herons", "status": suggested, "source": "file_name", "reason": "The word Heron is in the title"}},
	}, {
		"key": "scan", "files": []string{"scan0001.pdf"},
	}}, "links": []m{{"from": "scan", "to": "heron", "kind": "related", "status": suggested, "source": "claude", "reason": "Both are short"}}}
}

// The whole loop: look, preview, approve, save, open in a fresh helper,
// correct, and go back.
func TestCatalogueLoopAcrossFreshHelpers(t *testing.T) {
	root := smallLibrary(t)
	everything, theBooks := snapshot(t, root), books(t, root)

	first := startHelper(t)
	listed := first.ask("list_books", m{"folder": root})
	if listed["not_catalogued"] != 3.0 || listed["complete"] != true {
		t.Errorf("list = %v", listed)
	}
	proposal := heron()
	proposal["folder"] = root
	preview := first.ask("preview_catalogue", proposal)
	shown, _ := json.Marshal(preview["changes"])
	for _, want := range []string{"The Made-Up Heron", "In the file name", "Both are short", "scan0001.pdf", "It is in the folder Birds"} {
		if !strings.Contains(string(shown), want) {
			t.Errorf("the preview does not show %q: %s", want, shown)
		}
	}
	if preview["file"] != filepath.Join(root, catalogueFile) || preview["revision"] != 1.0 || preview["recorded_as_the_readers_decision"] != 0.0 {
		t.Errorf("preview = %v", preview)
	}
	if changes := differences(everything, snapshot(t, root)); changes != "" {
		t.Fatalf("a preview changed something:\n%s", changes)
	}
	saved := first.ask("save_catalogue", approval(root, preview))
	if saved["titles_unknown"] != 1.0 || saved["titles_suggested"] != 1.0 {
		t.Errorf("saved = %v", saved)
	}
	first.end()
	original, err := os.ReadFile(filepath.Join(root, catalogueFile))
	if err != nil {
		t.Fatal(err)
	}
	before := onDisk(t, root)

	second := startHelper(t)
	opened := second.ask("open_catalogue", m{"folder": root, "find": "heron"})
	if opened["state"] != stateReady || opened["revision"] != 1.0 || opened["matching"] != 1.0 {
		t.Errorf("opened = %v", opened)
	}
	id := opened["books"].([]any)[0].(m)["work"].(string)
	result := second.commit(root, m{"books": []m{
		{"work": id, "title": m{"value": "The Invented Heron", "status": confirmed, "source": "reader"}, "shelf": m{"status": chosen}},
	}})
	second.end()

	after := onDisk(t, root)
	if after.Revision != 2 || after.LibraryID != before.LibraryID || after.Works[0].ID != before.Works[0].ID || after.Files[0].ID != before.Files[0].ID {
		t.Error("the correction changed an ID or the revision is wrong")
	}
	if w := after.Works[0]; w.Title.Value != "The Invented Heron" || w.Title.Status != confirmed ||
		w.Shelf.Status != chosen || w.Shelf.Source != "folder_name" {
		t.Errorf("work = %+v", w)
	}
	if w := after.Works[1]; w.Title.Status != unknown || w.Title.Value != "" || w.Authors.Status != unknown {
		t.Errorf("an unknown detail did not stay unknown: %+v", w)
	}
	earlier := filepath.Join(root, filepath.FromSlash(result["earlier_version"].(string)))
	if kept, err := os.ReadFile(earlier); err != nil || !bytes.Equal(kept, original) {
		t.Errorf("revision 1 was not kept as it was: %v", err)
	}
	if after.Previous.SHA256 != digest(original) {
		t.Error("revision 2 does not name revision 1 correctly")
	}

	third := startHelper(t)
	third.commit(root, m{"restore_revision": filepath.Base(earlier)})
	third.end()
	if c := onDisk(t, root); c.Revision != 3 || c.Works[0].Title.Value != "The Made-Up Heron" {
		t.Errorf("going back gave revision %d with %q", c.Revision, c.Works[0].Title.Value)
	}
	if changes := differences(theBooks, books(t, root)); changes != "" {
		t.Errorf("a book changed:\n%s", changes)
	}
}

func TestSuggestionsNeverReplaceTheReader(t *testing.T) {
	root := smallLibrary(t)
	s := inside(t)
	s.commit(root, heron())
	c := onDisk(t, root)
	id, other := c.Works[0].ID, c.Works[1].ID
	link := func(status, reason string) m {
		return m{"from": other, "to": id, "kind": "related", "status": status, "source": "reader", "reason": reason}
	}
	s.commit(root, m{"books": []m{{"work": id, "title": m{"status": confirmed, "source": "reader"},
		"subjects": []m{{"value": "herons", "status": rejected, "source": "reader"}}}}, "links": []m{link(rejected, "")}})
	c = onDisk(t, root)
	if w := c.Works[0]; w.Title.Source != "file_name" || w.Title.Reason != "In the file name" || w.Title.Status != confirmed {
		t.Errorf("a yes should keep where the title came from: %+v", w.Title)
	}

	again := s.ask("preview_catalogue", m{"folder": root, "books": []m{{"work": id, "title": suggest("Another Title"),
		"subjects": []m{{"value": "Herons", "status": suggested, "source": "claude", "reason": "I still think so"}}}},
		"links": []m{{"from": other, "to": id, "kind": "related", "status": suggested, "source": "claude", "reason": "Again"}}})
	if again["nothing_to_save"] != true || len(again["suggestions_not_used_because_the_reader_decided"].([]any)) != 3 {
		t.Errorf("a suggestion got past the reader: %v", again)
	}
	if turned := s.ask("preview_catalogue", m{"folder": root, "links": []m{{"from": id, "to": other, "kind": "related",
		"status": suggested, "source": "claude", "reason": "The other way round"}}}); turned["nothing_to_save"] != true {
		t.Errorf("a rejected link came back the other way round: %v", turned)
	}
	s.refused("a decision, not a suggestion", "preview_catalogue", m{"folder": root, "books": []m{{"work": other,
		"title": m{"value": "X", "status": suggested, "source": "reader", "reason": "said so"}}}})
	s.refused("needs a reason", "preview_catalogue", m{"folder": root, "books": []m{{"work": other,
		"title": m{"value": "X", "status": suggested, "source": "claude"}}}})
	s.commit(root, m{"books": []m{{"work": id, "title": m{"status": unknown, "source": "reader"}}}})
	if w := onDisk(t, root).Works[0]; w.Title.Status != unknown {
		t.Errorf("the reader could not clear a title: %+v", w.Title)
	}
}

func TestApprovalFitsOnePreviewOnly(t *testing.T) {
	root := smallLibrary(t)
	s := inside(t)
	proposal := heron()
	proposal["folder"] = root
	old := s.ask("preview_catalogue", proposal)
	latest := s.ask("preview_catalogue", proposal)
	untouched := snapshot(t, root)
	s.refused("no preview with that code", "save_catalogue", approval(root, old))
	wrong := approval(root, latest)
	wrong["revision"] = 7
	s.refused("not the one in the preview", "save_catalogue", wrong)
	elsewhere := approval(root, latest)
	elsewhere["folder"] = filepath.Join(root, "Birds")
	s.refused("not the one in the preview", "save_catalogue", elsewhere)
	if changes := differences(untouched, snapshot(t, root)); changes != "" {
		t.Fatalf("a refused save changed something:\n%s", changes)
	}

	// A catalogue that appears or changes after the preview is never replaced.
	write(t, root, catalogueFile, "mine")
	s.refused("a catalogue has appeared", "save_catalogue", approval(root, latest))
	if err := os.Remove(filepath.Join(root, catalogueFile)); err != nil {
		t.Fatal(err)
	}
	s.ask("save_catalogue", approval(root, latest))
	s.refused("no preview with that code", "save_catalogue", approval(root, latest))

	id := onDisk(t, root).Works[0].ID
	change := m{"folder": root, "books": []m{{"work": id, "title": suggest("Something Else")}}}
	stale, other := s.ask("preview_catalogue", change), inside(t)
	other.commit(root, m{"books": []m{{"work": id, "title": m{"status": confirmed, "source": "reader"}}}})
	s.refused("changed since the preview", "save_catalogue", approval(root, stale))
	if w := onDisk(t, root).Works[0]; w.Title.Value != "The Made-Up Heron" || w.Title.Status != confirmed {
		t.Errorf("a stale approval changed the catalogue: %+v", w.Title)
	}
}

func TestAnInterruptedSaveLeavesAWholeCatalogue(t *testing.T) {
	stop := errors.New("the drive was unplugged")
	for _, step := range []string{"write", "replace", "gap", "keep"} {
		t.Run(step, func(t *testing.T) {
			root := smallLibrary(t)
			s := inside(t)
			s.commit(root, heron())
			theBooks := books(t, root)
			before, err := os.ReadFile(filepath.Join(root, catalogueFile))
			if err != nil {
				t.Fatal(err)
			}
			id := onDisk(t, root).Works[1].ID
			change := m{"folder": root, "books": []m{{"work": id, "title": suggest("Found It")}}}
			preview := s.ask("preview_catalogue", change)
			beforeStep = func(at string) error {
				if at == step {
					return stop
				}
				return nil
			}
			defer func() { beforeStep = func(string) error { return nil } }()
			s.refused("unplugged", "save_catalogue", approval(root, preview))
			beforeStep = func(string) error { return nil }

			now, err := os.ReadFile(filepath.Join(root, catalogueFile))
			if err != nil {
				t.Fatal(err)
			}
			if step != "keep" && !bytes.Equal(now, before) {
				t.Error("the catalogue changed although the save failed")
			}
			if kept, err := os.ReadFile(filepath.Join(root, historyFolder, onDiskFrom(t, before).historyName())); err != nil || !bytes.Equal(kept, before) {
				t.Errorf("the earlier version is not recoverable: %v", err)
			}
			fresh := inside(t)
			if opened := fresh.ask("open_catalogue", m{"folder": root}); opened["state"] != stateReady {
				t.Errorf("after the interruption: %v", opened)
			}
			// The same approval may be tried again while nothing has changed.
			if step != "keep" {
				s.ask("save_catalogue", approval(root, preview))
			}
			fresh.commit(root, m{"books": []m{{"work": id, "title": m{"status": confirmed, "source": "reader"}}}})
			if c := onDisk(t, root); c.Revision != 3 || c.Works[1].Title.Value != "Found It" {
				t.Errorf("revision %d has %q", c.Revision, c.Works[1].Title.Value)
			}
			if changes := differences(theBooks, books(t, root)); changes != "" {
				t.Errorf("a book changed:\n%s", changes)
			}
		})
	}
}

func onDiskFrom(t *testing.T, data []byte) *catalogue {
	t.Helper()
	c, err := parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestShortcutsAreNeverWrittenThrough(t *testing.T) {
	outside := t.TempDir()
	write(t, outside, "Precious.epub", "do not touch")
	untouched := snapshot(t, outside)
	for _, own := range []string{catalogueFile, historyFolder} {
		for _, when := range []string{"before the preview", "after the preview"} {
			root := smallLibrary(t)
			target := filepath.Join(outside, "Precious.epub")
			if own == historyFolder {
				target = outside
			}
			plant := func() {
				if err := os.Symlink(target, filepath.Join(root, own)); err != nil {
					t.Skip("this computer does not allow symbolic links:", err)
				}
			}
			s := inside(t)
			proposal := heron()
			proposal["folder"] = root
			if when == "before the preview" {
				plant()
				if own == catalogueFile {
					if opened := s.ask("open_catalogue", m{"folder": root}); opened["state"] != stateUnreadable {
						t.Errorf("state = %v", opened["state"])
					}
				} else {
					s.refused("left alone", "open_catalogue", m{"folder": root})
				}
				s.refused("left alone", "preview_catalogue", proposal)
			} else {
				preview := s.ask("preview_catalogue", proposal)
				plant()
				s.refused("left alone", "save_catalogue", approval(root, preview))
			}
		}
	}
	if changes := differences(untouched, snapshot(t, outside)); changes != "" {
		t.Errorf("something outside the library changed:\n%s", changes)
	}
}

func TestOneSaveAtATime(t *testing.T) {
	root := smallLibrary(t)
	s := inside(t)
	s.commit(root, heron())
	preview := s.ask("preview_catalogue", m{"folder": root, "books": []m{{"work": onDisk(t, root).Works[1].ID, "title": suggest("Later")}}})
	l, err := openLibrary(root)
	if err != nil {
		t.Fatal(err)
	}
	defer l.close()
	release, err := lockHistory(l.root)
	if err != nil {
		t.Fatal(err)
	}
	s.refused("another Aqueduct session", "save_catalogue", approval(root, preview))
	release()
	s.ask("save_catalogue", approval(root, preview))
}

func TestAReadOnlyCatalogueIsLeftAlone(t *testing.T) {
	root := smallLibrary(t)
	s := inside(t)
	s.commit(root, heron())
	at := filepath.Join(root, catalogueFile)
	preview := s.ask("preview_catalogue", m{"folder": root, "books": []m{{"work": onDisk(t, root).Works[1].ID, "title": suggest("Later")}}})
	if err := os.Chmod(at, 0o444); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(at, 0o644)
	s.refused("read-only", "save_catalogue", approval(root, preview))
}

func TestLookingAgainAddsNothing(t *testing.T) {
	root := smallLibrary(t)
	s := inside(t)
	s.commit(root, heron())
	again := s.ask("preview_catalogue", m{"folder": root, "include_file_changes": true})
	if again["nothing_to_save"] != true || again["approval_code"] != nil {
		t.Errorf("an unchanged folder gave a new revision: %v", again)
	}
	s.refused("already catalogued", "preview_catalogue", func() m { p := heron(); p["folder"] = root; return p }())

	// The second format of a book is added to it, as its own edition.
	c := onDisk(t, root)
	s.commit(root, m{"books": []m{{"work": c.Works[0].ID, "files": []string{"Birds/The Made-Up Heron.pdf"}}}})
	c = onDisk(t, root)
	if len(c.Works) != 2 || len(c.Editions) != 3 || len(c.Files) != 3 || c.Editions[2].Work.Status != suggested {
		t.Errorf("%d works, %d editions, %d files", len(c.Works), len(c.Editions), len(c.Files))
	}
	if listed := s.ask("list_books", m{"folder": root}); listed["not_catalogued"] != 0.0 {
		t.Errorf("list = %v", listed)
	}
}

func TestFilesThatChangeMoveOrGoMissing(t *testing.T) {
	root := smallLibrary(t)
	s := inside(t)
	s.commit(root, heron())
	c := onDisk(t, root)
	heronFile, scanFile := c.Files[0].ID, c.Files[1].ID

	write(t, root, "scan0001.pdf", "a longer file now")
	old := filepath.Join(root, "Birds", "The Made-Up Heron.epub")
	if err := os.Rename(old, filepath.Join(root, "Heron, renamed.epub")); err != nil {
		t.Fatal(err)
	}
	listed := s.ask("list_books", m{"folder": root})
	if listed["changes_to_catalogued_files_total"] != 2.0 {
		t.Errorf("list = %v", listed)
	}
	for _, b := range listed["books"].([]any) {
		moves := b.(m)["possible_move_of"]
		if renamed := b.(m)["path"] == "Heron, renamed.epub"; renamed != (moves != nil) || renamed && moves.([]any)[0] != heronFile {
			t.Errorf("possible move = %v", b)
		}
	}
	s.commit(root, m{"include_file_changes": true})
	c = onDisk(t, root)
	if f := c.Files[0]; f.Availability != isUnavailable || f.LocalOnly.Path != "Birds/The Made-Up Heron.epub" || f.Edition.ID == "" {
		t.Errorf("a missing file should keep its record: %+v", f)
	}
	if f := c.Files[1]; f.ID != scanFile || len(f.Observations) != 2 || *f.Observations[1].Bytes != 17 {
		t.Errorf("a changed file should gain an observation: %+v", f)
	}
	s.commit(root, m{"moved_files": []m{{"file": heronFile, "path": "Heron, renamed.epub"}}})
	if f := onDisk(t, root).Files[0]; f.ID != heronFile || f.Availability != isHere || f.LocalOnly.Path != "Heron, renamed.epub" {
		t.Errorf("a confirmed move should keep the record: %+v", f)
	}
	s.refused("still where it was", "preview_catalogue", m{"folder": root, "moved_files": []m{{"file": scanFile, "path": "Birds/The Made-Up Heron.pdf"}}})
}

func TestPlacesThatCannotBeReadAreNotCalledMissing(t *testing.T) {
	c := newCatalogue()
	size := int64(5)
	seen := observation{Number: 1, Bytes: &size, Modified: "2024-01-01T10:00:00Z", FirstSeen: "2024-01-01T10:00:00Z"}
	for _, at := range []string{"Locked/A.epub", "Gone.epub", "Rounded.epub"} {
		c.Files = append(c.Files, file{ID: at, Format: "epub", Availability: isHere, LocalOnly: location{at}, Observations: []observation{seen}})
	}
	news := fileNews(c, &survey{unreadable: []string{"Locked"}, books: []bookFile{
		{Path: "Rounded.epub", Format: "epub", Bytes: &size, Modified: "2024-01-01T10:00:00.000Z", Availability: isHere}}})
	if len(news) != 2 || !strings.Contains(news["Locked/A.epub"].Note, "could not be read") || !strings.Contains(news["Gone.epub"].Note, "Not found") {
		t.Errorf("news = %+v", news)
	}
	news = fileNews(c, &survey{unreadable: []string{"."}})
	if len(news) != 3 || strings.Contains(news["Gone.epub"].Note, "Not found") {
		t.Errorf("an unplugged drive should not look like missing books: %+v", news)
	}
}

func TestCloudOnlyFilesKeepTheirName(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".Cloudy.epub.icloud", "stub")
	s := inside(t)
	s.commit(root, m{"books": []m{{"files": []string{"Cloudy.epub"}, "title": suggest("Cloudy")}}})
	if f := onDisk(t, root).Files[0]; f.Availability != isInCloud || f.Observations[0].Bytes != nil {
		t.Errorf("file = %+v", f)
	}
	if err := os.Remove(filepath.Join(root, ".Cloudy.epub.icloud")); err != nil {
		t.Fatal(err)
	}
	write(t, root, "Cloudy.epub", "downloaded")
	s.commit(root, m{"include_file_changes": true})
	if c := onDisk(t, root); len(c.Files) != 1 || c.Files[0].Availability != isHere || len(c.Files[0].Observations) != 2 {
		t.Errorf("files = %+v", c.Files)
	}

	// A catalogue that is itself only in iCloud is never mistaken for none.
	hidden := t.TempDir()
	write(t, hidden, "."+catalogueFile+".icloud", "stub")
	if opened := s.ask("open_catalogue", m{"folder": hidden}); opened["state"] != stateUnreadable || !strings.Contains(opened["problem"].(string), "only in the cloud") {
		t.Errorf("opened = %v", opened)
	}
	s.refused("only in the cloud", "list_books", m{"folder": hidden})
	s.refused("only in the cloud", "preview_catalogue", inFolder(hidden, heron()))
}

func TestChangesMadeOutsideAqueduct(t *testing.T) {
	root := smallLibrary(t)
	s := inside(t)
	s.commit(root, heron())
	at := filepath.Join(root, catalogueFile)
	saved, err := os.ReadFile(at)
	if err != nil {
		t.Fatal(err)
	}
	id := onDisk(t, root).Works[0].ID
	edited := bytes.Replace(saved, []byte(`"value": "The Made-Up Heron"`), []byte(`"value": "My Heron Book"`), 1)
	if err := os.WriteFile(at, edited, 0o644); err != nil {
		t.Fatal(err)
	}
	if opened := s.ask("open_catalogue", m{"folder": root}); opened["state"] != stateEditedOutside {
		t.Errorf("opened = %v", opened["state"])
	}
	proposal := m{"folder": root, "books": []m{{"work": id, "title": suggest("The Made-Up Heron")}}}
	s.refused("changed outside Aqueduct", "preview_catalogue", proposal)
	proposal["keep_outside_edits"] = true
	s.commit(root, proposal)
	if w := onDisk(t, root).Works[0]; w.Title.Value != "My Heron Book" || w.Title.Status != chosen || w.Title.Source != "reader" {
		t.Errorf("the reader's edit was lost: %+v", w.Title)
	}
	for _, version := range [][]byte{saved, edited} {
		if !inHistory(t, root, version) {
			t.Error("a version from before is missing from the history")
		}
	}

	// A broken or unfamiliar file is left where it is. Neither a change nor going
	// back may take its place, because nobody can say what it holds.
	good, err := os.ReadFile(at)
	if err != nil {
		t.Fatal(err)
	}
	for problem, broken := range map[string][]byte{
		"not valid JSON":   good[:len(good)/2],
		"not recognise":    bytes.Replace(good, []byte(`"about"`), []byte(`"my_notes": "x", "about"`), 1),
		"written twice":    bytes.Replace(good, []byte(`"revision": 2,`), []byte(`"revision": 2, "revision": 2,`), 1),
		"format version 9": bytes.Replace(good, []byte(`"schema_version": 1`), []byte(`"schema_version": 9`), 1),
	} {
		if err := os.WriteFile(at, broken, 0o644); err != nil {
			t.Fatal(err)
		}
		kept := snapshot(t, root)
		version := onDiskFrom(t, good).historyName()
		s.refused(problem, "preview_catalogue", proposal)
		s.refused(problem, "preview_catalogue", m{"folder": root, "restore_revision": version})
		s.refused("get help", "preview_catalogue", m{"folder": root, "restore_revision": version})
		s.refused("no preview", "save_catalogue", m{"folder": root, "revision": 3, "approval_code": digest(good)[:12]})
		s.refused("nobody can say which books", "list_books", m{"folder": root})

		// Looking at an earlier version is still possible, and changes nothing.
		opened := s.ask("open_catalogue", m{"folder": root})
		if opened["state"] != stateUnreadable || opened["showing_earlier_version"] != nil || len(opened["books"].([]any)) != 0 {
			t.Errorf("%s: opened = %v", problem, opened)
		}
		for _, choice := range []string{problem, "open_catalogue with version", "get help"} {
			if !strings.Contains(opened["problem"].(string), choice) {
				t.Errorf("the reader was not told %q: %v", choice, opened["problem"])
			}
		}
		looked := s.ask("open_catalogue", m{"folder": root, "version": version, "find": "My Heron Book"})
		if looked["state"] != stateUnreadable || looked["showing_earlier_version"] != version || looked["matching"] != 1.0 {
			t.Errorf("%s: looked = %v", problem, looked)
		}
		if changes := differences(kept, snapshot(t, root)); changes != "" {
			t.Errorf("%s: something was changed:\n%s", problem, changes)
		}
	}
	s.refused("no earlier version called", "open_catalogue", m{"folder": root, "version": "../" + catalogueFile})
	if err := os.WriteFile(at, good, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.Rename(at, filepath.Join(t.TempDir(), "elsewhere.json")); err != nil {
		t.Fatal(err)
	}
	s.refused("earlier versions are still", "preview_catalogue", m{"folder": root, "loose_files": []string{"scan0001.pdf"}})
	last := s.ask("open_catalogue", m{"folder": root})["earlier_versions"].([]any)[1].(m)
	s.commit(root, m{"restore_revision": last["file"]})
	if c := onDisk(t, root); c.Revision != 3 || c.Previous.Revision != int(last["revision"].(float64)) {
		t.Errorf("after the catalogue went missing: revision %d from %+v", c.Revision, c.Previous)
	}
}

func inHistory(t *testing.T, root string, data []byte) bool {
	t.Helper()
	found := false
	err := filepath.WalkDir(filepath.Join(root, historyFolder), func(at string, entry fs.DirEntry, err error) error {
		if err == nil && historyName.MatchString(entry.Name()) {
			kept, readErr := os.ReadFile(at)
			found = found || readErr == nil && bytes.Equal(kept, data)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// A strange character in a file name must not be able to fake or hide a line.
func TestAPreviewShowsStrangeNamesPlainly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not allow these names")
	}
	root := t.TempDir()
	write(t, root, "A\nB\u202efdp.epub", "x")
	s := inside(t)
	preview := s.ask("preview_catalogue", m{"folder": root, "loose_files": []string{"A\nB\u202efdp.epub"}})
	line := preview["changes"].([]any)[0].(string)
	if strings.ContainsAny(line, "\n\u202e") || !strings.Contains(line, `A\nB\u202efdp.epub`) {
		t.Errorf("line = %q", line)
	}
}

func TestATooLongPreviewIsRefused(t *testing.T) {
	c := change{Record: "work_000000000000", What: "title", After: strings.Repeat("x", 500), Status: suggested, Reason: strings.Repeat("y", 300)}
	if !fitsOnePreview(make([]change, changesPerPreview), nil) || fitsOnePreview(make([]change, changesPerPreview+1), nil) {
		t.Error("the number of changes is not limited as documented")
	}
	many := make([]change, 100)
	for i := range many {
		many[i] = c
	}
	if fitsOnePreview(many, nil) {
		t.Error("a preview too long to show whole was allowed")
	}
}

func TestProposalsAreCheckedStrictly(t *testing.T) {
	root := smallLibrary(t)
	s := inside(t)
	untouched := snapshot(t, root)
	for want, p := range map[string]m{
		"unknown field":          {"boks": []m{}},
		"not seen in the folder": {"books": []m{{"files": []string{"../elsewhere.epub"}}}},
		"at least one file":      {"books": []m{{"title": suggest("A Book Nobody Has")}}},
		"no book with the ID":    {"books": []m{{"work": "work_000000000000", "title": suggest("X")}}},
		"not in the catalogue":   {"links": []m{{"from": "a", "to": "b", "kind": "related", "status": suggested, "source": "claude", "reason": "x"}}},
		"longer than 300":        {"books": []m{{"files": []string{"scan0001.pdf"}, "title": m{"value": "X", "status": suggested, "source": "claude", "reason": strings.Repeat("long ", 100)}}}},
		"line break":             {"books": []m{{"files": []string{"scan0001.pdf"}, "title": m{"value": "X", "status": suggested, "source": "claude", "reason": "two\nlines"}}}},
		"no earlier version":     {"restore_revision": "../../secret.json"},
		"used alone":             {"restore_revision": "x", "include_file_changes": true},
	} {
		p["folder"] = root
		s.refused(want, "preview_catalogue", p)
	}
	if changes := differences(untouched, snapshot(t, root)); changes != "" {
		t.Errorf("a refused proposal changed something:\n%s", changes)
	}
}

func TestValidationCatchesABrokenCatalogue(t *testing.T) {
	root := smallLibrary(t)
	s := inside(t)
	s.commit(root, heron())
	good := onDisk(t, root)
	for what, damage := range map[string]func(*catalogue){
		"points to something that does not exist": func(c *catalogue) { c.Files[0].Edition.ID = "ed_000000000000" },
		"does not say which book":                 func(c *catalogue) { c.Editions[0].Work = pointer{stated: stated{Status: unknown}} },
		"used twice":                              func(c *catalogue) { c.Works[1].ID = c.Works[0].ID },
		"not a valid":                             func(c *catalogue) { c.Works[0].ID = "work_../../x" },
		"joins a book to itself":                  func(c *catalogue) { c.Links[0].To = c.Links[0].From },
		"joins a book that does not exist":        func(c *catalogue) { c.Links[0].To = "work_000000000000" },
		"recorded twice": func(c *catalogue) {
			c.Links = append(c.Links, c.Links[0])
			c.Links[1].ID = newID("link")
		},
		"has no reason":               func(c *catalogue) { c.Links[0].Reason = "" },
		"not both":                    func(c *catalogue) { c.Works[1].Title.Status = confirmed },
		"not inside the library":      func(c *catalogue) { c.Files[0].LocalOnly.Path = "Birds/../../x.epub" },
		"have the same path":          func(c *catalogue) { c.Files[0].LocalOnly.Path = c.Files[1].LocalOnly.Path },
		"unknown availability":        func(c *catalogue) { c.Files[0].Availability = "deleted" },
		"not numbered in order":       func(c *catalogue) { c.Files[0].Observations[0].Number = 4 },
		"must name the one before":    func(c *catalogue) { c.Revision = 2 },
		"is not one of":               func(c *catalogue) { c.Works[0].Title.Status = "certain" },
		"subject that does not exist": func(c *catalogue) { c.Works[0].Subjects[0].ID = "subj_000000000000" },
	} {
		bad, err := good.copy()
		if err != nil {
			t.Fatal(err)
		}
		damage(bad)
		if err := bad.validate(); err == nil || !strings.Contains(err.Error(), what) {
			t.Errorf("want %q, got %v", what, err)
		}
	}
	for _, at := range []string{"", ".", "/x.epub", "../x.epub", "a//x.epub", `..\x.epub`, `\\server\x.epub`, "a/./x.epub", "a\x00.epub"} {
		if insideLibrary(at) {
			t.Errorf("%q should not count as inside the library", at)
		}
	}
}

// The document people read has to describe the file the helper writes.
func TestTheDocumentedExampleIsValid(t *testing.T) {
	text, err := os.ReadFile(filepath.Join("..", "docs", "catalogue-format.md"))
	if err != nil {
		t.Fatal(err)
	}
	example := regexp.MustCompile("(?s)```json\r?\n(.*?)```").FindSubmatch(text)
	if example == nil {
		t.Fatal("found no example")
	}
	c, err := parse(example[1])
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{catalogueFile, historyFolder, unknown, suggested, confirmed, chosen, kept, rejected, revised, isHere, isInCloud, isUnavailable} {
		if !strings.Contains(string(text), "`"+value) {
			t.Errorf("the document does not explain %s", value)
		}
	}
	for _, value := range append(append([]string{}, sources...), linkKinds...) {
		if !strings.Contains(string(text), "`"+value+"`") {
			t.Errorf("the document does not list %s", value)
		}
	}
	if c.About != catalogueAbout {
		t.Error("the example's opening line is out of date")
	}
}

// Only the storage code may write a lasting file, and nothing may delete one.
func TestOnlyTheStorageCodeWrites(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	deletes := regexp.MustCompile(`\.(Remove|RemoveAll|Truncate|Unlink|DeleteFile)\(|O_TRUNC`)
	writes := regexp.MustCompile(`\.(Create|WriteFile|OpenFile|Rename|Link|Symlink|Mkdir|MkdirAll|Chmod|Chtimes)\(`)
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		code, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if name != "store.go" && bytes.Contains(code, []byte("renameNew(root,")) || bytes.Contains(code, []byte(".Rename(")) || bytes.Contains(code, []byte(".Link(")) {
			t.Errorf("%s can rename without the check that the name is free", name)
		}
		if found := deletes.Find(code); found != nil {
			t.Errorf("%s can delete or empty a file: %s", name, found)
		}
		// The Windows lock needs one small file of its own.
		if found := writes.FindAll(code, -1); name != "store.go" && len(found) > 0 && !(name == "platform_windows.go" && len(found) == 1) {
			t.Errorf("%s can write a file: %s", name, found)
		}
	}
}

func TestDatesAreNotNoise(t *testing.T) {
	root := smallLibrary(t)
	s := inside(t)
	s.commit(root, heron())
	at := filepath.Join(root, "scan0001.pdf")
	info, err := os.Stat(at)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(at, time.Time{}, info.ModTime().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if listed := s.ask("list_books", m{"folder": root}); listed["changes_to_catalogued_files_total"] != 1.0 {
		t.Errorf("a new date should be noticed: %v on %s", listed, runtime.GOOS)
	}
}
