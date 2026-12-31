package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

// This file turns a proposal into exact changes. It works on a copy, so nothing
// here can touch the catalogue on disk.

const (
	booksPerPreview   = 25
	changesPerPreview = 400 // Every one is shown to the reader, so none is cut short.
	refreshPerPreview = 100
	previewBytes      = 50_000
)

// proposal is what Claude may ask for. Anything else is refused.
type proposal struct {
	Folder             string         `json:"folder"`
	Books              []bookProposal `json:"books"`
	Links              []linkProposal `json:"links"`
	LooseFiles         []string       `json:"loose_files"`
	MovedFiles         []movedFile    `json:"moved_files"`
	Rename             []name         `json:"rename"`
	IncludeFileChanges bool           `json:"include_file_changes"`
	KeepOutsideEdits   bool           `json:"keep_outside_edits"`
	RestoreRevision    string         `json:"restore_revision"`
	ContinueFrom       int            `json:"continue_from"`
}

type bookProposal struct {
	Key       string           `json:"key"` // A nickname, so links in the same proposal can name a new book.
	Work      string           `json:"work"`
	Edition   string           `json:"edition"`
	Title     *detailProposal  `json:"title"`
	Authors   *detailProposal  `json:"authors"`
	Year      *detailProposal  `json:"year"`
	Publisher *detailProposal  `json:"publisher"`
	Language  *detailProposal  `json:"language"`
	ISBN      *detailProposal  `json:"isbn"`
	Series    *detailProposal  `json:"series"`
	Shelf     *detailProposal  `json:"shelf"`
	Subjects  []detailProposal `json:"subjects"`
	Files     []string         `json:"files"`
	Grouping  *stated          `json:"grouping"` // Why these files, this edition and this book belong together.
}

type detailProposal struct {
	Value  string   `json:"value"`
	Values []string `json:"values"` // Only for authors.
	stated
}

type linkProposal struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
	stated
}

type movedFile struct {
	File string `json:"file"`
	Path string `json:"path"`
}

func newCatalogue() *catalogue {
	c := &catalogue{Format: catalogueFormat, SchemaVersion: schemaVersion, About: catalogueAbout, LibraryID: newID("lib")}
	c.fillLists()
	return c
}

// fillLists writes an empty list as [] and not as null.
func (c *catalogue) fillLists() {
	fill(&c.Works)
	fill(&c.Editions)
	fill(&c.Files)
	fill(&c.Shelves)
	fill(&c.Subjects)
	fill(&c.Links)
	fill(&c.Changes)
	for i := range c.Works {
		fill(&c.Works[i].Subjects)
	}
}

func fill[T any](list *[]T) {
	if *list == nil {
		*list = []T{}
	}
}

func (c *catalogue) copy() (*catalogue, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	twin := &catalogue{}
	if err := json.Unmarshal(data, twin); err != nil {
		return nil, err
	}
	twin.fillLists()
	return twin, nil
}

func (p *proposal) changesSomething() bool {
	return len(p.Books)+len(p.Links)+len(p.LooseFiles)+len(p.MovedFiles)+len(p.Rename) > 0 || p.IncludeFileChanges || p.KeepOutsideEdits
}

// editor applies one proposal to a copy of the catalogue.
type editor struct {
	c     *catalogue
	seen  map[string]bookFile // Books visible now, by path.
	refs  map[string]string   // Paths by their short reference.
	keys  map[string]string   // Nicknames for books added in this proposal.
	kept  []string            // Suggestions that lost to a decision of the reader.
	notes []string
}

func (e *editor) apply(p *proposal) error {
	if len(p.Books) > booksPerPreview {
		return fmt.Errorf("at most %d books fit in one preview, so the reader can check each one", booksPerPreview)
	}
	e.refs = map[string]string{}
	for at := range e.seen {
		e.refs[refOf(at)] = at
	}
	for _, m := range p.MovedFiles {
		m.Path = e.pathOf(m.Path)
		if err := e.moveRecord(m); err != nil {
			return err
		}
	}
	for i, b := range p.Books {
		if err := e.book(b); err != nil {
			return fmt.Errorf("book %d: %w", i+1, err)
		}
	}
	for _, at := range p.LooseFiles {
		f, err := e.fileAt(at)
		if err != nil {
			return err
		}
		if f.Edition.ID != "" {
			return fmt.Errorf("%s already belongs to %s", at, f.Edition.ID)
		}
	}
	for i, l := range p.Links {
		if err := e.link(l); err != nil {
			return fmt.Errorf("link %d: %w", i+1, err)
		}
	}
	for _, n := range p.Rename {
		if err := e.rename(n); err != nil {
			return err
		}
	}
	return nil
}

