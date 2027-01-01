package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
)

// These four tools are the whole path from a folder to a saved catalogue. Only
// save_catalogue writes, and only what the last preview_catalogue showed.

// Claude may cut a long answer short, and nobody can check what was cut. So every
// list stops at a number of entries and a number of bytes, whichever comes first,
// and says where to go on. answerBytes is a last guard over the whole answer.
const (
	pageSize     = 25
	listBytes    = 10_000
	booksBytes   = 40_000
	linesPerBook = 60
	bookBytes    = 8_000
	movesShown   = 5
	answerBytes  = 120_000
)

// preview is a change that was shown and not yet saved. Only the newest one is
// kept, in memory, so an old approval can never be used.
type preview struct {
	code     string   // Made only when every line has been shown.
	lines    []string // Every line the reader has to see.
	shown    int      // How many of them have been given out.
	answer   previewReport
	folder   string
	self     os.FileInfo
	revision int
	base     []byte
	next     *catalogue
	data     []byte // Exactly what will be written.
}

type desk struct{ waiting *preview }

func catalogueTools() []tool {
	d := &desk{}
	look := map[string]any{"readOnlyHint": true, "destructiveHint": false, "openWorldHint": false}
	return []tool{
		{
			Name:        "open_catalogue",
			Title:       "Open the catalogue",
			Description: "Reads the reader's own catalogue file and shows up to 25 books at a time, with their IDs, reasons and what the reader decided. Also lists earlier versions. Changes nothing.",
			InputSchema: object([]string{"folder"}, map[string]any{
				"folder":  folderText(),
				"find":    text("Only show books whose title, author or ID contains this."),
				"work":    text("Only show the book with this work ID, with more of its lines."),
				"show":    oneOf("Show only one list. Leave out to see the start of each.", []string{"books", "files_without_a_book", "earlier_versions"}),
				"from":    number("Where to continue in that list, or in the lines of that work, from the last answer."),
				"version": text("Look at this earlier version instead, by its name in earlier_versions. It changes nothing."),
			}),
			Annotations: look,
			run:         func(raw json.RawMessage) (any, error) { return bounded(openCatalogue(raw)) },
		},
		{
			Name:        "list_books",
			Title:       "List books not yet catalogued",
			Description: "Lists up to 25 ebook files that are not in the catalogue, by name, size and date, and says which catalogued files changed or cannot be found. Never opens a book or downloads one from the cloud. Changes nothing.",
			InputSchema: object([]string{"folder"}, map[string]any{
				"folder": folderText(),
				"show":   oneOf("Show only one list. Leave out to see the start of each.", []string{"books", "changes"}),
				"from":   number("Where to continue in that list, from the last answer."),
			}),
			Annotations: look,
			run:         func(raw json.RawMessage) (any, error) { return bounded(listBooks(raw)) },
		},
		{
			Name:        "preview_catalogue",
			Title:       "Preview catalogue changes",
			Description: "Works out the exact changes to the catalogue and where they would be saved. It saves nothing. Show the reader the file, the revision, every change and every note, then ask for a yes before calling save_catalogue. A long preview comes in parts, and the approval code comes with the last one. Only use the statuses confirmed, chosen, kept, rejected or revised for something the reader said.",
			InputSchema: previewSchema(),
			Annotations: look,
			run:         func(raw json.RawMessage) (any, error) { return bounded(d.preview(raw)) },
		},
		{
			Name:        "save_catalogue",
			Title:       "Save the catalogue",
			Description: "Saves the changes from the last preview to the reader's catalogue file, keeps the earlier version, and reads the file back. Call it only after the reader has seen that preview and said yes. It never touches a book.",
			InputSchema: object([]string{"folder", "revision", "approval_code"}, map[string]any{
				"folder":        folderText(),
				"revision":      number("The revision the reader agreed to, from the preview."),
				"approval_code": text("The code from that preview."),
			}),
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false},
			run:         func(raw json.RawMessage) (any, error) { return d.save(raw) },
		},
	}
}

