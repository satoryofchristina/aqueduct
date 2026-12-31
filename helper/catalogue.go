package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// This file describes the catalogue: one JSON file that belongs to the reader.
// docs/catalogue-format.md explains the same format for people.

const (
	catalogueFormat = "aqueduct-catalogue"
	schemaVersion   = 1
	catalogueAbout  = "This is your library catalogue. It belongs to you and opens in any text editor. Anything marked local_only describes this computer and should not be shared."
)

// How sure a detail is. "Confirmed" means the reader checked it as a fact.
// "Chosen" means the reader wants it this way, which is not a claim of fact.
const (
	unknown   = "unknown"
	suggested = "suggested"
	confirmed = "confirmed"
	chosen    = "chosen"
)

// What happened to a subject label or a link between two books.
const (
	kept     = "kept"
	rejected = "rejected"
	revised  = "revised"
)

// Whether a file could be seen at the last check.
const (
	isHere        = "available"
	isInCloud     = "cloud_only"
	isUnavailable = "unavailable"
)

var (
	detailStatuses = []string{unknown, suggested, confirmed, chosen}
	linkStatuses   = []string{suggested, kept, rejected, revised}
	sources        = []string{"file_name", "folder_name", "reader", "web_search", "claude", "helper"}
	linkKinds      = []string{"related", "same_subject", "continues", "responds_to", "same_series", "translation_of"}
)

type catalogue struct {
	Format        string    `json:"format"`
	SchemaVersion int       `json:"schema_version"`
	About         string    `json:"about"`
	LibraryID     string    `json:"library_id"`
	Revision      int       `json:"revision"`
	RevisionID    string    `json:"revision_id"`
	Previous      *previous `json:"previous,omitempty"`
	SavedAt       string    `json:"saved_at"`
	HelperVersion string    `json:"helper_version"`
	Scope         string    `json:"scope"` // What the reader agreed to in this revision.
	Inventory     inventory `json:"inventory"`
	Works         []work    `json:"works"`
	Editions      []edition `json:"editions"`
	Files         []file    `json:"files"`
	Shelves       []name    `json:"shelves"`
	Subjects      []name    `json:"subjects"`
	Links         []link    `json:"links"`
	Changes       []change  `json:"changes"`
}

type previous struct {
	Revision   int    `json:"revision"`
	RevisionID string `json:"revision_id,omitempty"`
	File       string `json:"file"`
	SHA256     string `json:"sha256"`
}

type inventory struct {
	CheckedAt      string `json:"checked_at"`
	Complete       bool   `json:"complete"`
	BooksSeen      int    `json:"books_seen"`
	CloudOnly      int    `json:"cloud_only"`
	PlacesNotRead  int    `json:"places_not_read"`
	LinksNotOpened int    `json:"shortcuts_not_followed"`
}

// stated says how a detail is known. Everything Claude proposes carries one.
type stated struct {
	Status string `json:"status"`
	Source string `json:"source,omitempty"`
	Reason string `json:"reason,omitempty"`
}

type detail struct {
	Value string `json:"value,omitempty"`
	stated
}

type people struct {
	Names []string `json:"names,omitempty"`
	stated
}

// pointer names another record in the catalogue.
type pointer struct {
	ID string `json:"id,omitempty"`
	stated
}

type work struct {
	ID       string    `json:"id"`
	Title    detail    `json:"title"`
	Authors  people    `json:"authors"`
	Shelf    pointer   `json:"shelf"`
	Subjects []pointer `json:"subjects"`
}

type edition struct {
	ID        string  `json:"id"`
	Work      pointer `json:"work"`
	Year      detail  `json:"year"`
	Publisher detail  `json:"publisher"`
	Language  detail  `json:"language"`
	ISBN      detail  `json:"isbn"`
	Series    detail  `json:"series"`
}

type file struct {
	ID           string        `json:"id"`
	Edition      pointer       `json:"edition"`
	Format       string        `json:"format"`
	Availability string        `json:"availability"`
	Note         string        `json:"availability_note,omitempty"`
	LocalOnly    location      `json:"local_only"`
	Observations []observation `json:"observations"`
}

type location struct {
	Path string `json:"path"`
}

// observation is what the computer reported about a file. A new one is added
// when the size or date changes. It never says what is inside the file.
type observation struct {
	ID        string `json:"id"`
	Number    int    `json:"number"`
	Bytes     *int64 `json:"bytes,omitempty"`
	Modified  string `json:"modified,omitempty"`
	FirstSeen string `json:"first_seen"`
}