func (e *editor) book(b bookProposal) error {
	grouping := stated{Status: suggested, Source: "helper", Reason: "Proposed together as one book"}
	if len(b.Files) == 1 {
		grouping.Reason = "One file, recorded as one book"
	}
	if b.Grouping != nil {
		grouping = *b.Grouping
	}
	editionDetails := b.Year != nil || b.Publisher != nil || b.Language != nil || b.ISBN != nil || b.Series != nil
	w, ed := e.findWork(b.Work), e.findEdition(b.Edition)
	switch {
	case b.Work != "" && w == nil:
		return fmt.Errorf("there is no book with the ID %q", b.Work)
	case b.Edition != "" && ed == nil:
		return fmt.Errorf("there is no edition with the ID %q", b.Edition)
	case w == nil && ed != nil:
		w = e.findWork(ed.Work.ID)
	}

	isNew := w == nil
	if isNew {
		if len(b.Files) == 0 {
			return errors.New("a new book needs at least one file from the folder")
		}
		for _, at := range b.Files {
			if f := e.fileByPath(e.pathOf(at)); f != nil && f.Edition.ID != "" && !grouping.decided() {
				return fmt.Errorf("%s is already catalogued under %s. Use that record instead of adding the book again", at, e.workOf(f))
			}
		}
		if b.Title != nil {
			for _, other := range e.c.Works {
				if strings.EqualFold(tidy(other.Title.Value), tidy(b.Title.Value)) {
					e.notes = append(e.notes, fmt.Sprintf("%q has the same title as %s. They stay two records unless the reader says they are one book.", b.Title.Value, other.ID))
				}
			}
		}
		e.c.Works = append(e.c.Works, work{ID: newID("work"), Title: detail{stated: stated{Status: unknown}},
			Authors: people{stated: stated{Status: unknown}}, Shelf: pointer{stated: stated{Status: unknown}}, Subjects: []pointer{}})
		w = &e.c.Works[len(e.c.Works)-1]
	}
	if b.Key != "" {
		if e.keys[b.Key] != "" || strings.HasPrefix(b.Key, "work_") {
			return fmt.Errorf("the key %q is used twice or looks like an ID", b.Key)
		}
		e.keys[b.Key] = w.ID
	}

	if ed == nil && (isNew || editionDetails || len(b.Files) > 0) {
		none := detail{stated: stated{Status: unknown}}
		e.c.Editions = append(e.c.Editions, edition{ID: newID("ed"), Work: pointer{ID: w.ID, stated: grouping},
			Year: none, Publisher: none, Language: none, ISBN: none, Series: none})
		ed = &e.c.Editions[len(e.c.Editions)-1]
	} else if ed != nil && (ed.Work.ID != w.ID || b.Grouping != nil) {
		if err := e.point(ed.ID+" work", &ed.Work, w.ID, grouping); err != nil {
			return err
		}
	}

	if err := e.people(w.ID, &w.Authors, b.Authors); err != nil {
		return err
	}
	if err := e.detail(w.ID+" title", &w.Title, b.Title); err != nil {
		return err
	}
	if editionDetails {
		for _, d := range []struct {
			what string
			old  *detail
			new  *detailProposal
		}{{"year", &ed.Year, b.Year}, {"publisher", &ed.Publisher, b.Publisher}, {"language", &ed.Language, b.Language},
			{"isbn", &ed.ISBN, b.ISBN}, {"series", &ed.Series, b.Series}} {
			if err := e.detail(ed.ID+" "+d.what, d.old, d.new); err != nil {
				return err
			}
		}
	}
	if b.Shelf != nil {
		if err := e.shelf(w, *b.Shelf); err != nil {
			return err
		}
	}
	for _, s := range b.Subjects {
		if err := e.subject(w, s); err != nil {
			return err
		}
	}
	for _, at := range b.Files {
		f, err := e.fileAt(at)
		if err != nil {
			return err
		}
		if err := e.point(f.ID+" edition", &f.Edition, ed.ID, grouping); err != nil {
			return err
		}
	}
	return nil
}