func object(required []string, properties map[string]any) map[string]any {
	schema := map[string]any{"type": "object", "additionalProperties": false, "properties": properties}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func text(about string) map[string]any { return map[string]any{"type": "string", "description": about} }
func number(about string) map[string]any {
	return map[string]any{"type": "integer", "description": about}
}
func yesNo(about string) map[string]any {
	return map[string]any{"type": "boolean", "description": about}
}
func list(about string, of map[string]any) map[string]any {
	return map[string]any{"type": "array", "description": about, "items": of}
}
func oneOf(about string, values []string) map[string]any {
	return map[string]any{"type": "string", "description": about, "enum": values}
}
func folderText() map[string]any {
	return text("Full path of the folder, for example /Volumes/Books or D:\\Books.")
}

func previewSchema() map[string]any {
	how := func(statuses []string, extra map[string]any) map[string]any {
		properties := map[string]any{
			"status": oneOf("suggested for anything the reader has not settled.", statuses),
			"source": oneOf("Where it comes from.", []string{"file_name", "folder_name", "reader", "web_search", "claude"}),
			"reason": text("One line the reader can check. Needed for every suggestion."),
		}
		for k, v := range extra {
			properties[k] = v
		}
		return object([]string{"status"}, properties)
	}
	value := map[string]any{"value": text("Leave out for unknown, or to confirm the value already recorded.")}
	one := how(detailStatuses, value)
	return object([]string{"folder"}, map[string]any{
		"folder": folderText(),
		"books": list("New books, or changes to recorded ones. At most 25.", object(nil, map[string]any{
			"key":       text("A nickname, so that links in this preview can name a new book."),
			"work":      text("The work ID of a recorded book. Leave out for a new book."),
			"edition":   text("The edition ID to change. Leave out to add an edition."),
			"title":     one,
			"authors":   how(detailStatuses, map[string]any{"values": list("Names, one each.", map[string]any{"type": "string"})}),
			"year":      one,
			"publisher": one,
			"language":  one,
			"isbn":      one,
			"series":    one,
			"shelf":     how(detailStatuses, map[string]any{"value": text("The shelf's name. A book has one shelf. Nothing moves on the computer.")}),
			"subjects":  list("Subject labels.", how(linkStatuses, map[string]any{"value": text("The subject's name.")})),
			"files":     list("The ref of each file, from list_books. A new book needs at least one.", map[string]any{"type": "string"}),
			"grouping":  how(detailStatuses, nil),
		})),
		"links": list("Links between two books.", how(linkStatuses, map[string]any{
			"from": text("A work ID or a key."),
			"to":   text("A work ID or a key."),
			"kind": oneOf("What joins them.", linkKinds),
		})),
		"loose_files": list("The ref of each file to record without deciding which book it is.", map[string]any{"type": "string"}),
		"moved_files": list("Only after the reader says a missing file is this one.", object([]string{"file", "path"}, map[string]any{
			"file": text("The file ID of the missing record."),
			"path": text("The ref of the file it became, from list_books."),
		})),
		"rename": list("New names for shelves or subjects.", object([]string{"id", "name"}, map[string]any{
			"id": text("The shelf or subject ID."), "name": text("The new name."),
		})),
		"include_file_changes": yesNo("Also record that catalogued files changed or cannot be found."),
		"keep_outside_edits":   yesNo("Only after the reader says to go on from the file as it is now, when it was changed outside Aqueduct or another version is newer."),
		"continue_from":        number("For the next part of the last preview, from next_from. Use it with the folder and nothing else."),
		"restore_revision":     text("The name of an earlier version from open_catalogue. Use it alone."),
	})
}

// strict refuses a misspelt entry instead of ignoring it.
func strict(raw json.RawMessage, into any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		return fmt.Errorf("the request could not be read: %w", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errors.New("the request holds extra text")
	}
	return nil
}

// bounded refuses an answer that is too long to arrive whole.
func bounded[T any](value T, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	if size := sizeOf(value); size > answerBytes {
		return nil, fmt.Errorf("the answer is too long to show whole (%d bytes). Nothing was saved. Ask for less at once", size)
	}
	return value, nil
}

func sizeOf(value any) int {
	text, err := readable(value)
	if err != nil {
		return answerBytes + 1
	}
	return len(text)
}

// fit takes as many entries as fit in one part, at least one, and says where the
// next part starts. There is no next part when next is 0.
func fit[T any](all []T, from, most, bytes int) (part []T, next int) {
	from = min(max(from, 0), len(all))
	to, used := from, 0
	for to < len(all) && to-from < most {
		size := sizeOf(all[to])
		if to > from && used+size > bytes {
			break
		}
		used += size
		to++
	}
	if to < len(all) {
		next = to
	}
	return all[from:to], next
}

// bookView is one book and what is recorded about it, a line for each detail.
type bookView struct {
	Work    string   `json:"work"`
	Known   []string `json:"recorded"`
	Unknown []string `json:"unknown"`
	Lines   int      `json:"lines_total,omitempty"`
	Next    int      `json:"more_lines_from,omitempty"`
}

// cut keeps one part of a long book. The unknown details follow the known ones.
func (v *bookView) cut(from, most, bytes int) {
	known, total := len(v.Known), len(v.Known)+len(v.Unknown)
	part, next := fit(slices.Concat(v.Known, v.Unknown), from, most, bytes)
	if len(part) == total {
		return
	}
	from = min(max(from, 0), total)
	split := min(max(known-from, 0), len(part))
	v.Known, v.Unknown, v.Lines, v.Next = part[:split], part[split:], total, next
}

type openReport struct {
	State           string         `json:"state"`
	Problem         string         `json:"problem,omitempty"`
	File            string         `json:"file"`
	Showing         string         `json:"showing_earlier_version,omitempty"`
	Revision        int            `json:"revision,omitempty"`
	SavedAt         string         `json:"saved_at,omitempty"`
	Inventory       *inventory     `json:"inventory_when_saved,omitempty"`
	Total           map[string]int `json:"total,omitempty"`
	Matching        int            `json:"matching"`
	Books           []bookView     `json:"books"`
	NextFrom        int            `json:"next_from,omitempty"`
	LooseFiles      []string       `json:"files_without_a_book"`
	LooseNext       int            `json:"files_without_a_book_next_from,omitempty"`
	EarlierVersions []revisionFile `json:"earlier_versions"`
	EarlierNext     int            `json:"earlier_versions_next_from,omitempty"`
	EarlierTotal    int            `json:"earlier_versions_total"`
	OtherCopies     string         `json:"other_copies,omitempty"`
}

func openCatalogue(raw json.RawMessage) (*openReport, error) {
	var args struct {
		Folder  string `json:"folder"`
		Find    string `json:"find"`
		Work    string `json:"work"`
		Show    string `json:"show"`
		From    int    `json:"from"`
		Version string `json:"version"`
	}
	if err := strict(raw, &args); err != nil {
		return nil, err
	}
	if args.Work != "" && (args.Find != "" || args.Show != "" && args.Show != "books") {
		return nil, errors.New("work has to be used without find or another list")
	}
	from, err := startOf(args.Show, args.From, "books", "files_without_a_book", "earlier_versions")
	if err != nil {
		return nil, err
	}
	l, now, err := visit(raw)
	if err != nil {
		return nil, err
	}
	defer l.close()
	report := &openReport{State: now.state, Problem: now.problem, File: l.cataloguePath(), Books: []bookView{},
		LooseFiles: []string{}, EarlierVersions: []revisionFile{}, EarlierTotal: len(now.history)}
	if len(now.others) > 0 {
		report.OtherCopies = someOf(now.others)
	}
	if at, wanted := from["earlier_versions"]; wanted {
		report.EarlierVersions, report.EarlierNext = fit(now.history, at, pageSize, listBytes)
	}
	c := now.c
	if args.Version != "" {
		// The state above stays that of the catalogue in use.
		if c, _, err = earlier(l, now, args.Version); err != nil {
			return nil, err
		}
		c.fillLists()
		report.Showing = args.Version
	}
	if c == nil {
		return report, nil
	}
	report.Revision, report.SavedAt, report.Inventory = c.Revision, c.SavedAt, &c.Inventory
	report.Total = map[string]int{"works": len(c.Works), "editions": len(c.Editions), "files": len(c.Files),
		"shelves": len(c.Shelves), "subjects": len(c.Subjects), "links": len(c.Links)}

	find := strings.ToLower(args.Find)
	var matches []work
	for _, w := range c.Works {
		if args.Work != "" {
			if w.ID == args.Work {
				matches = append(matches, w)
			}
		} else if strings.Contains(strings.ToLower(w.ID+" "+w.Title.Value+" "+strings.Join(w.Authors.Names, " ")), find) {
			matches = append(matches, w)
		}
	}
	report.Matching = len(matches)
	if args.Work != "" && len(matches) == 0 {
		return nil, fmt.Errorf("there is no book with the ID %q", args.Work)
	}
	start, wanted := from["books"]
	if args.Work != "" {
		start = 0 // Here, from counts lines of the one book.
	}
	page := matches[min(start, len(matches)):]
	page = page[:min(len(page), pageSize)]
	if !wanted {
		page = nil
	}
	views := map[string]*bookView{}
	owner := map[string]string{} // Which book an edition belongs to.
	for i := range page {
		report.Books = append(report.Books, bookView{Work: page[i].ID, Known: []string{}, Unknown: []string{}})
	}
	for i := range report.Books {
		views[report.Books[i].Work] = &report.Books[i]
		owner[report.Books[i].Work] = report.Books[i].Work
	}
	for _, e := range c.Editions {
		owner[e.ID] = e.Work.ID
	}
	files := map[string]bool{}
	var loose []string
	for _, f := range c.Files {
		files[f.ID] = true
		line := f.ID + " " + f.describe() + note(f.Note)
		if view := views[owner[f.Edition.ID]]; view != nil {
			view.Known = append(view.Known, line+f.Edition.describe())
		} else if f.Edition.ID == "" {
			loose = append(loose, line)
		}
	}
	report.Total["files_without_a_book"] = len(loose)
	if at, wanted := from["files_without_a_book"]; wanted && args.Work == "" {
		report.LooseFiles, report.LooseNext = fit(loose, at, pageSize, listBytes)
	}
	ends := map[string][]string{}
	for _, l := range c.Links {
		ends[l.ID] = []string{l.From, l.To}
	}
	for _, f := range c.facts() {
		if files[f.record] {
			continue // Already on one line above.
		}
		books := ends[f.record]
		if books == nil {
			books = []string{owner[f.record]}
		}
		for _, id := range books {
			view := views[id]
			switch {
			case view == nil:
			case f.value == "":
				view.Unknown = append(view.Unknown, f.record+" "+f.what)
			default:
				line := change{Record: f.record, What: f.what, After: f.shown, Status: f.Status, Source: f.Source, Reason: f.Reason}
				view.Known = append(view.Known, line.describe())
			}
		}
	}
	for i := range report.Books {
		if args.Work != "" {
			report.Books[i].cut(args.From, changesPerPreview, booksBytes)
		} else {
			report.Books[i].cut(0, linesPerBook, bookBytes)
		}
	}
	report.Books, _ = fit(report.Books, 0, pageSize, booksBytes)
	if to := start + len(report.Books); wanted && to < len(matches) {
		report.NextFrom = to
	}
	return report, nil
}

// visit opens the chosen folder and reads its catalogue.
func visit(raw json.RawMessage) (*library, *current, error) {
	folder, err := folderArgument(raw)
	if err != nil {
		return nil, nil, err
	}
	l, err := openLibrary(folder)
	if err != nil {
		return nil, nil, err
	}
	now, err := l.load()
	if err != nil {
		l.close()
		return nil, nil, err
	}
	return l, now, nil
}

// startOf says which lists to show and where each one starts. Without a choice,
// all are shown, and from counts for the first.
func startOf(show string, from int, lists ...string) (map[string]int, error) {
	from = max(from, 0)
	if show == "" {
		starts := map[string]int{}
		for _, name := range lists {
			starts[name] = 0
		}
		starts[lists[0]] = from
		return starts, nil
	}
	if !slices.Contains(lists, show) {
		return nil, fmt.Errorf("show has to be one of %s", strings.Join(lists, ", "))
	}
	return map[string]int{show: from}, nil
}

type newBook struct {
	Ref string `json:"ref"`
	bookFile
	PossibleMoveOf []string `json:"possible_move_of,omitempty"`
	PossibleMoves  int      `json:"possible_moves_total,omitempty"`
}

type listReport struct {
	Folder          string    `json:"folder"`
	Complete        bool      `json:"complete"`
	NotRead         []string  `json:"could_not_read,omitempty"`
	CatalogueState  string    `json:"catalogue_state"`
	Problem         string    `json:"problem,omitempty"`
	Seen            int       `json:"books_seen"`
	NotCatalogued   int       `json:"not_catalogued"`
	Books           []newBook `json:"books"`
	NextFrom        int       `json:"next_from,omitempty"`
	FileChanges     []string  `json:"changes_to_catalogued_files,omitempty"`
	FileChangesNext int       `json:"changes_next_from,omitempty"`
	FileChangeCount int       `json:"changes_to_catalogued_files_total"`
	CannotRecord    int       `json:"names_that_cannot_be_recorded,omitempty"`
}

func listBooks(raw json.RawMessage) (*listReport, error) {
	var args struct {
		Folder string `json:"folder"`
		Show   string `json:"show"`
		From   int    `json:"from"`
	}
	if err := strict(raw, &args); err != nil {
		return nil, err
	}
	from, err := startOf(args.Show, args.From, "books", "changes")
	if err != nil {
		return nil, err
	}
	l, now, err := visit(raw)
	if err != nil {
		return nil, err
	}
	defer l.close()
	if now.state == stateUnreadable {
		return nil, errors.New(now.problem + " Until then, nobody can say which books are in it")
	}
	look, err := surveyFolder(l.folder)
	if err != nil {
		return nil, err
	}
	seen := byPath(look)
	report := &listReport{Folder: l.folder, Complete: look.report.Complete, NotRead: look.unreadable[:min(len(look.unreadable), exampleLimit)],
		CatalogueState: now.state, Problem: now.problem, Seen: look.report.Books, Books: []newBook{}}
	known := map[string]bool{}
	c := now.c
	if c == nil {
		c = newCatalogue()
	}
	for _, f := range c.Files {
		known[f.LocalOnly.Path] = true
	}
	var fresh []bookFile
	for _, b := range look.books {
		switch {
		case !insideLibrary(b.Path):
			report.CannotRecord++
		case !known[b.Path]:
			known[b.Path] = true
			fresh = append(fresh, seen[b.Path])
		}
	}
	report.NotCatalogued = len(fresh)
	if at, wanted := from["books"]; wanted {
		page, next := fit(fresh, at, pageSize, booksBytes)
		report.NextFrom = next
		for _, b := range page {
			entry := newBook{Ref: refOf(b.Path), bookFile: b, PossibleMoveOf: possibleMoves(c, seen, b)}
			if total := len(entry.PossibleMoveOf); total > movesShown {
				// So many matches say nothing. Every missing file is in the changes.
				entry.PossibleMoveOf, entry.PossibleMoves = entry.PossibleMoveOf[:movesShown], total
			}
			report.Books = append(report.Books, entry)
		}
	}
	news := fileNews(c, look)
	report.FileChangeCount = len(news)
	if at, wanted := from["changes"]; wanted {
		var lines []string
		for _, f := range c.Files {
			if after, changed := news[f.ID]; changed {
				lines = append(lines, f.ID+" "+after.describe()+note(after.Note))
			}
		}
		report.FileChanges, report.FileChangesNext = fit(lines, at, pageSize, listBytes)
	}
	return report, nil
}

func note(text string) string {
	if text == "" {
		return ""
	}
	return ". " + text
}

type previewReport struct {
	NothingToSave bool     `json:"nothing_to_save,omitempty"`
	NothingSaved  string   `json:"nothing_is_saved_yet,omitempty"`
	Code          string   `json:"approval_code,omitempty"`
	File          string   `json:"file"`
	IsNew         bool     `json:"creates_the_catalogue"`
	FromRevision  int      `json:"from_revision,omitempty"`
	Revision      int      `json:"revision,omitempty"`
	ChangeCount   int      `json:"change_count"`
	Changes       []string `json:"changes"`
	NextFrom      int      `json:"next_from,omitempty"`
	Decisions     int      `json:"recorded_as_the_readers_decision"`
	Kept          []string `json:"suggestions_not_used_because_the_reader_decided,omitempty"`
	Notes         []string `json:"notes,omitempty"`
}

func (d *desk) preview(raw json.RawMessage) (*previewReport, error) {
	var p proposal
	if err := strict(raw, &p); err != nil {
		d.waiting = nil
		return nil, err
	}
	if p.ContinueFrom != 0 {
		return d.goOn(raw, &p)
	}
	d.waiting = nil // Asking again always cancels the earlier preview.
	l, now, err := visit(raw)
	if err != nil {
		return nil, err
	}
	defer l.close()
	if now.state == stateUnreadable {
		// This also covers going back. A warning would not be enough, because
		// nobody can say what the reader would be giving up.
		return nil, errors.New(now.problem)
	}
	report := &previewReport{File: l.cataloguePath(), Changes: []string{}}
	if now.problem != "" {
		report.Notes = append(report.Notes, now.problem)
	}
	if len(now.others) > 0 {
		report.Notes = append(report.Notes, "Other catalogue copies are in this folder, perhaps left by a sync service: "+someOf(now.others)+". Only "+catalogueFile+" is used.")
	}
	look, err := surveyFolder(l.folder)
	if err != nil {
		return nil, err
	}

	var next *catalogue
	var changes []change
	var lines []string
	if p.RestoreRevision != "" {
		next, changes, err = restore(l, now, &p, report)
	} else {
		next, changes, lines, err = propose(l, now, look, &p, report)
	}
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		report.NothingToSave = true
		return report, nil
	}

	next.Format, next.SchemaVersion, next.About = catalogueFormat, schemaVersion, catalogueAbout
	next.RevisionID, next.HelperVersion, next.SavedAt = newID("rev"), version, timestamp()
	next.Previous, next.Revision = nil, 1
	switch last := lastRevision(now); {
	case now.data != nil:
		at, err := l.keepName(now.data)
		if err != nil {
			return nil, err
		}
		next.Revision = last + 1
		next.Previous = &previous{Revision: now.c.Revision, RevisionID: now.c.RevisionID, File: path.Join(historyFolder, at), SHA256: digest(now.data)}
	case now.state == stateMissing:
		from, data, err := earlier(l, now, p.RestoreRevision)
		if err != nil {
			return nil, err
		}
		next.Revision = last + 1
		next.Previous = &previous{Revision: from.Revision, RevisionID: from.RevisionID, File: path.Join(historyFolder, p.RestoreRevision), SHA256: digest(data)}
	}
	next.Inventory = inventory{CheckedAt: timestamp(), Complete: look.report.Complete, BooksSeen: look.report.Books, PlacesNotRead: len(look.unreadable)}
	for _, b := range look.books {
		if b.Availability == isInCloud {
			next.Inventory.CloudOnly++
		}
	}
	if links := look.report.NeedsAttention["links_not_followed"]; links != nil {
		next.Inventory.LinksNotOpened = links.Count
	}
	next.Changes = recorded(next, changes)
	next.Scope = fmt.Sprintf("%d changes shown before saving", len(changes))
	if p.RestoreRevision != "" {
		next.Scope = "Went back to " + p.RestoreRevision
	}
	next.fillLists()
	if err := next.validate(); err != nil {
		return nil, fmt.Errorf("the proposal was refused and nothing was changed: %w", err)
	}

	if !look.report.Complete {
		report.Notes = append(report.Notes, fmt.Sprintf("%d places in the folder could not be read, so there may be books that are not listed.", len(look.unreadable)))
	}
	if now.data == nil {
		report.Notes = append(report.Notes, "Earlier versions will be kept beside it in "+historyFolder+".")
	}
	report.IsNew = now.data == nil
	report.Revision = next.Revision
	if now.c != nil {
		report.FromRevision = now.c.Revision
	}
	report.ChangeCount = len(changes)
	for _, c := range changes {
		lines = append(lines, c.describe())
		if (stated{Status: c.Status}).decided() {
			report.Decisions++
		}
	}
	// These exact bytes are what a yes allows, and nothing else is ever written.
	data, err := next.encode()
	if err != nil {
		return nil, err
	}
	if _, err := parse(data); err != nil {
		return nil, fmt.Errorf("the new catalogue did not pass its own check, so nothing was changed: %w", err)
	}
	w := &preview{lines: lines, answer: *report, folder: l.folder, self: l.self, revision: next.Revision, base: now.data, next: next, data: data}
	if err := w.showable(); err != nil {
		return nil, err
	}
	first, err := w.give(0)
	if err != nil {
		return nil, err
	}
	d.waiting = w
	return first, nil
}

