package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// This file is the only place in Aqueduct that writes a lasting file. It writes
// to two fixed names inside the folder the reader chose:
//
//	aqueduct-catalogue.json       the catalogue
//	aqueduct-catalogue-history/   every saved revision
//
// It never deletes anything, it never takes a name that another file has, and it
// never takes a file name from a request. All access goes through os.Root, which
// cannot leave the chosen folder.

const (
	catalogueFile  = "aqueduct-catalogue.json"
	historyFolder  = "aqueduct-catalogue-history"
	catalogueLimit = 64 << 20
)

// The state of the catalogue in a folder.
const (
	stateNone          = "none"
	stateReady         = "ready"
	stateEditedOutside = "edited_outside_aqueduct"
	stateConflict      = "another_version_is_newer_or_equal"
	stateUnreadable    = "cannot_be_read"
	stateMissing       = "missing_but_earlier_versions_exist"
)

var (
	historyName  = regexp.MustCompile(`^revision-(\d{6})-(rev_[0-9a-f]{12})(-edited-[0-9a-f]{8})?\.json$`)
	errCloudOnly = errors.New("it is only in the cloud. Ask the reader to download it first, for example by opening it")
	errBusy      = errors.New("another Aqueduct session is saving to this catalogue. Try again in a moment")
)

// beforeStep lets tests stop a save partway, as a crash or a pulled cable would.
var beforeStep = func(string) error { return nil }

// These two let tests act as a drive that fails or lacks something.
var (
	giveName    = renameNew
	flushFolder = func(f *os.File) (synced, closed error) { return f.Sync(), f.Close() }
)

type library struct {
	folder string
	root   *os.Root
	self   fs.FileInfo
}

func openLibrary(folder string) (*library, error) {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, fmt.Errorf("the folder could not be opened: %w", err)
	}
	self, err := root.Stat(".")
	if err != nil {
		root.Close()
		return nil, fmt.Errorf("the folder could not be checked: %w", err)
	}
	return &library{folder: folder, root: root, self: self}, nil
}

func (l *library) close() { l.root.Close() }

// readOwn reads one of Aqueduct's own files. A shortcut could lead to a book or
// to another folder, and opening a cloud-only file would download it, so both
// are refused. A missing file gives an fs.ErrNotExist error.
func (l *library) readOwn(at string) ([]byte, error) {
	info, err := l.root.Lstat(at)
	if errors.Is(err, fs.ErrNotExist) {
		// Older Macs leave a small placeholder under another name.
		if _, stubErr := l.root.Lstat(path.Join(path.Dir(at), "."+path.Base(at)+".icloud")); stubErr == nil {
			return nil, fmt.Errorf("%s cannot be read: %w", at, errCloudOnly)
		}
	}
	if err != nil {
		return nil, err
	}
	if isCloudOnly(info) {
		return nil, fmt.Errorf("%s cannot be read: %w", at, errCloudOnly)
	}
	if !isOrdinary(info) {
		return nil, fmt.Errorf("%s is a shortcut or a folder, not an ordinary file, so it was left alone", at)
	}
	if info.Size() > catalogueLimit {
		return nil, fmt.Errorf("%s is too large to be a catalogue", at)
	}
	f, err := l.root.Open(at)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, opened) {
		return nil, fmt.Errorf("%s was replaced while it was being opened", at)
	}
	return io.ReadAll(io.LimitReader(f, catalogueLimit+1))
}

// isOrdinary is true for a plain file. Windows gives files that OneDrive has
// synced a mark which Go reports as "irregular". They are still plain files.
func isOrdinary(info fs.FileInfo) bool {
	return !isLink(info) && info.Mode().Type()&^fs.ModeIrregular == 0
}

// current is what the reader's folder holds now.
type current struct {
	state   string
	problem string
	data    []byte
	c       *catalogue
	saved   *catalogue // The copy kept when this revision was saved, if it is there.
	rivals  []string   // Kept versions that are newer, or have the same number.
	history []revisionFile
	others  []string
}

type revisionFile struct {
	File      string `json:"file"`
	Revision  int    `json:"revision"`
	ID        string `json:"revision_id"`
	Edited    bool   `json:"edited_outside_aqueduct,omitempty"`
	CloudOnly bool   `json:"cloud_only,omitempty"`
}