// settle decides whether new may replace old. The reader's decisions only give
// way to the reader: a new value has to come from them, whatever its status.
func (e *editor) settle(what string, old, new stated, differs bool) bool {
	if old.settled() && (!new.settled() || differs && new.Source != "reader") {
		e.kept = append(e.kept, what)
		return false
	}
	return true
}

func (e *editor) detail(what string, old *detail, p *detailProposal) error {
	if p == nil {
		return nil
	}
	if len(p.Values) > 0 {
		return fmt.Errorf("%s takes one value", what)
	}
	next := detail{Value: tidy(p.Value), stated: p.stated}
	if next.Value == "" && next.decided() {
		if old.Value == "" {
			return fmt.Errorf("%s is unknown, so there is nothing to confirm", what)
		}
		next.Value = old.Value // "Yes, that is right."
	}
	if next.Value == old.Value && next.decided() {
		inherit(&next.stated, old.stated)
	}
	if next.Value == old.Value && !next.settled() || !e.settle(what, old.stated, next.stated, next.Value != old.Value) {
		return nil
	}
	*old = next
	return nil
}

func (e *editor) people(id string, old *people, p *detailProposal) error {
	if p == nil {
		return nil
	}
	if p.Value != "" {
		return errors.New("authors are given as a list in \"values\"")
	}
	next := people{stated: p.stated}
	for _, n := range p.Values {
		next.Names = append(next.Names, tidy(n))
	}
	if len(next.Names) == 0 && next.decided() {
		if len(old.Names) == 0 {
			return fmt.Errorf("the authors of %s are unknown, so there is nothing to confirm", id)
		}
		next.Names = old.Names
	}
	if slices.Equal(next.Names, old.Names) && next.decided() {
		inherit(&next.stated, old.stated)
	}
	same := slices.Equal(next.Names, old.Names)
	if same && !next.settled() || !e.settle(id+" authors", old.stated, next.stated, !same) {
		return nil
	}
	*old = next
	return nil
}

// inherit keeps the record of where a detail came from when the reader only
// says yes or no to it. A new reason brings its own source.
func inherit(next *stated, old stated) {
	if old.Source == "" || next.Reason != "" && next.Reason != old.Reason {
		return
	}
	next.Source, next.Reason = old.Source, old.Reason
}

func (e *editor) point(what string, old *pointer, id string, s stated) error {
	if s.Status == unknown {
		id = ""
	}
	if old.ID != "" && id != old.ID && (!s.settled() || old.settled() && s.Source != "reader") {
		return fmt.Errorf("%s is already %s. Only the reader can move it", what, old.ID)
	}
	if id == old.ID && !s.decided() {
		return nil
	}
	if id == old.ID {
		inherit(&s, old.stated)
	}
	*old = pointer{ID: id, stated: s}
	return nil
}

func (e *editor) shelf(w *work, p detailProposal) error {
	next := pointer{stated: p.stated}
	named := tidy(p.Value)
	switch {
	case named != "":
		next.ID = findName(e.c.Shelves, named) // Empty for a new shelf.
	case next.decided() && w.Shelf.ID == "":
		return fmt.Errorf("%s has no shelf to confirm", w.ID)
	case next.decided():
		next.ID = w.Shelf.ID
	}
	same := next.ID == w.Shelf.ID && (next.ID != "" || named == "")
	if same && next.decided() {
		inherit(&next.stated, w.Shelf.stated)
	}
	if same && !next.settled() || !e.settle(w.ID+" shelf", w.Shelf.stated, next.stated, !same) {
		return nil
	}
	if named != "" {
		next.ID = nameID(&e.c.Shelves, "shelf", named)
	}
	w.Shelf = next
	return nil
}

func (e *editor) subject(w *work, p detailProposal) error {
	named := tidy(p.Value)
	if named == "" {
		return errors.New("a subject needs a name in \"value\"")
	}
	id := nameID(&e.c.Subjects, "subj", named)
	for i := range w.Subjects {
		old := &w.Subjects[i]
		if old.ID != id {
			continue
		}
		next := p.stated
		inherit(&next, old.stated)
		if e.settle(w.ID+" subject "+named, old.stated, next, false) && next.decided() {
			old.stated = next
		}
		return nil
	}
	w.Subjects = append(w.Subjects, pointer{ID: id, stated: p.stated})
	return nil
}