// showable makes sure that every line can reach the reader whole. If one cannot,
// there is no preview at all, because nobody could check that line.
func (w *preview) showable() error {
	longest := previewBytes
	for _, line := range w.lines {
		longest = max(longest, sizeOf(line))
	}
	const wording = 1_000 // The code and the sentences that part adds.
	if size := sizeOf(w.answer) + wording + longest; size > answerBytes {
		return fmt.Errorf("one part of this preview is too long to show whole (%d bytes), so nobody could check it. Nothing was saved", size)
	}
	return nil
}

// give hands out the next lines of a preview. They only count as shown, and the
// code only exists, once the whole answer has passed its size check.
func (w *preview) give(from int) (*previewReport, error) {
	report := w.part(from)
	if _, err := bounded(report, nil); err != nil {
		return nil, err
	}
	w.shown = max(w.shown, from+len(report.Changes))
	if report.Code != "" {
		w.code = report.Code
	}
	return report, nil
}

// part works out the next lines of a preview and changes nothing. The code comes
// with the last line, so nothing can be saved while a line has not been shown.
func (w *preview) part(from int) *previewReport {
	report := w.answer
	report.Changes, report.NextFrom = fit(w.lines, from, changesPerPreview, previewBytes)
	shown := max(w.shown, from+len(report.Changes))
	if shown < len(w.lines) {
		report.NothingSaved = fmt.Sprintf("Nothing is saved yet, and this is not all. Show the reader these lines, then use continue_from for the rest. %d of %d lines have been shown.", shown, len(w.lines))
		return &report
	}
	report.Code = digest(w.data)[:12]
	report.NothingSaved = "Show the reader the file, every change and every note. Save only after a yes."
	return &report
}