func (l *library) load() (*current, error) {
	now := &current{state: stateNone, history: []revisionFile{}}
	if err := l.readHistory(now); err != nil {
		return nil, err
	}
	if err := l.findOtherCopies(now); err != nil {
		return nil, err
	}
	data, err := l.readOwn(catalogueFile)
	if errors.Is(err, fs.ErrNotExist) {
		if len(now.history) > 0 {
			now.state = stateMissing
			now.problem = "The catalogue is gone, but earlier versions are still in " + historyFolder + ". Restore one, or let the reader check whether the file was moved."
		}
		return now, nil
	}
	if err == nil {
		now.data = data
		now.c, err = parse(data)
	}
	if err != nil {
		// Nobody can say what such a file holds, so nothing may take its place.
		now.c, now.state = nil, stateUnreadable
		now.problem = "The catalogue cannot be used as it is: " + err.Error() + ". It was left exactly as it is, and nothing can be saved while it is like this. "
		if len(now.history) > 0 {
			now.problem += "The reader can choose: look at an earlier version, which changes nothing (open_catalogue with version), or stop here and get help."
		} else {
			now.problem += "There is no earlier version to look at. Stop here, so the reader can get help."
		}
		return now, nil
	}
	now.c.fillLists()
	now.state = stateReady
	kept, err := l.readOwn(path.Join(historyFolder, now.c.historyName()))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// The last save was cut short after the catalogue was in place, or the
		// reader moved the file. There is nothing to compare it with.
		now.problem = "The spare copy of revision " + strconv.Itoa(now.c.Revision) + " is missing, so changes made to the catalogue outside Aqueduct cannot be noticed this time."
	case errors.Is(err, errCloudOnly):
		// Looking still works. Saving will ask for the copy, because it has to
		// know whether the catalogue was edited since.
		now.problem = err.Error()
	case err != nil:
		return nil, err
	case !bytes.Equal(kept, data):
		if now.saved, err = parse(kept); err != nil {
			now.saved = nil
		}
		if now.saved != nil && sameContent(now.saved, now.c) {
			break // Only spaces or an invisible mark differ.
		}
		now.state = stateEditedOutside
		now.problem = "The catalogue was changed outside Aqueduct after revision " + strconv.Itoa(now.c.Revision) + " was saved."
	}
	for _, r := range now.history {
		if r.Revision > now.c.Revision || r.Revision == now.c.Revision && r.ID != now.c.RevisionID {
			now.rivals = append(now.rivals, r.File)
		}
	}
	if len(now.rivals) > 0 {
		// An old window was saved over a newer version, or two computers saved
		// at once. Going on would quietly drop what the other version holds.
		if now.state == stateReady {
			now.state = stateConflict
		}
		now.problem = strings.TrimSpace(now.problem + " Another version is newer or has the same number: " + someOf(now.rivals) + ". The catalogue now in use may lack what that version holds.")
	}
	return now, nil
}

// someOf names a few and counts the rest.
func someOf(names []string) string {
	if len(names) > 5 {
		return fmt.Sprintf("%s and %d more", strings.Join(names[:5], ", "), len(names)-5)
	}
	return strings.Join(names, ", ")
}

func sameContent(a, b *catalogue) bool {
	x, errX := a.encode()
	y, errY := b.encode()
	return errX == nil && errY == nil && bytes.Equal(x, y)
}

func (c *catalogue) historyName() string {
	return fmt.Sprintf("revision-%06d-%s.json", c.Revision, c.RevisionID)
}

// readHistory lists earlier versions by name, without opening them.
func (l *library) readHistory(now *current) error {
	entries, err := l.list(historyFolder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		name, stub := strings.CutSuffix(e.Name(), ".icloud")
		if stub {
			name = strings.TrimPrefix(name, ".")
		}
		if m := historyName.FindStringSubmatch(name); m != nil {
			number, _ := strconv.Atoi(m[1])
			now.history = append(now.history, revisionFile{File: name, Revision: number, ID: m[2], Edited: m[3] != "", CloudOnly: stub})
		}
	}
	slices.SortFunc(now.history, func(a, b revisionFile) int { return strings.Compare(b.File, a.File) })
	return nil
}