func (e *editor) link(p linkProposal) error {
	from, to := e.bookNamed(p.From), e.bookNamed(p.To)
	if from == "" || to == "" {
		return fmt.Errorf("it joins a book that is not in the catalogue: %q and %q", p.From, p.To)
	}
	fresh := link{ID: newID("link"), From: from, To: to, Kind: p.Kind, stated: p.stated}
	for i := range e.c.Links {
		old := &e.c.Links[i]
		if old.pair() != fresh.pair() {
			continue
		}
		next := p.stated
		inherit(&next, old.stated)
		if e.settle(old.ID, old.stated, next, false) && next.decided() {
			old.stated = next
		}
		return nil
	}
	e.c.Links = append(e.c.Links, fresh)
	return nil
}

func (e *editor) rename(n name) error {
	for _, list := range [][]name{e.c.Shelves, e.c.Subjects} {
		for i := range list {
			if list[i].ID == n.ID {
				if note := "A new name for a shelf or subject changes it for every book that has it."; !slices.Contains(e.notes, note) {
					e.notes = append(e.notes, note)
				}
				list[i].Name = tidy(n.Name)
				return nil
			}
		}
	}
	return fmt.Errorf("there is no shelf or subject with the ID %q", n.ID)
}

// moveRecord follows a book the reader says was moved or renamed. The record
// keeps its ID, so corrections and links stay with it.
func (e *editor) moveRecord(m movedFile) error {
	i := slices.IndexFunc(e.c.Files, func(f file) bool { return f.ID == m.File })
	if i < 0 {
		return fmt.Errorf("there is no file record with the ID %q", m.File)
	}
	f := &e.c.Files[i]
	if _, here := e.seen[f.LocalOnly.Path]; here {
		return fmt.Errorf("%s is still where it was, so the other file is a separate one", f.LocalOnly.Path)
	}
	book, here := e.seen[m.Path]
	if !here {
		return fmt.Errorf("%s was not seen in the folder", m.Path)
	}
	if e.fileByPath(m.Path) != nil {
		return fmt.Errorf("%s already has its own record", m.Path)
	}
	if book.Format != f.Format {
		return fmt.Errorf("%s is a different format", m.Path)
	}
	f.LocalOnly.Path = m.Path
	observe(f, book)
	return nil
}

// refOf is a short stand-in for a path. An accented letter can be stored in two
// ways that look the same, and a path that is typed again may get the other one.
func refOf(at string) string { return "seen_" + digest([]byte(at))[:12] }

func (e *editor) pathOf(at string) string {
	if full, known := e.refs[at]; known {
		return full
	}
	return at
}

// fileAt finds the record for a visible file, or adds one.
func (e *editor) fileAt(at string) (*file, error) {
	at = e.pathOf(at)
	if f := e.fileByPath(at); f != nil {
		return f, nil
	}
	book, here := e.seen[at]
	if !here {
		return nil, fmt.Errorf("%q was not seen in the folder. Use the exact path from list_books", at)
	}
	e.c.Files = append(e.c.Files, file{ID: newID("file"), Edition: pointer{stated: stated{Status: unknown}},
		Format: book.Format, LocalOnly: location{Path: book.Path}})
	f := &e.c.Files[len(e.c.Files)-1]
	observe(f, book)
	return f, nil
}

// observe records what the computer reports now. It adds an observation only
// when the size or date is really different.
func observe(f *file, book bookFile) {
	f.Availability, f.Note = book.Availability, ""
	if last := len(f.Observations) - 1; last < 0 || !sameObservation(f.Observations[last], book) {
		f.Observations = append(f.Observations, observation{ID: newID("obs"), Number: len(f.Observations) + 1,
			Bytes: book.Bytes, Modified: book.Modified, FirstSeen: timestamp()})
	}
}

func sameObservation(o observation, book bookFile) bool {
	if book.Bytes == nil && book.Modified == "" {
		return true // The computer cannot tell now, which is no sign of a change.
	}
	return sameSize(o.Bytes, book.Bytes) && momentsApart(o.Modified, book.Modified) == 0
}

