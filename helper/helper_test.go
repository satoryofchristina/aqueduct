package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func write(t *testing.T, root, name, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// snapshot records every name, size, date and byte under a folder. It asks for
// each item directly, because Windows can report out-of-date folder times in a
// folder listing.
func snapshot(t *testing.T, root string) string {
	t.Helper()
	var out strings.Builder
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		fmt.Fprintf(&out, "%s %d %s %s\n", path, info.Size(), info.Mode(), info.ModTime())
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(&out, "%x\n", data)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// differences lists the snapshot lines that are not the same.
func differences(before, after string) string {
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	var out strings.Builder
	for i := range max(len(a), len(b)) {
		var x, y string
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			fmt.Fprintf(&out, "before: %s\nafter:  %s\n", x, y)
		}
	}
	return out.String()
}

func awkwardLibrary(t *testing.T, root string) {
	t.Helper()
	write(t, root, "Philosophy/One & Two.epub", "12345")
	write(t, root, "Philosophy/Deep/Three.PDF", "123")
	write(t, root, "Philosophy/._One & Two.epub", "mac twin")
	write(t, root, "Philosophy/.DS_Store", "x")
	write(t, root, "Empty.mobi", "")
	write(t, root, "notes.txt", "not a book")
	write(t, root, ".Cloudy.epub.icloud", "stub")
	write(t, root, "Apple Book.epub/META-INF/container.xml", "<x/>")
	write(t, root, "Calibre/metadata.db", "db")
	write(t, root, "$RECYCLE.BIN/deleted.epub", "gone")
}

// Two snapshots with nothing in between must match. Otherwise a difference
// after a scan would say nothing about the scan.
func TestSnapshotIsSteady(t *testing.T) {
	root := t.TempDir()
	awkwardLibrary(t, root)
	if changes := differences(snapshot(t, root), snapshot(t, root)); changes != "" {
		t.Fatalf("the snapshot itself is not steady:\n%s", changes)
	}
}

func TestScanCountsBooksAndChangesNothing(t *testing.T) {
	root := t.TempDir()
	awkwardLibrary(t, root)

	before := snapshot(t, root)
	report, err := scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if changes := differences(before, snapshot(t, root)); changes != "" {
		t.Fatalf("the scan changed something in the folder:\n%s", changes)
	}

	if report.Books != 5 {
		t.Errorf("books = %d, want 5", report.Books)
	}
	if report.BookBytes != 8 {
		t.Errorf("book bytes = %d, want 8", report.BookBytes)
	}
	if report.ByFormat["epub"] != 3 || report.ByFormat["pdf"] != 1 || report.ByFormat["mobi"] != 1 {
		t.Errorf("by format = %v", report.ByFormat)
	}
	if report.OtherFiles != 2 {
		t.Errorf("other files = %d, want 2", report.OtherFiles)
	}
	if report.Folders != 3 {
		t.Errorf("folders = %d, want 3", report.Folders)
	}
	for _, key := range []string{"empty", "cloud_only", "apple_books_folders", "calibre_library"} {
		if f := report.NeedsAttention[key]; f == nil || f.Count != 1 {
			t.Errorf("%s = %+v, want one", key, f)
		}
	}
	if !report.Complete {
		t.Error("the scan should be complete")
	}
}

func TestScanDoesNotFollowLinks(t *testing.T) {
	outside, root := t.TempDir(), t.TempDir()
	write(t, outside, "Hidden.epub", "x")
	if err := os.Symlink(outside, filepath.Join(root, "Elsewhere")); err != nil {
		t.Skip("this computer does not allow links to be created:", err)
	}
	report, err := scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if report.Books != 0 || report.NeedsAttention["links_not_followed"] == nil {
		t.Errorf("the scan followed a link: %+v", report)
	}
}

func TestScanFindsLongPaths(t *testing.T) {
	root := t.TempDir()
	part := strings.Repeat("a", 100)
	write(t, root, part+"/"+part+"/"+part+"/Long.epub", "x")
	report, err := scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if report.Books != 1 || report.NeedsAttention["long_path"] == nil {
		t.Errorf("long path was missed: %+v", report)
	}
}

func TestScanSaysWhenItIsIncomplete(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("a folder cannot be made unreadable this way here")
	}
	root := t.TempDir()
	write(t, root, "Locked/Book.epub", "x")
	locked := filepath.Join(root, "Locked")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o755)
	report, err := scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if report.Complete || report.NeedsAttention["unreadable"] == nil {
		t.Errorf("an unreadable folder was not reported: %+v", report)
	}
}

