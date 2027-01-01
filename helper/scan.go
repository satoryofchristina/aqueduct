package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"
)

// exampleLimit keeps reports short. Counts are always complete.
const exampleLimit = 10

// windowsPathLimit is the longest full path many Windows programs accept.
const windowsPathLimit = 259

var bookFormats = map[string]bool{
	".epub": true, ".pdf": true, ".mobi": true, ".azw": true, ".azw3": true,
	".djvu": true, ".fb2": true, ".cbz": true, ".cbr": true,
}

// Folders the operating system owns. They never hold a person's books.
var systemFolders = map[string]bool{
	"$recycle.bin": true, "system volume information": true, ".spotlight-v100": true,
	".trashes": true, ".fseventsd": true, ".temporaryitems": true, ".documentrevisions-v100": true,
}

type finding struct {
	Count    int      `json:"count"`
	Meaning  string   `json:"meaning"`
	Examples []string `json:"examples,omitempty"`
}

func (f *finding) add(path string) {
	f.Count++
	if len(f.Examples) < exampleLimit {
		f.Examples = append(f.Examples, path)
	}
}

type scanReport struct {
	Folder         string              `json:"folder"`
	Books          int                 `json:"books"`
	BookBytes      int64               `json:"book_bytes"`
	ByFormat       map[string]int      `json:"by_format"`
	OtherFiles     int                 `json:"other_files"`
	Folders        int                 `json:"folders"`
	NeedsAttention map[string]*finding `json:"needs_attention"`
	Complete       bool                `json:"complete"`
	ChangedNothing bool                `json:"changed_nothing"`
}

// bookFile is what can be seen of one book without opening it. A nil size or an
// empty date means the computer cannot tell, for example for a file that is
// only in the cloud.
type bookFile struct {
	Path         string `json:"path"` // Inside the chosen folder, with "/" on both systems.
	Format       string `json:"format"`
	Bytes        *int64 `json:"bytes,omitempty"`
	Modified     string `json:"modified,omitempty"`
	Availability string `json:"availability"`
}

// survey is one look at a folder: the report, every book behind its counts, and
// every place that could not be read.
type survey struct {
	report     *scanReport
	books      []bookFile
	unreadable []string
}

// scan reports what is in a folder.
func scan(root string) (*scanReport, error) {
	look, err := surveyFolder(root)
	if err != nil {
		return nil, err
	}
	return look.report, nil
}