// findOtherCopies notices the second copy that a sync service leaves behind
// when two computers changed the file at once.
func (l *library) findOtherCopies(now *current) error {
	entries, err := l.list(".")
	if err != nil {
		return err
	}
	for _, e := range entries {
		lower := strings.ToLower(e.Name())
		if e.Name() != catalogueFile && strings.HasPrefix(lower, "aqueduct-catalogue") && strings.HasSuffix(lower, ".json") {
			now.others = append(now.others, e.Name())
		}
	}
	return nil
}

func (l *library) list(folder string) ([]fs.DirEntry, error) {
	info, err := l.root.Lstat(folder)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || isLink(info) {
		return nil, fmt.Errorf("%s is a shortcut or a file, not an ordinary folder, so it was left alone", folder)
	}
	f, err := l.root.Open(folder)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.ReadDir(-1)
}

// outcome is what happened once the new catalogue was in place.
type outcome struct {
	placed    bool // The new catalogue has the catalogue's name, whatever came after.
	confirmed bool // The drive confirmed that the new names will survive a power cut.
	notes     []string
}

// save puts new data in place of the catalogue it was based on.
//
// Another program may write to the catalogue at any moment, and no check made
// beforehand can rule that out. So the file that is there is moved into the
// history and compared after the move, and the new one only takes a name that
// is free. Whatever was there is therefore always kept.
func (l *library) save(base []byte, next *catalogue, data []byte) (done outcome, err error) {
	if err := l.unchanged(base); err != nil {
		return done, err
	}
	switch err := l.root.Mkdir(historyFolder, 0o755); {
	case err == nil:
		if _, err := l.flush("."); err != nil {
			return done, fmt.Errorf("the drive reported an error, so nothing was changed: %w", err)
		}
	case !errors.Is(err, fs.ErrExist):
		return done, fmt.Errorf("the folder for earlier versions could not be made: %w", err)
	}
	if _, err := l.list(historyFolder); err != nil {
		return done, err
	}
	release, err := lockHistory(l.root)
	if err != nil {
		return done, err
	}
	defer release()

	if err := l.unchanged(base); err != nil {
		return done, err
	}
	if base != nil {
		if err := l.keep(base); err != nil {
			return done, fmt.Errorf("the earlier version could not be kept, so nothing was changed: %w", err)
		}
	}
	// One copy becomes the catalogue and the other its spare copy. They stay two
	// separate files, so an edit to one never reaches the other.
	name := fmt.Sprintf("%06d-%s", next.Revision, next.RevisionID)
	waiting, err := l.write("saving-"+name, data)
	if err != nil {
		return done, fmt.Errorf("the new version could not be written, so the catalogue is unchanged: %w", err)
	}
	spare, err := l.write("copying-"+name, data)
	if err != nil {
		return done, fmt.Errorf("the new version could not be written, so the catalogue is unchanged: %w", err)
	}
	if err := l.unchanged(base); err != nil {
		return done, err
	}
	if err := beforeStep("replace"); err != nil {
		return done, err
	}

	aside := ""
	if base != nil {
		if aside, err = l.moveAside(base); err != nil {
			return done, err
		}
		displaced, err := l.readOwn(aside)
		if err == nil && !bytes.Equal(displaced, base) {
			err = errors.New("the catalogue has changed since the preview. Nothing was saved. Make a new preview")
		}
		if err == nil {
			err = beforeStep("gap")
		}
		if err != nil {
			return done, l.putBack(aside, err)
		}
	}
	if err := l.place(waiting); err != nil {
		if aside != "" {
			err = l.putBack(aside, err)
		}
		return done, err
	}
	done.placed = true

	back, err := l.readOwn(catalogueFile)
	if err != nil || !bytes.Equal(back, data) {
		return done, fmt.Errorf("the saved catalogue does not read back as it was written. The version before it is in %s: %v", historyFolder, err)
	}
	if err := beforeStep("keep"); err != nil {
		return done, err
	}
	if err := l.rename(spare, path.Join(historyFolder, next.historyName())); err != nil {
		done.notes = append(done.notes, "The catalogue is saved, but its spare copy is not: "+err.Error())
	}
	if aside != "" {
		if note := l.tidyAway(aside, base); note != "" {
			done.notes = append(done.notes, note)
		}
	}

	history, errHistory := l.flush(historyFolder)
	top, errTop := l.flush(".")
	if err := errors.Join(errHistory, errTop); err != nil {
		return done, fmt.Errorf("the new catalogue is in place and reads back correctly, but the drive reported an error while making it permanent. A power cut could still undo it. Check the drive before going on: %w", err)
	}
	done.confirmed = history && top
	return done, nil
}