func (d *desk) goOn(raw json.RawMessage, p *proposal) (*previewReport, error) {
	folder, err := folderArgument(raw)
	if err != nil {
		return nil, err
	}
	if p.changesSomething() || p.RestoreRevision != "" {
		return nil, errors.New("continue_from has to be used with the folder and nothing else")
	}
	w := d.waiting
	if w == nil || w.folder != folder {
		return nil, errors.New("there is no preview of this folder to continue. Make a new preview")
	}
	if p.ContinueFrom < 0 || p.ContinueFrom > w.shown || p.ContinueFrom >= len(w.lines) {
		return nil, fmt.Errorf("continue from %d, so that no line is skipped", min(w.shown, len(w.lines)-1))
	}
	return w.give(p.ContinueFrom)
}

// recorded is what the catalogue remembers about its own changes. A very long
// list is only counted, because the earlier version already holds the rest.
func recorded(next *catalogue, changes []change) []change {
	if fitsOnePreview(changes, nil) {
		return changes
	}
	return []change{{Record: next.LibraryID, What: "changed many details at once", After: fmt.Sprintf("%d changes, all shown before saving", len(changes)), Status: chosen, Source: "reader"}}
}

// lastRevision is the highest number in use, so a number is never used twice.
func lastRevision(now *current) int {
	last := 0
	if now.c != nil {
		last = now.c.Revision
	}
	for _, r := range now.history {
		last = max(last, r.Revision)
	}
	return max(last, 1)
}