type name struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type link struct {
	ID   string `json:"id"`
	From string `json:"from_work"`
	To   string `json:"to_work"`
	Kind string `json:"kind"`
	stated
}

type change struct {
	Record       string `json:"record"`
	What         string `json:"what"`
	Before       string `json:"before,omitempty"`
	After        string `json:"after,omitempty"`
	StatusBefore string `json:"status_before,omitempty"`
	Status       string `json:"status,omitempty"`
	Source       string `json:"source,omitempty"`
	Reason       string `json:"reason,omitempty"`
	LocalOnly    bool   `json:"local_only,omitempty"`
}

// pair is the same for two links that say the same thing. "A is related to B"
// also says that B is related to A, but "A continues B" does not.
func (l link) pair() string {
	from, to := l.From, l.To
	if slices.Contains([]string{"related", "same_subject", "same_series"}, l.Kind) && from > to {
		from, to = to, from
	}
	return from + " " + l.Kind + " " + to
}

// decided is true when the reader, not Claude, settled it.
func (s stated) decided() bool {
	return slices.Contains([]string{confirmed, chosen, kept, rejected, revised}, s.Status)
}

// settled also covers a detail the reader emptied on purpose. A later guess must
// not fill it again.
func (s stated) settled() bool {
	return s.decided() || s.Status == unknown && s.Source == "reader"
}

var idPattern = regexp.MustCompile(`^(lib|rev|work|ed|file|obs|shelf|subj|link)_[0-9a-f]{12}$`)

func newID(prefix string) string {
	var random [6]byte
	_, _ = rand.Read(random[:]) // Go stops the program if this ever fails.
	return prefix + "_" + hex.EncodeToString(random[:])
}

func timestamp() string { return time.Now().UTC().Format(time.RFC3339) }