// betweenFolders opens the folders a file moves between, for renameNew.
func betweenFolders(root *os.Root, from, to string, do func(fromFolder, toFolder *os.File, fromName, toName string) error) error {
	fromFolder, err := root.Open(path.Dir(from))
	if err != nil {
		return err
	}
	defer fromFolder.Close()
	toFolder, err := root.Open(path.Dir(to))
	if err != nil {
		return err
	}
	defer toFolder.Close()
	return do(fromFolder, toFolder, path.Base(from), path.Base(to))
}

// rename is the only way any file here gets another name. It never takes a name
// from another file. Checking first and renaming afterwards would leave a moment
// in which another program's file could be lost, so there is no such fallback.
func (l *library) rename(from, to string) error {
	err := giveName(l.root, from, to)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrExist):
		return fmt.Errorf("another file is already called %s, and it was left as it is: %w", to, err)
	case notOffered(err):
		return fmt.Errorf("this drive cannot name a file without the risk of replacing another one, so Aqueduct does not save a catalogue on it: %w", err)
	}
	return fmt.Errorf("%s could not be renamed: %w", from, err)
}

// moveAside gives the catalogue a free name in the history. If the helper stops
// right after this, the reader still finds the file there as an earlier version.
func (l *library) moveAside(base []byte) (string, error) {
	c, err := parse(base)
	if err != nil {
		return "", fmt.Errorf("the catalogue cannot be understood, so it was left where it is: %w", err)
	}
	aside := path.Join(historyFolder, strings.TrimSuffix(c.historyName(), ".json")+"-edited-"+shortRandom()+".json")
	if err := l.rename(catalogueFile, aside); err != nil {
		return "", fmt.Errorf("the catalogue could not be replaced and is unchanged. If it is open in another program, close it and try again: %w", err)
	}
	return aside, nil
}

func shortRandom() string { return strings.TrimPrefix(newID("x"), "x_")[:8] }

// place gives a finished file the catalogue's name, if that name is free.
func (l *library) place(from string) error {
	err := l.rename(from, catalogueFile)
	if errors.Is(err, fs.ErrExist) {
		return errors.New("another program saved a catalogue at the same moment, and it was left as it is. Nothing was saved. Make a new preview")
	}
	if err != nil {
		return fmt.Errorf("nothing was saved: %w", err)
	}
	return nil
}

// putBack undoes moveAside after a save could not go on, and says why.
func (l *library) putBack(aside string, why error) error {
	if err := l.place(aside); err != nil {
		return fmt.Errorf("%w. The catalogue that was there is now kept as %s", why, aside)
	}
	return why
}

// tidyAway looks once more at the file that was replaced. A program that still
// has it open may have written to it after the move, or may do so much later. So
// it always stays a file of its own, next to the separate copy made before the
// save. If it is unchanged, its name says that it is not one more version.
func (l *library) tidyAway(aside string, base []byte) string {
	last, err := l.readOwn(aside)
	if err != nil || !bytes.Equal(last, base) {
		return "Another program changed the earlier catalogue while this one was being saved. That change is not in the new catalogue. It is kept as " + aside + "."
	}
	if c, err := parse(base); err == nil {
		// If this fails, the file is listed as one more version. Nothing is lost.
		_ = l.rename(aside, path.Join(historyFolder, "replaced-"+strings.TrimPrefix(strings.TrimSuffix(c.historyName(), ".json"), "revision-")+"-"+shortRandom()+".json"))
	}
	return ""
}