func propose(l *library, now *current, look *survey, p *proposal, report *previewReport) (*catalogue, []change, []string, error) {
	switch now.state {
	case stateMissing:
		return nil, nil, nil, errors.New(now.problem + " To go back to an earlier version, use restore_revision")
	case stateEditedOutside:
		if !p.KeepOutsideEdits {
			return nil, nil, nil, errors.New(now.problem + " Nothing was changed. Ask the reader. If they made the changes, use keep_outside_edits. If not, use restore_revision")
		}
		if now.saved == nil {
			return nil, nil, nil, errors.New("the copy of that revision cannot be read, so the changes made outside Aqueduct cannot be shown. Nothing was changed")
		}
	}
	if now.state == stateConflict && !p.KeepOutsideEdits {
		return nil, nil, nil, errors.New(now.problem + " Nothing was changed. Ask the reader which one to go on from. For the catalogue in use now, use keep_outside_edits. For the other one, use restore_revision")
	}
	before := now.c
	base := now.c
	if base == nil {
		base = newCatalogue()
	}
	next, err := base.copy()
	if err != nil {
		return nil, nil, nil, err
	}
	if now.state == stateEditedOutside {
		before = now.saved
		if adoptOutsideEdits(now.saved, next) {
			report.Notes = append(report.Notes, "Edits to what Aqueduct records about itself, such as IDs, dates and past changes, are not kept.")
		}
	}

	news := fileNews(next, look)
	if p.IncludeFileChanges {
		done := 0
		for i := range next.Files {
			if after, changed := news[next.Files[i].ID]; changed && done < refreshPerPreview {
				next.Files[i] = after
				done++
			}
		}
		if len(news) > done {
			report.Notes = append(report.Notes, fmt.Sprintf("%d more file changes are left for the next preview.", len(news)-done))
		}
	} else if len(news) > 0 {
		report.Notes = append(report.Notes, fmt.Sprintf("%d catalogued files changed or cannot be found. That is not part of this preview.", len(news)))
	}

	e := &editor{c: next, seen: byPath(look), keys: map[string]string{}}
	if err := e.apply(p); err != nil {
		return nil, nil, nil, fmt.Errorf("the proposal was refused and nothing was changed: %w", err)
	}
	report.Kept = e.kept
	report.Notes = append(report.Notes, e.notes...)
	changes := compare(before, next)
	var lines []string
	if len(now.rivals) > 0 {
		var note string
		if note, lines, err = missingFrom(l, now); err != nil {
			return nil, nil, nil, err
		}
		report.Notes = append(report.Notes, note)
	}
	if len(now.rivals) > 0 || now.state == stateEditedOutside && len(changes) == 0 {
		// Saved even when nothing else changed, so the question is not asked again.
		changes = append([]change{{Record: next.LibraryID, What: "went on from the catalogue as it was found", After: "revision " + strconv.Itoa(now.c.Revision), Status: chosen, Source: "reader"}}, changes...)
	}
	// Claude can always propose fewer books. What the reader did by hand cannot be
	// split up, so that is shown in parts instead.
	if (now.state == stateNone || now.state == stateReady) && !fitsOnePreview(changes, e.kept) {
		return nil, nil, nil, fmt.Errorf("this makes %d changes, which is too much to check at once. Propose fewer books", len(changes))
	}
	return next, changes, lines, nil
}