func sameSize(a, b *int64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// roundedDates is how far apart two dates of one file can be after it was copied
// to a FAT or exFAT drive. It only helps to guess where a missing file went. For
// a file that is still in its place, any difference counts as a change.
const roundedDates = 2 * time.Second

func momentsApart(a, b string) time.Duration {
	x, errX := time.Parse(time.RFC3339, a)
	y, errY := time.Parse(time.RFC3339, b)
	switch {
	case a == b:
		return 0
	case errX != nil || errY != nil:
		return math.MaxInt64
	}
	return x.Sub(y).Abs()
}

// fileNews compares the catalogue with what is visible now. It returns what
// each changed record would become, and changes nothing itself.
func fileNews(c *catalogue, look *survey) map[string]file {
	seen := byPath(look)
	news := map[string]file{}
	for _, f := range c.Files {
		next := f
		next.Observations = slices.Clone(f.Observations)
		if book, here := seen[f.LocalOnly.Path]; here {
			observe(&next, book)
		} else {
			next.Availability, next.Note = isUnavailable, "Not found where it was"
			if couldNotLook(look, f.LocalOnly.Path) {
				next.Note = "The folder it is in could not be read"
			}
		}
		if next.Availability != f.Availability || next.Note != f.Note || len(next.Observations) != len(f.Observations) {
			news[f.ID] = next
		}
	}
	return news
}

func couldNotLook(look *survey, at string) bool {
	return slices.ContainsFunc(look.unreadable, func(place string) bool {
		return place == "." || place == at || strings.HasPrefix(at, place+"/")
	})
}

// possibleMoves lists missing records that a new file might be. It is only a
// hint: the same size and name do not prove it is the same book.
func possibleMoves(c *catalogue, seen map[string]bookFile, book bookFile) []string {
	var matches []string
	for _, f := range c.Files {
		if _, here := seen[f.LocalOnly.Path]; here || f.Format != book.Format || book.Bytes == nil {
			continue
		}
		last := f.Observations[len(f.Observations)-1]
		if sameSize(last.Bytes, book.Bytes) &&
			(momentsApart(last.Modified, book.Modified) <= roundedDates || strings.EqualFold(path.Base(f.LocalOnly.Path), path.Base(book.Path))) {
			matches = append(matches, f.ID)
		}
	}
	return matches
}

func byPath(look *survey) map[string]bookFile {
	seen := map[string]bookFile{}
	for _, b := range look.books {
		// A leftover cloud placeholder never hides the real file beside it.
		if old, taken := seen[b.Path]; insideLibrary(b.Path) && (!taken || old.Bytes == nil) {
			seen[b.Path] = b
		}
	}
	return seen
}

func (e *editor) findWork(id string) *work {
	for i := range e.c.Works {
		if e.c.Works[i].ID == id {
			return &e.c.Works[i]
		}
	}
	return nil
}

func (e *editor) findEdition(id string) *edition {
	for i := range e.c.Editions {
		if e.c.Editions[i].ID == id {
			return &e.c.Editions[i]
		}
	}
	return nil
}

func (e *editor) fileByPath(at string) *file {
	for i := range e.c.Files {
		if e.c.Files[i].LocalOnly.Path == at {
			return &e.c.Files[i]
		}
	}
	return nil
}

func (e *editor) workOf(f *file) string {
	if ed := e.findEdition(f.Edition.ID); ed != nil {
		return ed.Work.ID
	}
	return ""
}

func (e *editor) bookNamed(key string) string {
	if e.findWork(key) != nil {
		return key
	}
	return e.keys[key]
}

func findName(list []name, named string) string {
	for _, n := range list {
		if strings.EqualFold(n.Name, named) {
			return n.ID
		}
	}
	return ""
}

// nameID finds a shelf or subject by name, or adds it.
func nameID(list *[]name, prefix, named string) string {
	if id := findName(*list, named); id != "" {
		return id
	}
	*list = append(*list, name{ID: newID(prefix), Name: named})
	return (*list)[len(*list)-1].ID
}

// fact is one comparable line of a catalogue.
type fact struct {
	record, what string
	value, shown string
	stated
	local bool
}

func (f fact) key() string { return f.record + "\x00" + f.what }

// facts lists everything a catalogue says, one line at a time and always in the
// same order. Comparing two lists gives the exact changes between them.
func (c *catalogue) facts() []fact {
	labels := map[string]string{}
	for _, n := range slices.Concat(c.Shelves, c.Subjects) {
		labels[n.ID] = n.Name
	}
	for _, w := range c.Works {
		labels[w.ID] = w.Title.Value
	}
	show := func(id string) string {
		if labels[id] == "" {
			return id
		}
		return labels[id] + " (" + id + ")"
	}
	var all []fact
	add := func(record, what, value, shown string, s stated, local bool) {
		all = append(all, fact{record, what, value, shown, s, local})
	}
	for _, n := range c.Shelves {
		add(n.ID, "shelf name", n.Name, n.Name, stated{}, false)
	}
	for _, n := range c.Subjects {
		add(n.ID, "subject name", n.Name, n.Name, stated{}, false)
	}
	for _, w := range c.Works {
		add(w.ID, "title", w.Title.Value, w.Title.Value, w.Title.stated, false)
		names := strings.Join(w.Authors.Names, "; ")
		add(w.ID, "authors", names, names, w.Authors.stated, false)
		add(w.ID, "shelf", w.Shelf.ID, show(w.Shelf.ID), w.Shelf.stated, false)
		for _, s := range w.Subjects {
			add(w.ID, "subject "+s.ID, s.ID, show(s.ID), s.stated, false)
		}
	}
	for _, e := range c.Editions {
		add(e.ID, "edition of", e.Work.ID, show(e.Work.ID), e.Work.stated, false)
		for _, d := range e.details() {
			add(e.ID, d.label, d.Value, d.Value, d.stated, false)
		}
	}
	for _, f := range c.Files {
		add(f.ID, "file", f.LocalOnly.Path, f.LocalOnly.Path, stated{}, true)
		add(f.ID, "format", f.Format, f.Format, stated{}, false)
		add(f.ID, "file of", f.Edition.ID, f.Edition.ID, f.Edition.stated, false)
		seen := f.Availability
		if f.Note != "" {
			seen += ": " + f.Note
		}
		add(f.ID, "availability", seen, seen, stated{}, false)
		for _, o := range f.Observations {
			text := o.describe()
			add(f.ID, fmt.Sprintf("observation %d (%s)", o.Number, o.ID), text, text, stated{}, false)
		}
	}
	for _, l := range c.Links {
		add(l.ID, "link", l.From+l.Kind+l.To, show(l.From)+" "+l.Kind+" "+show(l.To), l.stated, false)
	}
	return all
}

func (o observation) describe() string {
	text := "size unknown"
	if o.Bytes != nil {
		text = fmt.Sprintf("%d bytes", *o.Bytes)
	}
	if o.Modified != "" {
		text += ", dated " + o.Modified
	}
	return text
}

func (f file) describe() string {
	belongs := "not yet matched to a book"
	if f.Edition.ID != "" {
		belongs = "for " + f.Edition.ID
	}
	return fmt.Sprintf("%q (%s, %s, %s), %s", f.LocalOnly.Path, f.Format, f.Availability, f.Observations[len(f.Observations)-1].describe(), belongs)
}

// describe puts one change on one line, with nothing left out.
func (c change) describe() string {
	value := func(text string) string {
		if text == "" {
			return "unknown"
		}
		return strconv.Quote(text) // A strange character in a name is shown, not obeyed.
	}
	line := c.Record + " " + c.What + ": "
	switch {
	case c.What == "file added":
		line += c.After // Already written out by file.describe.
	case strings.HasSuffix(c.What, " removed"):
		return line + value(c.Before)
	case c.Before == "" && c.StatusBefore == "":
		line += value(c.After)
	default:
		line += value(c.Before) + " -> " + value(c.After)
	}
	if c.StatusBefore != "" && c.StatusBefore != c.Status {
		line += " (was " + c.StatusBefore + ")"
	}
	return line + stated{c.Status, c.Source, c.Reason}.describe()
}

func (s stated) describe() string {
	if s.Status == "" {
		return ""
	}
	text := " [" + s.Status
	if s.Source != "" {
		text += ", source: " + s.Source
	}
	text += "]"
	if s.Reason != "" {
		text += " because: " + s.Reason
	}
	return text
}

// compare lists the exact difference between two catalogues. A detail that was
// never known is left out, so an empty field is not reported as news.
func compare(before, after *catalogue) []change {
	old, seen := map[string]fact{}, map[string]bool{}
	var removed []fact
	if before != nil {
		removed = before.facts()
		for _, f := range removed {
			old[f.key()] = f
		}
	}
	changes := []change{}
	added := map[string]bool{}
	for _, f := range after.Files {
		if _, existed := old[f.ID+"\x00file"]; !existed {
			added[f.ID] = true
			changes = append(changes, change{Record: f.ID, What: "file added", After: f.describe(), Status: f.Edition.Status,
				Source: f.Edition.Source, Reason: f.Edition.Reason, LocalOnly: true})
		}
	}
	for _, f := range after.facts() {
		seen[f.key()] = true
		if added[f.record] {
			continue // A new file is described in one line above.
		}
		was, existed := old[f.key()]
		if existed && was.value == f.value && was.stated == f.stated || !existed && f.value == "" {
			continue
		}
		c := change{Record: f.record, What: f.what, After: f.shown, Status: f.Status, Source: f.Source, Reason: f.Reason, LocalOnly: f.local}
		if existed {
			c.Before, c.StatusBefore = was.shown, was.Status
		}
		changes = append(changes, c)
	}
	for _, f := range removed {
		if !seen[f.key()] && f.value != "" {
			changes = append(changes, change{Record: f.record, What: f.what + " removed", Before: f.shown, StatusBefore: f.Status, LocalOnly: f.local})
		}
	}
	return changes
}

// adoptOutsideEdits marks what the reader changed by hand as the reader's
// choice, so that later suggestions cannot undo it.
func adoptOutsideEdits(saved, edited *catalogue) (bookkeeping bool) {
	bookkeeping = restoreBookkeeping(saved, edited)
	old := map[string]fact{}
	for _, f := range saved.facts() {
		old[f.key()] = f
	}
	mark := func(record, what, value string, s *stated, decision string) {
		was, existed := old[fact{record: record, what: what}.key()]
		switch {
		case existed && was.value == value && was.Reason == s.Reason:
			return
		case value == "":
			if existed && was.value != "" {
				s.Source = "reader" // Emptied on purpose.
			}
			return
		case !s.decided():
			s.Status = decision
		}
		if !existed || was.value != value {
			if existed && was.Reason == s.Reason && decision == chosen {
				s.Reason = "" // It explained the old value.
			}
			s.Source = "reader"
		} else if s.Status == decision && !was.decided() {
			s.Source = "reader"
		}
	}
	for i := range edited.Works {
		w := &edited.Works[i]
		mark(w.ID, "title", w.Title.Value, &w.Title.stated, chosen)
		mark(w.ID, "authors", strings.Join(w.Authors.Names, "; "), &w.Authors.stated, chosen)
		mark(w.ID, "shelf", w.Shelf.ID, &w.Shelf.stated, chosen)
		for j := range w.Subjects {
			mark(w.ID, "subject "+w.Subjects[j].ID, w.Subjects[j].ID, &w.Subjects[j].stated, revised)
		}
	}
	for i := range edited.Editions {
		e := &edited.Editions[i]
		mark(e.ID, "edition of", e.Work.ID, &e.Work.stated, chosen)
		mark(e.ID, "year", e.Year.Value, &e.Year.stated, chosen)
		mark(e.ID, "publisher", e.Publisher.Value, &e.Publisher.stated, chosen)
		mark(e.ID, "language", e.Language.Value, &e.Language.stated, chosen)
		mark(e.ID, "isbn", e.ISBN.Value, &e.ISBN.stated, chosen)
		mark(e.ID, "series", e.Series.Value, &e.Series.stated, chosen)
	}
	for i := range edited.Files {
		f := &edited.Files[i]
		mark(f.ID, "file of", f.Edition.ID, &f.Edition.stated, chosen)
	}
	for i := range edited.Links {
		l := &edited.Links[i]
		mark(l.ID, "link", l.From+l.Kind+l.To, &l.stated, revised)
	}
	return bookkeeping
}

// restoreBookkeeping puts back what Aqueduct records about itself, such as IDs
// and dates. Those are not the reader's to state, and it says when it did so.
func restoreBookkeeping(saved, edited *catalogue) bool {
	before, _ := edited.encode()
	works, editions, files, shelves, subjects, links := edited.Works, edited.Editions, edited.Files, edited.Shelves, edited.Subjects, edited.Links
	*edited = *saved
	edited.Works, edited.Editions, edited.Files, edited.Shelves, edited.Subjects, edited.Links = works, editions, files, shelves, subjects, links
	first := map[string]string{}
	for _, f := range saved.Files {
		for _, o := range f.Observations {
			first[o.ID] = o.FirstSeen
		}
	}
	for i := range edited.Files {
		for j := range edited.Files[i].Observations {
			if o := &edited.Files[i].Observations[j]; first[o.ID] != "" {
				o.FirstSeen = first[o.ID]
			}
		}
	}
	after, _ := edited.encode()
	return !slices.Equal(before, after)
}