// encode always writes the same catalogue as the same bytes.
func (c *catalogue) encode() ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(c); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// parse reads a catalogue strictly. Anything it does not recognise is refused,
// because saving would otherwise drop something the reader added by hand.
func parse(data []byte) (*catalogue, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")) // Some editors add this mark.
	if !utf8.Valid(data) {
		return nil, errors.New("it is not saved as UTF-8 text")
	}
	var head struct {
		Format        string `json:"format"`
		SchemaVersion int    `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return nil, fmt.Errorf("it is not valid JSON: %w", err)
	}
	if head.Format != catalogueFormat {
		return nil, errors.New("it is not an Aqueduct catalogue")
	}
	if head.SchemaVersion != schemaVersion {
		return nil, fmt.Errorf("it uses format version %d, and this helper only knows version %d", head.SchemaVersion, schemaVersion)
	}
	if err := repeatedKeys(data); err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	c := &catalogue{}
	if err := decoder.Decode(c); err != nil {
		return nil, fmt.Errorf("it holds something this helper does not recognise: %w", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("it holds extra text after the catalogue")
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return c, nil
}

// repeatedKeys refuses an entry that is written twice in one record. Go would
// silently keep only the last one.
func repeatedKeys(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	var walk func() error
	walk = func() error {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		switch token {
		case json.Delim('{'):
			seen := map[string]bool{}
			for decoder.More() {
				key, err := decoder.Token()
				if err != nil {
					return err
				}
				folded := strings.ToLower(key.(string))
				if seen[folded] {
					return fmt.Errorf("%q is written twice in the same record", key)
				}
				seen[folded] = true
				if err := walk(); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
		case json.Delim('['):
			for decoder.More() {
				if err := walk(); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
		}
		return err
	}
	return walk()
}

// validate checks every rule the format promises, so that a catalogue which
// passes can be trusted by the rest of the helper.
func (c *catalogue) validate() error {
	if c.Format != catalogueFormat || c.SchemaVersion != schemaVersion {
		return errors.New("the format or its version is wrong")
	}
	ids := map[string]string{}
	use := func(id, prefix string) error {
		if !idPattern.MatchString(id) || !strings.HasPrefix(id, prefix+"_") {
			return fmt.Errorf("%q is not a valid %s ID", id, prefix)
		}
		if ids[id] != "" {
			return fmt.Errorf("the ID %s is used twice", id)
		}
		ids[id] = prefix
		return nil
	}
	if err := errors.Join(use(c.LibraryID, "lib"), use(c.RevisionID, "rev")); err != nil {
		return err
	}
	if c.Revision < 1 {
		return errors.New("the revision number must be 1 or more")
	}
	if (c.Previous == nil) != (c.Revision == 1) {
		return errors.New("every revision after the first must name the one before it")
	}
	if c.Previous != nil && c.Previous.Revision >= c.Revision {
		return errors.New("the earlier revision is not earlier")
	}
	for _, at := range []string{c.SavedAt, c.Inventory.CheckedAt} {
		if _, err := time.Parse(time.RFC3339, at); err != nil {
			return fmt.Errorf("%q is not a date and time", at)
		}
	}

	// Every ID is collected first, so records may point forwards or backwards.
	for i := range c.Works {
		if err := use(c.Works[i].ID, "work"); err != nil {
			return err
		}
	}
	for i := range c.Editions {
		if err := use(c.Editions[i].ID, "ed"); err != nil {
			return err
		}
	}
	for i := range c.Files {
		if err := use(c.Files[i].ID, "file"); err != nil {
			return err
		}
	}
	for _, list := range []struct {
		prefix string
		names  []name
	}{{"shelf", c.Shelves}, {"subj", c.Subjects}} {
		taken := map[string]bool{}
		for _, n := range list.names {
			if err := use(n.ID, list.prefix); err != nil {
				return err
			}
			if n.Name != tidy(n.Name) || n.Name == "" {
				return fmt.Errorf("%s needs a name without extra spaces", n.ID)
			}
			if err := checkText("the name of "+n.ID, n.Name, 100); err != nil {
				return err
			}
			if taken[strings.ToLower(n.Name)] {
				return fmt.Errorf("the name %q is used twice", n.Name)
			}
			taken[strings.ToLower(n.Name)] = true
		}
	}

	for _, w := range c.Works {
		if err := errors.Join(
			checkDetail(w.ID+" title", w.Title.Value != "", []string{w.Title.Value}, w.Title.stated),
			checkDetail(w.ID+" authors", len(w.Authors.Names) > 0, w.Authors.Names, w.Authors.stated),
			checkPointer(w.ID+" shelf", w.Shelf, "shelf", ids),
		); err != nil {
			return err
		}
		labels := map[string]bool{}
		for _, s := range w.Subjects {
			if ids[s.ID] != "subj" {
				return fmt.Errorf("%s has a subject that does not exist: %q", w.ID, s.ID)
			}
			if labels[s.ID] {
				return fmt.Errorf("%s has the subject %s twice", w.ID, s.ID)
			}
			labels[s.ID] = true
			if err := checkStated(w.ID+" subject "+s.ID, s.stated, linkStatuses); err != nil {
				return err
			}
		}
	}
	for _, e := range c.Editions {
		if e.Work.ID == "" {
			return fmt.Errorf("%s does not say which book it belongs to", e.ID)
		}
		if err := checkPointer(e.ID+" work", e.Work, "work", ids); err != nil {
			return err
		}
		for _, d := range e.details() {
			if err := checkDetail(e.ID+" "+d.label, d.Value != "", []string{d.Value}, d.stated); err != nil {
				return err
			}
		}
	}
	paths := map[string]bool{}
	for _, f := range c.Files {
		if err := checkPointer(f.ID+" edition", f.Edition, "ed", ids); err != nil {
			return err
		}
		if !insideLibrary(f.LocalOnly.Path) {
			return fmt.Errorf("%s has a path that is not inside the library", f.ID)
		}
		if paths[f.LocalOnly.Path] {
			return fmt.Errorf("two file records have the same path: %s", f.LocalOnly.Path)
		}
		paths[f.LocalOnly.Path] = true
		if !bookFormats["."+f.Format] {
			return fmt.Errorf("%s has an unknown format: %q", f.ID, f.Format)
		}
		if !slices.Contains([]string{isHere, isInCloud, isUnavailable}, f.Availability) {
			return fmt.Errorf("%s has an unknown availability: %q", f.ID, f.Availability)
		}
		if err := checkText(f.ID+" availability note", f.Note, 200); err != nil {
			return err
		}
		if len(f.Observations) == 0 {
			return fmt.Errorf("%s has no observations", f.ID)
		}
		for i, o := range f.Observations {
			if err := use(o.ID, "obs"); err != nil {
				return err
			}
			if o.Number != i+1 {
				return fmt.Errorf("the observations of %s are not numbered in order", f.ID)
			}
			if o.Bytes != nil && *o.Bytes < 0 {
				return fmt.Errorf("%s has a size below zero", o.ID)
			}
			for _, at := range []string{o.Modified, o.FirstSeen} {
				if _, err := time.Parse(time.RFC3339, at); err != nil && (at != "" || o.FirstSeen == "") {
					return fmt.Errorf("%s has a date that cannot be read: %q", o.ID, at)
				}
			}
		}
	}
	pairs := map[string]bool{}
	for _, l := range c.Links {
		if err := use(l.ID, "link"); err != nil {
			return err
		}
		if ids[l.From] != "work" || ids[l.To] != "work" {
			return fmt.Errorf("%s joins a book that does not exist", l.ID)
		}
		if l.From == l.To {
			return fmt.Errorf("%s joins a book to itself", l.ID)
		}
		if !slices.Contains(linkKinds, l.Kind) {
			return fmt.Errorf("%s has an unknown kind: %q", l.ID, l.Kind)
		}
		if pairs[l.pair()] {
			return fmt.Errorf("the same link is recorded twice: %s", l.ID)
		}
		pairs[l.pair()] = true
		if l.Reason == "" {
			return fmt.Errorf("%s has no reason", l.ID)
		}
		if err := checkStated(l.ID, l.stated, linkStatuses); err != nil {
			return err
		}
	}
	return nil
}

type labelled struct {
	label string
	detail
}

func (e *edition) details() []labelled {
	return []labelled{{"year", e.Year}, {"publisher", e.Publisher}, {"language", e.Language}, {"isbn", e.ISBN}, {"series", e.Series}}
}

func checkDetail(what string, known bool, values []string, s stated) error {
	if known != (s.Status != unknown) {
		return fmt.Errorf("%s: a detail is either unknown or has a value, not both", what)
	}
	for _, v := range values {
		if v != strings.TrimSpace(v) || known && v == "" {
			return fmt.Errorf("%s: a value is blank or has spaces around it", what)
		}
		if err := checkText(what, v, 500); err != nil {
			return err
		}
	}
	return checkStated(what, s, detailStatuses)
}

func checkPointer(what string, p pointer, prefix string, ids map[string]string) error {
	if p.ID != "" && ids[p.ID] != prefix {
		return fmt.Errorf("%s points to something that does not exist: %q", what, p.ID)
	}
	if (p.ID != "") != (p.Status != unknown) {
		return fmt.Errorf("%s: it is either unknown or points to a record, not both", what)
	}
	return checkStated(what, p.stated, detailStatuses)
}

func checkStated(what string, s stated, allowed []string) error {
	if !slices.Contains(allowed, s.Status) {
		return fmt.Errorf("%s: the status %q is not one of %s", what, s.Status, strings.Join(allowed, ", "))
	}
	if s.Status == unknown {
		if s.Source != "" && !slices.Contains(sources, s.Source) {
			return fmt.Errorf("%s: unknown source %q", what, s.Source)
		}
		return checkText(what+" reason", s.Reason, 300)
	}
	if !slices.Contains(sources, s.Source) {
		return fmt.Errorf("%s: the source %q is not one of %s", what, s.Source, strings.Join(sources, ", "))
	}
	if s.Status == suggested && s.Source == "reader" {
		return fmt.Errorf("%s: what the reader says is a decision, not a suggestion", what)
	}
	if s.Status == suggested && s.Reason == "" {
		return fmt.Errorf("%s: a suggestion needs a reason", what)
	}
	return checkText(what+" reason", s.Reason, 300)
}

// checkText keeps every entry to one readable line. The limit also keeps
// passages from books out of the catalogue.
func checkText(what, text string, limit int) error {
	if utf8.RuneCountInString(text) > limit {
		return fmt.Errorf("%s is longer than %d characters", what, limit)
	}
	for _, r := range text {
		if unicode.IsControl(r) || r == utf8.RuneError || r == '\u2028' || r == '\u2029' {
			return fmt.Errorf("%s holds a line break or a character that cannot be shown", what)
		}
	}
	return nil
}

func tidy(text string) string { return strings.Join(strings.Fields(text), " ") }

// insideLibrary accepts only a plain path below the chosen folder. Windows also
// reads "\" as a separator, so ".." is refused on either side of one.
func insideLibrary(path string) bool {
	if path == "." || !fs.ValidPath(path) || !utf8.ValidString(path) || strings.ContainsRune(path, 0) {
		return false
	}
	return !slices.Contains(strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '\\' }), "..") &&
		!strings.HasPrefix(path, `\`)
}