// missingFrom lists how the catalogue in use differs from the newest other one,
// so the reader knows what they would leave behind.
func missingFrom(l *library, now *current) (note string, lines []string, err error) {
	name := now.rivals[0]
	data, err := l.readOwn(path.Join(historyFolder, name))
	if err != nil {
		return "", nil, err
	}
	other, err := parse(data)
	if err != nil {
		return "Going on from here leaves out " + name + ", which cannot be read, so nobody can say what it holds. It stays in the history.", nil, nil
	}
	for _, c := range compare(other, now.c) {
		lines = append(lines, "Compared with "+name+": "+c.describe())
	}
	return fmt.Sprintf("Going on from here leaves out what only %s holds. It stays in the history. The first %d lines show every difference.", name, len(lines)), lines, nil
}

// fitsOnePreview keeps what Claude proposes small enough to check at once.
func fitsOnePreview(changes []change, kept []string) bool {
	size := 0
	for _, c := range changes {
		size += sizeOf(c.describe())
	}
	for _, k := range kept {
		size += sizeOf(k)
	}
	return len(changes) <= changesPerPreview && size <= previewBytes
}

// restore brings back an earlier version as a new revision. Nothing in between
// is lost, so going back can itself be undone.
func restore(l *library, now *current, p *proposal, report *previewReport) (*catalogue, []change, error) {
	if p.changesSomething() {
		return nil, nil, errors.New("restore_revision has to be used alone")
	}
	next, _, err := earlier(l, now, p.RestoreRevision)
	if err != nil {
		return nil, nil, err
	}
	if now.c != nil && now.c.LibraryID != next.LibraryID {
		return nil, nil, errors.New("that version belongs to a different catalogue")
	}
	if now.c == nil {
		// There is nothing to compare with, so everything it holds is shown.
		report.Notes = append(report.Notes, "There is no catalogue to compare with. The lines show everything in the version that would come back.")
	}
	changes := compare(now.c, next)
	if len(changes) == 0 && now.state == stateReady {
		return next, nil, nil
	}
	back := change{Record: next.LibraryID, What: "went back to an earlier version", After: p.RestoreRevision, Status: chosen, Source: "reader"}
	return next, append([]change{back}, changes...), nil
}