func TestExamplesAreLimitedButCountsAreNot(t *testing.T) {
	f := &finding{}
	for range 25 {
		f.add("x")
	}
	if f.Count != 25 || len(f.Examples) != exampleLimit {
		t.Errorf("count = %d, examples = %d", f.Count, len(f.Examples))
	}
}

func TestNamesAllowedOnWindows(t *testing.T) {
	for name, want := range map[string]bool{
		"Plain.epub": true, "Été.pdf": true, "Console.epub": true, "COM10.pdf": true,
		"COM¹.epub": false, "LPT².pdf": false, "com³": false, "COM0.pdf": true, "COM.pdf": true,
		"What?.epub": false, "A: B.epub": false, "con.epub": false, "LPT1.pdf": false,
		"Trailing.": false, "Trailing ": false, "Tab\t.epub": false,
	} {
		if got := allowedOnWindows(name); got != want {
			t.Errorf("allowedOnWindows(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestDriveFacts(t *testing.T) {
	report, err := inspectDrive(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if report.Format == "" || report.TotalBytes == 0 || report.FreeBytes > report.TotalBytes || report.ReadOnly {
		t.Errorf("unlikely drive facts: %+v", report)
	}
}

func TestFolderNamedLikeABookDoesNotHideBooks(t *testing.T) {
	root := t.TempDir()
	write(t, root, "Collection.epub/One.pdf", "x")
	write(t, root, "Collection.epub/Two.pdf", "x")
	report, err := scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if report.Books != 2 || report.ByFormat["pdf"] != 2 || report.Folders != 1 {
		t.Errorf("books were hidden: %+v", report)
	}
	if f := report.NeedsAttention["named_like_a_book"]; f == nil || f.Count != 1 {
		t.Errorf("the odd folder name was not reported: %+v", f)
	}
}

// A shortcut must not make an ordinary folder pass as a book and hide what is
// inside it, whether the shortcut is the marker file or the folder holding it.
func TestShortcutsDoNotMakeAFolderABook(t *testing.T) {
	outside := t.TempDir()
	write(t, outside, "container.xml", "<x/>")
	for name, prepare := range map[string]func(folder string) error{
		"folder shortcut": func(folder string) error {
			return os.Symlink(outside, filepath.Join(folder, "META-INF"))
		},
		"file shortcut": func(folder string) error {
			if err := os.Mkdir(filepath.Join(folder, "META-INF"), 0o755); err != nil {
				return err
			}
			return os.Symlink(filepath.Join(outside, "container.xml"), filepath.Join(folder, "META-INF", "container.xml"))
		},
		"broken shortcut": func(folder string) error {
			if err := os.Mkdir(filepath.Join(folder, "META-INF"), 0o755); err != nil {
				return err
			}
			return os.Symlink(filepath.Join(outside, "missing.xml"), filepath.Join(folder, "META-INF", "container.xml"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "Collection.epub/One.pdf", "x")
			write(t, root, "Collection.epub/Two.pdf", "x")
			if err := prepare(filepath.Join(root, "Collection.epub")); err != nil {
				t.Skip("this computer does not allow links to be created:", err)
			}
			report, err := scan(root)
			if err != nil {
				t.Fatal(err)
			}
			if report.Books != 2 || report.ByFormat["epub"] != 0 {
				t.Errorf("the shortcut hid books: %+v", report)
			}
			for _, key := range []string{"links_not_followed", "named_like_a_book"} {
				if f := report.NeedsAttention[key]; f == nil || f.Count != 1 {
					t.Errorf("%s = %+v, want one", key, f)
				}
			}
		})
	}
}

func TestChoosingABookFolderDirectly(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Chosen.epub")
	write(t, root, "META-INF/container.xml", "<x/>")
	write(t, root, "chapter.html", "x")
	report, err := scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if report.Books != 1 || report.OtherFiles != 0 || report.NeedsAttention["apple_books_folders"] == nil {
		t.Errorf("a book chosen directly was miscounted: %+v", report)
	}
}

func TestFolderNamesAreCheckedForWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not let these folders be created")
	}
	root := t.TempDir()
	write(t, root, "AUX/One.epub", "x")
	write(t, root, "AUX/Two.epub", "x")
	write(t, root, "Fine/What?/Three.epub", "x")
	report, err := scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if f := report.NeedsAttention["name_not_allowed_on_windows"]; f == nil || f.Count != 2 {
		t.Errorf("folder names = %+v, want each bad folder once", f)
	}
}

func TestWriteTestLeavesNothingBehind(t *testing.T) {
	root := t.TempDir()
	write(t, root, "Book.epub", "x")
	report := testWrite(root)
	if !report.CanWrite || !report.CleanedUp || report.Problem != "" {
		t.Errorf("report = %+v", report)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "Book.epub" {
		t.Errorf("left behind: %v", entries)
	}
}

// Whatever takes the place of the test folder must survive the clean-up.
func TestWriteTestCleanupNeverRemovesSomeoneElsesWork(t *testing.T) {
	root := t.TempDir()
	write(t, root, "file", "precious")
	write(t, root, "folder/book.epub", "precious")
	before := snapshot(t, root)
	for _, name := range []string{"file", "folder"} {
		report := &writeReport{}
		removeProbe(filepath.Join(root, name), report)
		if report.CleanedUp || report.Problem == "" {
			t.Errorf("%s: the failed clean-up was not reported: %+v", name, report)
		}
	}
	if changes := differences(before, snapshot(t, root)); changes != "" {
		t.Fatalf("clean-up removed something:\n%s", changes)
	}
}

func TestFolderArgument(t *testing.T) {
	root := t.TempDir()
	write(t, root, "file.txt", "x")
	for _, bad := range []string{"", "Books", "../Books", filepath.Join(root, "missing"), filepath.Join(root, "file.txt")} {
		raw, _ := json.Marshal(map[string]string{"folder": bad})
		if path, err := folderArgument(raw); err == nil {
			t.Errorf("%q was accepted as %q", bad, path)
		}
	}
	raw, _ := json.Marshal(map[string]string{"folder": root})
	if path, err := folderArgument(raw); err != nil || path != root {
		t.Errorf("folderArgument = %q, %v", path, err)
	}
}

func TestFolderArgumentFollowsAChosenShortcut(t *testing.T) {
	target, parent := t.TempDir(), t.TempDir()
	write(t, target, "Book.epub", "x")
	link := filepath.Join(parent, "Shortcut")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("this computer does not allow links to be created:", err)
	}
	raw, _ := json.Marshal(map[string]string{"folder": link})
	path, err := folderArgument(raw)
	if err != nil {
		t.Fatal(err)
	}
	report, err := scan(path)
	if err != nil || report.Books != 1 {
		t.Errorf("books = %+v, %v", report, err)
	}
}

func TestConversation(t *testing.T) {
	root := t.TempDir()
	write(t, root, "One & Two.epub", "x")
	folder, _ := json.Marshal(root)
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		``,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"scan_folder","arguments":{"folder":` + string(folder) + `}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"scan_folder","arguments":{"folder":"Books"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"delete_everything"}}`,
		`{"jsonrpc":"2.0","id":6,"method":"nonsense"}`,
		`not json`,
	}, "\n")
	var output bytes.Buffer
	if err := serve(strings.NewReader(input), &output, tools()); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 7 {
		t.Fatalf("got %d replies, want 7:\n%s", len(lines), output.String())
	}
	for i, want := range []string{
		`"protocolVersion":"2025-03-26"`, `"name":"scan_folder"`, `"isError":false`,
		`"isError":true`, `"code":-32602`, `"code":-32601`, `"code":-32700`,
	} {
		if !strings.Contains(lines[i], want) {
			t.Errorf("reply %d = %s, want it to contain %s", i+1, lines[i], want)
		}
	}
}

// Every tool except the write test and the save must be marked read-only, because Claude
// uses that mark when it asks the user for permission.
func TestToolsAreMarkedHonestly(t *testing.T) {
	for _, tool := range tools() {
		if got, want := tool.Annotations["readOnlyHint"], tool.Name != "test_drive_write" && tool.Name != "save_catalogue"; got != want {
			t.Errorf("%s readOnlyHint = %v, want %v", tool.Name, got, want)
		}
	}
}
