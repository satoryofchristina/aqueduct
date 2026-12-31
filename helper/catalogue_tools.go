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

const pageSize = 25

// preview is a change that was shown and not yet saved. Only the newest one is
// kept, in memory, so an old approval can never be used.
type preview struct {
	code     string
	folder   string
	self     os.FileInfo
	revision int
	base     []byte
	next     *catalogue
	data     []byte // Set by the first try at saving, so a second try writes the same bytes.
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
				"folder": folderText(),
				"find":   text("Only show books whose title, author or ID contains this."),
				"from":   number("Where to continue, from next_from in the last answer."),
			}),
			Annotations: look,
			run:         func(raw json.RawMessage) (any, error) { return openCatalogue(raw) },
		},
		{
			Name:        "list_books",
			Title:       "List books not yet catalogued",
			Description: "Lists up to 25 ebook files that are not in the catalogue, by name, size and date, and says which catalogued files changed or cannot be found. Never opens a book or downloads one from the cloud. Changes nothing.",
			InputSchema: object([]string{"folder"}, map[string]any{
				"folder": folderText(),
				"from":   number("Where to continue, from next_from in the last answer."),
			}),
			Annotations: look,
			run:         func(raw json.RawMessage) (any, error) { return listBooks(raw) },
		},
		{
			Name:        "preview_catalogue",
			Title:       "Preview catalogue changes",
			Description: "Works out the exact changes to the catalogue and where they would be saved. It saves nothing. Show the reader the file, the revision, every change and every note, then ask for a yes before calling save_catalogue. Only use the statuses confirmed, chosen, kept, rejected or revised for something the reader said.",
			InputSchema: previewSchema(),
			Annotations: look,
			run:         func(raw json.RawMessage) (any, error) { return d.preview(raw) },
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

// bookView is one book and everything recorded about it, a line for each detail.
type bookView struct {
	Work    string   `json:"work"`
	Known   []string `json:"recorded"`
	Unknown []string `json:"unknown"`
}

type openReport struct {
	State           string         `json:"state"`
	Problem         string         `json:"problem,omitempty"`
	File            string         `json:"file"`
	Revision        int            `json:"revision,omitempty"`
	SavedAt         string         `json:"saved_at,omitempty"`
	Inventory       *inventory     `json:"inventory_when_saved,omitempty"`
	Total           map[string]int `json:"total,omitempty"`
	Matching        int            `json:"matching"`
	Books           []bookView     `json:"books"`
	LooseFiles      []string       `json:"files_without_a_book"`
	NextFrom        int            `json:"next_from,omitempty"`
	EarlierVersions []revisionFile `json:"earlier_versions"`
	EarlierTotal    int            `json:"earlier_versions_total"`
	OtherCopies     []string       `json:"other_copies,omitempty"`
}

func openCatalogue(raw json.RawMessage) (*openReport, error) {
	var args struct {
		Folder string `json:"folder"`
		Find   string `json:"find"`
		From   int    `json:"from"`
	}
	if err := strict(raw, &args); err != nil {
		return nil, err
	}
	l, now, err := visit(raw)
	if err != nil {
		return nil, err
	}
	defer l.close()
	report := &openReport{State: now.state, Problem: now.problem, File: l.cataloguePath(), Books: []bookView{},
		LooseFiles: []string{}, EarlierVersions: now.history[:min(len(now.history), pageSize)],
		EarlierTotal: len(now.history), OtherCopies: now.others}
	c := now.c
	if c == nil {
		return report, nil
	}
	report.Revision, report.SavedAt, report.Inventory = c.Revision, c.SavedAt, &c.Inventory
	report.Total = map[string]int{"works": len(c.Works), "editions": len(c.Editions), "files": len(c.Files),
		"shelves": len(c.Shelves), "subjects": len(c.Subjects), "links": len(c.Links)}

	find := strings.ToLower(args.Find)
	var matches []work
	for _, w := range c.Works {
		if strings.Contains(strings.ToLower(w.ID+" "+w.Title.Value+" "+strings.Join(w.Authors.Names, " ")), find) {
			matches = append(matches, w)
		}
	}
	report.Matching = len(matches)
	page, next := pageOf(matches, args.From)
	report.NextFrom = next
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
	loose := 0
	for _, f := range c.Files {
		files[f.ID] = true
		line := f.ID + " " + f.describe() + note(f.Note)
		if view := views[owner[f.Edition.ID]]; view != nil {
			view.Known = append(view.Known, line+f.Edition.describe())
		} else if f.Edition.ID == "" {
			loose++
			if len(report.LooseFiles) < pageSize {
				report.LooseFiles = append(report.LooseFiles, line)
			}
		}
	}
	report.Total["files_without_a_book"] = loose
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

func pageOf[T any](all []T, from int) (page []T, next int) {
	from = min(max(from, 0), len(all))
	to := min(from+pageSize, len(all))
	if to < len(all) {
		next = to
	}
	return all[from:to], next
}

type newBook struct {
	Ref string `json:"ref"`
	bookFile
	PossibleMoveOf []string `json:"possible_move_of,omitempty"`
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
	FileChangeCount int       `json:"changes_to_catalogued_files_total"`
	CannotRecord    int       `json:"names_that_cannot_be_recorded,omitempty"`
}

func listBooks(raw json.RawMessage) (*listReport, error) {
	var args struct {
		Folder string `json:"folder"`
		From   int    `json:"from"`
	}
	if err := strict(raw, &args); err != nil {
		return nil, err
	}
	l, now, err := visit(raw)
	if err != nil {
		return nil, err
	}
	defer l.close()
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
	page, next := pageOf(fresh, args.From)
	report.NextFrom = next
	for _, b := range page {
		report.Books = append(report.Books, newBook{refOf(b.Path), b, possibleMoves(c, seen, b)})
	}
	news := fileNews(c, look)
	report.FileChangeCount = len(news)
	for _, f := range c.Files {
		if after, changed := news[f.ID]; changed && len(report.FileChanges) < pageSize {
			report.FileChanges = append(report.FileChanges, f.ID+" "+after.describe()+note(after.Note))
		}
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
	Decisions     int      `json:"recorded_as_the_readers_decision"`
	Kept          []string `json:"suggestions_not_used_because_the_reader_decided,omitempty"`
	Notes         []string `json:"notes,omitempty"`
}

func (d *desk) preview(raw json.RawMessage) (*previewReport, error) {
	d.waiting = nil // Asking again always cancels the earlier preview.
	var p proposal
	if err := strict(raw, &p); err != nil {
		return nil, err
	}
	l, now, err := visit(raw)
	if err != nil {
		return nil, err
	}
	defer l.close()
	report := &previewReport{File: l.cataloguePath(), Changes: []string{}}
	if now.problem != "" {
		report.Notes = append(report.Notes, now.problem)
	}
	if len(now.others) > 0 {
		report.Notes = append(report.Notes, "Other catalogue copies are in this folder, perhaps left by a sync service: "+strings.Join(now.others, ", ")+". Only "+catalogueFile+" is used.")
	}
	look, err := surveyFolder(l.folder)
	if err != nil {
		return nil, err
	}

	var next *catalogue
	var changes []change
	if p.RestoreRevision != "" {
		next, changes, err = restore(l, now, &p)
	} else {
		next, changes, err = propose(l, now, look, &p, report)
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
		next.Previous = &previous{Revision: last, File: path.Join(historyFolder, at), SHA256: digest(now.data)}
		if now.c != nil {
			next.Previous.Revision, next.Previous.RevisionID = now.c.Revision, now.c.RevisionID
		}
	case now.state == stateMissing:
		data, err := l.readOwn(path.Join(historyFolder, p.RestoreRevision))
		if err != nil {
			return nil, err
		}
		from, err := parse(data)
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
	next.Changes = changes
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
		report.Changes = append(report.Changes, c.describe())
		if (stated{Status: c.Status}).decided() {
			report.Decisions++
		}
	}
	report.NothingSaved = "Show the reader the file, every change and every note. Save only after a yes."
	report.Code = strings.TrimPrefix(newID("ok"), "ok_")
	d.waiting = &preview{code: report.Code, folder: l.folder, self: l.self, revision: next.Revision, base: now.data, next: next}
	return report, nil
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

func propose(l *library, now *current, look *survey, p *proposal, report *previewReport) (*catalogue, []change, error) {
	switch now.state {
	case stateUnreadable, stateMissing:
		return nil, nil, errors.New(now.problem + " To go back to an earlier version, use restore_revision")
	case stateEditedOutside:
		if !p.KeepOutsideEdits {
			return nil, nil, errors.New(now.problem + " Nothing was changed. Ask the reader. If they made the changes, use keep_outside_edits. If not, use restore_revision")
		}
		if now.saved == nil {
			return nil, nil, errors.New("the copy of that revision cannot be read, so the changes made outside Aqueduct cannot be shown. Nothing was changed")
		}
	}
	if now.state == stateConflict && !p.KeepOutsideEdits {
		return nil, nil, errors.New(now.problem + " Nothing was changed. Ask the reader which one to go on from. For the catalogue in use now, use keep_outside_edits. For the other one, use restore_revision")
	}
	before := now.c
	base := now.c
	if base == nil {
		base = newCatalogue()
	}
	next, err := base.copy()
	if err != nil {
		return nil, nil, err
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
		return nil, nil, fmt.Errorf("the proposal was refused and nothing was changed: %w", err)
	}
	report.Kept = e.kept
	report.Notes = append(report.Notes, e.notes...)
	changes := compare(before, next)
	if len(now.rivals) > 0 {
		lost, err := missingFrom(l, now)
		if err != nil {
			return nil, nil, err
		}
		report.Notes = append(report.Notes, lost)
	}
	if len(now.rivals) > 0 || now.state == stateEditedOutside && len(changes) == 0 {
		// Saved even when nothing else changed, so the question is not asked again.
		changes = append([]change{{Record: next.LibraryID, What: "went on from the catalogue as it was found", After: "revision " + strconv.Itoa(now.c.Revision), Status: chosen, Source: "reader"}}, changes...)
	}
	if !fitsOnePreview(changes) {
		return nil, nil, fmt.Errorf("this makes %d changes, which is too much to check at once. Propose fewer books", len(changes))
	}
	return next, changes, nil
}

// missingFrom says how the catalogue in use differs from the newest other one,
// so the reader knows what they would leave behind.
func missingFrom(l *library, now *current) (string, error) {
	data, err := l.readOwn(path.Join(historyFolder, now.rivals[0]))
	if err != nil {
		return "", err
	}
	other, err := parse(data)
	if err != nil {
		return "Going on from here leaves out " + now.rivals[0] + ", which cannot be read. It stays in the history.", nil
	}
	differences := compare(other, now.c)
	text := fmt.Sprintf("Going on from here leaves out what only %s holds. It stays in the history. The two differ in %d places", now.rivals[0], len(differences))
	for i, c := range differences {
		if i == pageSize {
			return text + "; and more", nil
		}
		text += "; " + c.describe()
	}
	return text, nil
}

// fitsOnePreview keeps a preview small enough to reach the reader whole. Claude
// may cut a long answer short, and nobody can agree to what was cut.
func fitsOnePreview(changes []change) bool {
	size := 0
	for _, c := range changes {
		size += len(c.describe())
	}
	return len(changes) <= changesPerPreview && size <= previewBytes
}

// restore brings back an earlier version as a new revision. Nothing in between
// is lost, so going back can itself be undone.
func restore(l *library, now *current, p *proposal) (*catalogue, []change, error) {
	if len(p.Books)+len(p.Links)+len(p.LooseFiles)+len(p.MovedFiles)+len(p.Rename) > 0 || p.IncludeFileChanges || p.KeepOutsideEdits {
		return nil, nil, errors.New("restore_revision has to be used alone")
	}
	if !slices.ContainsFunc(now.history, func(r revisionFile) bool { return r.File == p.RestoreRevision }) {
		return nil, nil, fmt.Errorf("there is no earlier version called %q", p.RestoreRevision)
	}
	data, err := l.readOwn(path.Join(historyFolder, p.RestoreRevision))
	if err != nil {
		return nil, nil, err
	}
	next, err := parse(data)
	if err != nil {
		return nil, nil, fmt.Errorf("that version cannot be used: %w", err)
	}
	if now.c != nil && now.c.LibraryID != next.LibraryID {
		return nil, nil, errors.New("that version belongs to a different catalogue")
	}
	back := change{Record: next.LibraryID, What: "went back to an earlier version", After: p.RestoreRevision, Status: chosen, Source: "reader"}
	if now.c == nil {
		return next, []change{back}, nil
	}
	changes := compare(now.c, next)
	if len(changes) == 0 && now.state == stateReady {
		return next, nil, nil
	}
	if !fitsOnePreview(changes) {
		back.Reason = fmt.Sprintf("It makes %d changes, too many to list one by one", len(changes))
		changes = nil
	}
	return next, append([]change{back}, changes...), nil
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
	if w.data == nil {
		w.next.SavedAt = timestamp()
		if w.data, err = w.next.encode(); err != nil {
			return nil, err
		}
		if _, err := parse(w.data); err != nil {
			w.data = nil
			return nil, fmt.Errorf("the new catalogue did not pass its own check, so nothing was saved: %w", err)
		}
	}
	notes, err := l.save(w.base, w.next, w.data)
	if err != nil {
		return nil, err
	}
	d.waiting = nil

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
		Files: len(c.Files), BooksUntouched: true, Notes: notes}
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