// earlier reads one version from the history, by a name that was listed there.
func earlier(l *library, now *current, name string) (*catalogue, []byte, error) {
	if !slices.ContainsFunc(now.history, func(r revisionFile) bool { return r.File == name }) {
		return nil, nil, fmt.Errorf("there is no earlier version called %q", name)
	}
	data, err := l.readOwn(path.Join(historyFolder, name))
	if err != nil {
		return nil, nil, err
	}
	c, err := parse(data)
	if err != nil {
		return nil, nil, fmt.Errorf("that version cannot be used: %w", err)
	}
	return c, data, nil
}

type saveReport struct {
	Saved          bool     `json:"saved"`
	File           string   `json:"file"`
	Revision       int      `json:"revision"`
	ReadBack       bool     `json:"read_back_and_checked"`
	EarlierVersion string   `json:"earlier_version,omitempty"`
	Works          int      `json:"works"`
	Files          int      `json:"files"`
	Unknown        int      `json:"titles_unknown"`
	Suggested      int      `json:"titles_suggested"`
	Decided        int      `json:"titles_the_reader_decided"`
	BooksUntouched bool     `json:"no_book_was_opened_or_changed"`
	Confirmed      bool     `json:"drive_confirmed_it_is_permanent"`
	Notes          []string `json:"notes,omitempty"`
}