// surveyFolder walks a folder reading names, sizes and dates. It does not open
// files, so cloud-only files are never downloaded, and it does not follow links.
func surveyFolder(root string) (*survey, error) {
	look := &survey{}
	cloudOnly := &finding{Meaning: "Stored in the cloud, not on this computer. They are counted but cannot be read until downloaded."}
	unreadable := &finding{Meaning: "Could not be read, so anything inside is missing from these counts."}
	empty := &finding{Meaning: "The file is empty, which usually means a failed download."}
	longPath := &finding{Meaning: "The full path is too long for some Windows programs."}
	badName := &finding{Meaning: "The file or folder name uses characters or endings that Windows does not allow."}
	links := &finding{Meaning: "Shortcuts to somewhere else. They were not followed."}
	folderBooks := &finding{Meaning: "Books that Apple Books saved as a folder instead of a single file. Each is counted as one book, without its size."}
	notBooks := &finding{Meaning: "Folders named like a book that are not laid out as one. The files inside were counted separately."}
	calibre := &finding{Meaning: "Folders managed by the Calibre app. Moving files inside them outside Calibre would break its catalogue."}

	report := &scanReport{Folder: root, ByFormat: map[string]int{}, ChangedNothing: true}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			unreadable.add(relative(root, path))
			look.unreadable = append(look.unreadable, relative(root, path))
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		name := entry.Name()
		if filepath.Dir(path) == root && (name == catalogueFile || name == historyFolder) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil // Aqueduct's own catalogue is not one of the books.
		}
		if entry.IsDir() {
			if path != root && systemFolders[strings.ToLower(name)] {
				return fs.SkipDir
			}
			shown := relative(root, path)
			isDriveRoot := filepath.Dir(path) == path
			if !isDriveRoot && !allowedOnWindows(name) {
				badName.add(shown)
			}
			if strings.EqualFold(filepath.Ext(name), ".epub") {
				if isBookFolder(path) {
					report.Books++
					report.ByFormat["epub"]++
					folderBooks.add(shown)
					look.books = append(look.books, bookFile{Path: shown, Format: "epub", Availability: isHere})
					return fs.SkipDir
				}
				notBooks.add(shown)
			}
			if path != root {
				report.Folders++
			}
			return nil
		}
		if isSystemFile(name) {
			return nil
		}
		shown := relative(root, path)
		info, infoErr := entry.Info()
		if infoErr != nil {
			unreadable.add(shown)
			look.unreadable = append(look.unreadable, shown)
			return nil
		}
		if isLink(info) {
			links.add(shown)
			return nil
		}
		if name == "metadata.db" {
			calibre.add(relative(root, filepath.Dir(path)))
		}

		realName, stub := cloudStub(name)
		extension := strings.ToLower(filepath.Ext(realName))
		if !bookFormats[extension] {
			report.OtherFiles++
			return nil
		}
		report.Books++
		report.ByFormat[strings.TrimPrefix(extension, ".")]++
		book := bookFile{Path: shown, Format: strings.TrimPrefix(extension, "."), Availability: isHere}
		if stub {
			// The placeholder's own size and date say nothing about the book. The
			// book keeps its real name, so it stays the same book once downloaded.
			book.Path = relative(root, filepath.Join(filepath.Dir(path), realName))
			book.Availability = isInCloud
		} else {
			size := info.Size()
			book.Bytes, book.Modified = &size, info.ModTime().UTC().Format(time.RFC3339Nano)
			if isCloudOnly(info) {
				book.Availability = isInCloud
			}
		}
		look.books = append(look.books, book)
		switch {
		case stub:
			cloudOnly.add(shown)
		case isCloudOnly(info):
			report.BookBytes += info.Size()
			cloudOnly.add(shown)
		case info.Size() == 0:
			empty.add(shown)
		default:
			report.BookBytes += info.Size()
		}
		if len(utf16.Encode([]rune(path))) > windowsPathLimit {
			longPath.add(shown)
		}
		if !allowedOnWindows(realName) {
			badName.add(shown)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	report.NeedsAttention = map[string]*finding{}
	for key, value := range map[string]*finding{
		"cloud_only": cloudOnly, "unreadable": unreadable, "empty": empty,
		"long_path": longPath, "name_not_allowed_on_windows": badName, "links_not_followed": links,
		"apple_books_folders": folderBooks, "calibre_library": calibre,
		"named_like_a_book": notBooks,
	} {
		if value.Count > 0 {
			report.NeedsAttention[key] = value
		}
	}
	report.Complete = unreadable.Count == 0
	look.report = report
	return look, nil
}

// isBookFolder tells a real EPUB kept as a folder from an ordinary folder whose
// name happens to end in ".epub". Every EPUB must contain this one file. Only
// its presence is checked; it is not opened. Shortcuts do not count, because
// they could point to a book somewhere else.
func isBookFolder(path string) bool {
	folder := filepath.Join(path, "META-INF")
	info, err := os.Lstat(folder)
	if err != nil || !info.IsDir() || isLink(info) {
		return false
	}
	info, err = os.Lstat(filepath.Join(folder, "container.xml"))
	return err == nil && !info.IsDir() && !isLink(info)
}

func relative(root, path string) string {
	if rel, err := filepath.Rel(root, path); err == nil {
		return filepath.ToSlash(rel)
	}
	return path
}

// isSystemFile covers bookkeeping files that macOS and Windows leave behind.
// macOS writes a "._" twin beside every file on drives formatted for Windows.
func isSystemFile(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasPrefix(name, "._") || lower == ".ds_store" || lower == "thumbs.db" || lower == "desktop.ini"
}

// cloudStub recognises the ".Name.epub.icloud" files that older macOS versions
// leave in place of a file kept only in iCloud.
func cloudStub(name string) (string, bool) {
	if strings.HasPrefix(name, ".") && strings.HasSuffix(name, ".icloud") {
		return strings.TrimSuffix(strings.TrimPrefix(name, "."), ".icloud"), true
	}
	return name, false
}

// allowedOnWindows matters on a Mac too, because the same drive may later be
// plugged into a Windows computer.
func allowedOnWindows(name string) bool {
	if strings.ContainsAny(name, `<>:"/\|?*`) || strings.HasSuffix(name, " ") || strings.HasSuffix(name, ".") {
		return false
	}
	for _, r := range name {
		if r < 32 {
			return false
		}
	}
	base, _, _ := strings.Cut(strings.ToUpper(name), ".")
	base = strings.TrimSpace(base)
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return false
	}
	// Windows treats the small raised digits the same as ordinary ones.
	for _, port := range []string{"COM", "LPT"} {
		digit, found := strings.CutPrefix(base, port)
		if found && len([]rune(digit)) == 1 && strings.Contains("123456789¹²³", digit) {
			return false
		}
	}
	return true
}