// unchanged makes sure the catalogue is still the one the reader was shown.
func (l *library) unchanged(base []byte) error {
	found, err := l.readOwn(catalogueFile)
	switch {
	case errors.Is(err, fs.ErrNotExist) && base == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return errors.New("the catalogue has been moved or removed since the preview. Nothing was saved")
	case err != nil:
		return err
	case base == nil:
		return errors.New("a catalogue has appeared since the preview. Nothing was saved. Make a new preview")
	case !bytes.Equal(found, base):
		return errors.New("the catalogue has changed since the preview. Nothing was saved. Make a new preview")
	}
	info, err := l.root.Lstat(catalogueFile)
	if err != nil {
		return err
	}
	if info.Mode().Perm()&0o200 == 0 {
		return errors.New("the catalogue is marked read-only, so it was left alone")
	}
	return nil
}

// keep stores one version in the history under its own name. A version that was
// edited by hand gets a separate name, so neither one replaces the other.
func (l *library) keep(data []byte) error {
	name, err := l.keepName(data)
	if err != nil {
		return err
	}
	if kept, err := l.readOwn(path.Join(historyFolder, name)); err == nil && bytes.Equal(kept, data) {
		_, err := l.flush(historyFolder)
		return err
	}
	// The copy is finished under a working name first. A copy that was cut short
	// can then never be mistaken for a saved version.
	waiting, err := l.write("copying-"+strings.TrimSuffix(name, ".json"), data)
	if err != nil {
		return err
	}
	if err := l.rename(waiting, path.Join(historyFolder, name)); err != nil {
		return err
	}
	_, err = l.flush(historyFolder)
	return err
}

func (l *library) keepName(data []byte) (string, error) {
	c, err := parse(data)
	if err != nil {
		return "", fmt.Errorf("the catalogue cannot be understood, so it was left where it is: %w", err)
	}
	name := c.historyName()
	kept, err := l.readOwn(path.Join(historyFolder, name))
	if errors.Is(err, fs.ErrNotExist) || err == nil && bytes.Equal(kept, data) {
		return name, nil
	}
	return strings.TrimSuffix(name, ".json") + "-edited-" + digest(data)[:8] + ".json", err
}

// write makes a new file in the history folder and checks that it reads back.
// It never opens a file that is already there for writing, so what is left from
// an attempt that failed gets a new name beside it.
func (l *library) write(name string, data []byte) (string, error) {
	at := path.Join(historyFolder, name+".part")
	if _, err := l.root.Lstat(at); !errors.Is(err, fs.ErrNotExist) {
		at = path.Join(historyFolder, name+"-"+shortRandom()+".part")
	}
	f, err := l.root.OpenFile(at, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if err == nil {
		err = beforeStep("write")
	}
	if err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	back, err := l.readOwn(at)
	if err != nil {
		return "", err
	}
	if !bytes.Equal(back, data) {
		return "", errors.New("the new file does not read back as it was written")
	}
	return at, nil
}

// flush asks the drive to make new names in a folder permanent. Windows and some
// drives do not offer this, which is not an error, but then nothing is promised.
// A drive that tries and fails is an error.
func (l *library) flush(folder string) (confirmed bool, err error) {
	if err := beforeStep("flush " + folder); err != nil {
		return flushed(err, nil)
	}
	if !flushesFolders {
		return false, nil
	}
	f, err := l.root.Open(folder)
	if err != nil {
		return false, err
	}
	return flushed(flushFolder(f))
}

// flushed judges the two results one at a time. Only the request itself can be
// something the drive does not offer. An error on closing is always a failure,
// and a harmless answer beside it must not hide it.
func flushed(synced, closed error) (confirmed bool, err error) {
	if notOffered(synced) {
		synced = nil
	} else {
		confirmed = synced == nil
	}
	if err := errors.Join(synced, closed); err != nil {
		return false, err
	}
	return confirmed, nil
}

// notOffered is true when a drive or system says that it lacks something, and
// false for every other failure. It is meant for the result of one single step.
func notOffered(err error) bool {
	return errors.Is(err, errors.ErrUnsupported) || errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOTTY)
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (l *library) cataloguePath() string { return filepath.Join(l.folder, catalogueFile) }