func (d *desk) save(raw json.RawMessage) (*saveReport, error) {
	var args struct {
		Folder   string `json:"folder"`
		Revision int    `json:"revision"`
		Code     string `json:"approval_code"`
	}
	if err := strict(raw, &args); err != nil {
		return nil, err
	}
	folder, err := folderArgument(raw)
	if err != nil {
		return nil, err
	}
	w := d.waiting
	if w != nil && w.code == "" {
		return nil, errors.New("the preview has not been shown to the end. Nothing was saved. Use continue_from to show the rest")
	}
	if w == nil || args.Code != w.code {
		return nil, errors.New("there is no preview with that code. Nothing was saved. Make a new preview and show it to the reader")
	}
	if folder != w.folder || args.Revision != w.revision {
		return nil, errors.New("the folder or revision is not the one in the preview. Nothing was saved")
	}
	l, err := openLibrary(folder)
	if err != nil {
		return nil, err
	}
	defer l.close()
	if !os.SameFile(l.self, w.self) {
		return nil, errors.New("this is not the same folder as in the preview, perhaps because a drive was swapped. Nothing was saved")
	}
	done, err := l.save(w.base, w.next, w.data)
	if done.placed {
		d.waiting = nil // An approval counts once.
	}
	if err != nil {
		return nil, err
	}

	// The answer comes from the file, not from memory.
	back, err := l.readOwn(catalogueFile)
	if err != nil {
		return nil, fmt.Errorf("the catalogue was saved but could not be opened again: %w", err)
	}
	c, err := parse(back)
	if err != nil {
		return nil, fmt.Errorf("the catalogue was saved but does not pass its check: %w", err)
	}
	report := &saveReport{Saved: true, File: l.cataloguePath(), Revision: c.Revision, ReadBack: true, Works: len(c.Works),
		Files: len(c.Files), BooksUntouched: true, Confirmed: done.confirmed, Notes: done.notes}
	if c.Previous != nil {
		report.EarlierVersion = c.Previous.File
	}
	for _, w := range c.Works {
		switch {
		case w.Title.Status == unknown:
			report.Unknown++
		case w.Title.decided():
			report.Decided++
		default:
			report.Suggested++
		}
	}
	return report, nil
}
