package subimporter

// Fork (integrations listmonk/IMPORT-SHEET-SPEC) -- the plain-column subscriber import. A CSV
// whose headers are exactly email, name, lang (required) plus the declared SheetAttribs; any
// other header refuses the whole file. ParseSheet is the one pure parser the preview and the
// confirm both call; SheetPreview reads (never writes) what the import would do. The writes go
// through the stock session (Session.LoadRows) with the unchanged statements.

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"

	"github.com/knadh/listmonk/models"
	"github.com/lib/pq"
)

// SheetAttribs (D2) is the declared list of attribute names a sheet import may fill, in template
// order. It ships EMPTY. Adding a name is the reviewed act: the fill statement writes a non-blank
// cell OVER the person's stored value for that key (only name and lang are fill-only).
var SheetAttribs = []string{}

// ReservedAttribs (D2) are the attribute keys an import may never carry: system-written values.
// A new system-written attribute must be added here.
var ReservedAttribs = []string{
	"signups", "verification", "shop_links", "creator", "open_seed", "confirms",
	"suppressed", "suppressed_reversed", "loyalty_rewards_creator_site_url",
}

const (
	sheetColEmail      = "email"
	sheetColName       = "name"
	sheetColLang       = "lang"
	sheetColAttributes = "attributes"

	// SheetTemplateName is the template download's file name (D7).
	SheetTemplateName = "subscriber-import-template.csv"

	// sheetListCap caps the skipped and duplicates lists in a preview (D8).
	sheetListCap = 200

	// The delimiter names the preview reports.
	DelimComma     = "comma"
	DelimSemicolon = "semicolon"
	DelimTab       = "tab"
)

var regexSheetAttrib = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// SheetHeaders (D7) is the accepted header set in template order: the three required headers,
// then SheetAttribs. The parser validates against it and the template is written from it.
func SheetHeaders() []string {
	return sheetHeadersFor(SheetAttribs)
}

func sheetHeadersFor(attribs []string) []string {
	return append([]string{sheetColEmail, sheetColName, sheetColLang}, attribs...)
}

// SheetTemplate (D7) is the template file: a UTF-8 BOM and the header line, no data row.
func SheetTemplate() []byte {
	return append(append([]byte(nil), utf8BOM...), []byte(strings.Join(SheetHeaders(), ",")+"\r\n")...)
}

// validateSheetRoster (I4) checks a SheetAttribs roster: lower-case identifiers, unique, and
// disjoint from ReservedAttribs, the three core headers and the retired attributes column.
func validateSheetRoster(attribs []string) error {
	seen := map[string]bool{}
	reserved := map[string]bool{sheetColEmail: true, sheetColName: true, sheetColLang: true, sheetColAttributes: true}
	for _, r := range ReservedAttribs {
		reserved[r] = true
	}
	for _, a := range attribs {
		if !regexSheetAttrib.MatchString(a) {
			return fmt.Errorf("sheet attribute %q is not a lower-case identifier", a)
		}
		if seen[a] {
			return fmt.Errorf("sheet attribute %q repeats", a)
		}
		if reserved[a] {
			return fmt.Errorf("sheet attribute %q is reserved", a)
		}
		seen[a] = true
	}
	return nil
}

// SheetHeaderError (D1) refuses a file over its header row. Nothing was parsed.
type SheetHeaderError struct {
	Missing    []string
	Unknown    []string
	Reserved   []string
	Repeated   []string
	Attributes bool
	// Blank -- the header row has an empty column (a stray comma, an empty spreadsheet column).
	Blank    bool
	Accepted []string
}

func (e *SheetHeaderError) Error() string {
	var parts []string
	if len(e.Missing) > 0 {
		parts = append(parts, "missing required column(s): "+strings.Join(e.Missing, ", "))
	}
	if e.Attributes {
		parts = append(parts, "the attributes (JSON) column is no longer used: download the template")
	}
	if len(e.Reserved) > 0 {
		parts = append(parts, "system-written column(s) cannot be imported: "+strings.Join(e.Reserved, ", "))
	}
	if len(e.Unknown) > 0 {
		parts = append(parts, "unknown column(s): "+strings.Join(e.Unknown, ", "))
	}
	if e.Blank {
		parts = append(parts, "the header row has an empty column")
	}
	if len(e.Repeated) > 0 {
		parts = append(parts, "column(s) appear more than once: "+strings.Join(e.Repeated, ", "))
	}
	return strings.Join(parts, "; ") + ". Accepted columns: " + strings.Join(e.Accepted, ", ")
}

// LangCount is an unrecognised lang value and how many subscribers carried it.
type LangCount struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

// Sheet is ParseSheet's outcome.
type Sheet struct {
	Encoding  string
	Delimiter string
	// Rows is every data row read (blank lines excluded): Subs + Skipped + DuplicateRows.
	Rows       int
	Subs       []SubReq
	Skipped    []Skipped
	Duplicates []Duplicate
	// DuplicateRows counts the later rows of repeated emails (the first row wins).
	DuplicateRows int
	// Languages counts subscribers per lang code; "none" counts those without one.
	Languages    map[string]int
	Unrecognised []LangCount
	BlankNames   int
}

// sheetDelimiter (D1) picks the delimiter that splits the header line into the most fields:
// comma, semicolon or tab; comma on a tie.
func sheetDelimiter(text string) (rune, string) {
	line := text
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		line = text[:i]
	}
	best, name, n := ',', DelimComma, -1
	for _, d := range []struct {
		r    rune
		name string
	}{{',', DelimComma}, {';', DelimSemicolon}, {'\t', DelimTab}} {
		rd := csv.NewReader(strings.NewReader(line))
		rd.Comma = d.r
		rd.LazyQuotes = true
		rd.FieldsPerRecord = -1
		rec, err := rd.Read()
		if err != nil {
			continue
		}
		if len(rec) > n {
			best, name, n = d.r, d.name, len(rec)
		}
	}
	return best, name
}

// normSheetHeader (D1) trims, lower-cases and strips non-ASCII bytes (a BOM).
func normSheetHeader(h string) string {
	return strings.ToLower(strings.TrimSpace(regexCleanStr.ReplaceAllString(h, "")))
}

// ParseSheet (D1, D3) decodes, validates the header and reads every row. It touches no database;
// im supplies the stock email validation. A header problem is a *SheetHeaderError.
func ParseSheet(im *Importer, data []byte) (*Sheet, error) {
	return parseSheet(im, data, SheetAttribs)
}

func parseSheet(im *Importer, data []byte, attribs []string) (*Sheet, error) {
	text, enc := DecodeText(data)
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("the file is empty")
	}
	delim, delimName := sheetDelimiter(text)

	rd := csv.NewReader(strings.NewReader(text))
	rd.Comma = delim
	rd.LazyQuotes = true
	rd.FieldsPerRecord = -1

	hdr, err := rd.Read()
	if err != nil {
		return nil, fmt.Errorf("error reading header: %w", err)
	}

	// The header: every column must be an accepted one, each once, and the three required present.
	accepted := sheetHeadersFor(attribs)
	acceptedSet := map[string]bool{}
	for _, h := range accepted {
		acceptedSet[h] = true
	}
	reserved := map[string]bool{}
	for _, r := range ReservedAttribs {
		reserved[r] = true
	}
	var (
		herr = &SheetHeaderError{Accepted: accepted}
		idx  = map[string]int{}
		bad  bool
	)
	for i, raw := range hdr {
		h := normSheetHeader(raw)
		if h == "" {
			herr.Blank = true
			bad = true
			continue
		}
		if _, dup := idx[h]; dup {
			herr.Repeated = appendOnce(herr.Repeated, h)
			bad = true
			continue
		}
		idx[h] = i
		switch {
		case acceptedSet[h]:
		case h == sheetColAttributes:
			herr.Attributes = true
			bad = true
		case reserved[h]:
			herr.Reserved = append(herr.Reserved, h)
			bad = true
		default:
			herr.Unknown = append(herr.Unknown, h)
			bad = true
		}
	}
	for _, req := range []string{sheetColEmail, sheetColName, sheetColLang} {
		if _, ok := idx[req]; !ok {
			herr.Missing = append(herr.Missing, req)
			bad = true
		}
	}
	if bad {
		return nil, herr
	}

	out := &Sheet{
		Encoding:     enc,
		Delimiter:    delimName,
		Skipped:      []Skipped{},
		Duplicates:   []Duplicate{},
		Languages:    map[string]int{},
		Unrecognised: []LangCount{},
	}
	var (
		firstRow   = map[string]int{} // email -> index into out.Subs
		dupIdx     = map[string]int{} // email -> index into out.Duplicates
		unrecIdx   = map[string]int{}
		nHdr       = len(hdr)
		emailIdx   = idx[sheetColEmail]
		nameIdx    = idx[sheetColName]
		langIdx    = idx[sheetColLang]
		parseFails = 0
	)
	subRows := []int{}
	for {
		rec, err := rd.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			var pe *csv.ParseError
			if !errors.As(err, &pe) {
				return nil, fmt.Errorf("error reading the file: %w", err)
			}
			// A line that still fails to parse is skipped and reported (D3).
			parseFails++
			if parseFails > 100000 {
				return nil, fmt.Errorf("error reading the file: %w", err)
			}
			out.Rows++
			out.Skipped = append(out.Skipped, Skipped{Row: pe.StartLine, Reason: "could not read the row: " + pe.Err.Error()})
			continue
		}
		line, _ := rd.FieldPos(0)

		blank := true
		for _, c := range rec {
			if strings.TrimSpace(c) != "" {
				blank = false
				break
			}
		}
		if blank {
			continue
		}
		out.Rows++

		if len(rec) != nHdr {
			out.Skipped = append(out.Skipped, Skipped{Row: line, Email: cellAt(rec, emailIdx),
				Reason: fmt.Sprintf("the row has %d columns, the header has %d", len(rec), nHdr)})
			continue
		}

		rawEmail := strings.TrimSpace(rec[emailIdx])
		if rawEmail == "" {
			out.Skipped = append(out.Skipped, Skipped{Row: line, Reason: "no email"})
			continue
		}
		sub, err := im.ValidateFields(SubReq{Subscriber: models.Subscriber{Email: rawEmail, Name: rec[nameIdx]}})
		if err != nil {
			out.Skipped = append(out.Skipped, Skipped{Row: line, Email: rawEmail, Reason: err.Error()})
			continue
		}

		// A repeated email: the first row wins, the later row is reported.
		if _, seen := firstRow[sub.Email]; seen {
			out.DuplicateRows++
			if di, ok := dupIdx[sub.Email]; ok {
				out.Duplicates[di].Rows = append(out.Duplicates[di].Rows, line)
			} else {
				dupIdx[sub.Email] = len(out.Duplicates)
				out.Duplicates = append(out.Duplicates, Duplicate{Email: sub.Email, Rows: []int{subRows[firstRow[sub.Email]], line}})
			}
			continue
		}

		// Attribs are always a non-nil map (D3): a nil map is stored as JSON null.
		sub.Attribs = models.JSON{}
		rawLang := strings.TrimSpace(rec[langIdx])
		code, ok := models.SubscriberLangCode(rawLang)
		switch {
		case ok && code != "":
			sub.Attribs["lang"] = code
			out.Languages[code]++
		case !ok:
			// Never rejects the row (LIST-GRID-SPEC D13): kept without a language, counted.
			out.Languages["none"]++
			if i, seen := unrecIdx[rawLang]; seen {
				out.Unrecognised[i].Count++
			} else {
				unrecIdx[rawLang] = len(out.Unrecognised)
				out.Unrecognised = append(out.Unrecognised, LangCount{Value: rawLang, Count: 1})
			}
		default:
			out.Languages["none"]++
		}
		for _, a := range attribs {
			if v := strings.TrimSpace(rec[idx[a]]); v != "" {
				sub.Attribs[a] = v
			}
		}
		if sub.Name == "" {
			out.BlankNames++
		}

		firstRow[sub.Email] = len(out.Subs)
		subRows = append(subRows, line)
		out.Subs = append(out.Subs, sub)
	}

	return out, nil
}

func cellAt(rec []string, i int) string {
	if i < 0 || i >= len(rec) {
		return ""
	}
	return strings.TrimSpace(rec[i])
}

func appendOnce(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

// SheetListPreview is one selected list's counts (D8, subscribe mode).
type SheetListPreview struct {
	ID            int    `json:"id"`
	Name          string `json:"name"`
	Already       int    `json:"already"`
	WillAdd       int    `json:"will_add"`
	SkippedOptout int    `json:"skipped_optout"`
}

// SheetPreviewResult is the preview JSON (D8). The pointer counts are omitted where D8 says
// they are absent: new/existing/blocklisted for a brand-scoped caller, the blocklist counts in
// subscribe mode.
type SheetPreviewResult struct {
	ContentHash        string             `json:"content_hash"`
	Mode               string             `json:"mode"`
	Encoding           string             `json:"encoding"`
	Delimiter          string             `json:"delimiter"`
	Rows               int                `json:"rows"`
	Subscribers        int                `json:"subscribers"`
	New                *int               `json:"new,omitempty"`
	Existing           *int               `json:"existing,omitempty"`
	Blocklisted        *int               `json:"blocklisted,omitempty"`
	Languages          map[string]int     `json:"languages"`
	UnrecognisedLangs  []LangCount        `json:"unrecognised_langs"`
	BlankNames         int                `json:"blank_names"`
	WillFillName       int                `json:"will_fill_name"`
	WillFillLang       int                `json:"will_fill_lang"`
	Lists              []SheetListPreview `json:"lists,omitempty"`
	WillBlocklist      *int               `json:"will_blocklist,omitempty"`
	AlreadyBlocklisted *int               `json:"already_blocklisted,omitempty"`
	Skipped            []Skipped          `json:"skipped"`
	SkippedTotal       int                `json:"skipped_total"`
	Duplicates         []Duplicate        `json:"duplicates"`
	DuplicatesTotal    int                `json:"duplicates_total"`
	DuplicateRows      int                `json:"duplicate_rows"`
}

func intp(n int) *int { return &n }

// SheetPreview (D8) reports what a sheet import with these options would do. It only reads.
// scoped is a brand-scoped caller: no existence or blocklist counts, nothing filled.
func SheetPreview(ctx context.Context, db Querier, sh *Sheet, data []byte, opt SessionOpt, scoped bool) (*SheetPreviewResult, error) {
	res := &SheetPreviewResult{
		ContentHash:       ContentHash(data),
		Mode:              opt.Mode,
		Encoding:          sh.Encoding,
		Delimiter:         sh.Delimiter,
		Rows:              sh.Rows,
		Subscribers:       len(sh.Subs),
		Languages:         sh.Languages,
		UnrecognisedLangs: sh.Unrecognised,
		BlankNames:        sh.BlankNames,
		SkippedTotal:      len(sh.Skipped),
		DuplicatesTotal:   len(sh.Duplicates),
		DuplicateRows:     sh.DuplicateRows,
		Skipped:           sh.Skipped,
		Duplicates:        sh.Duplicates,
	}
	if len(res.Skipped) > sheetListCap {
		res.Skipped = res.Skipped[:sheetListCap]
	}
	if len(res.Duplicates) > sheetListCap {
		res.Duplicates = res.Duplicates[:sheetListCap]
	}

	emails := make([]string, 0, len(sh.Subs))
	for _, s := range sh.Subs {
		emails = append(emails, s.Email)
	}
	existing, err := existingByEmail(ctx, db, emails)
	if err != nil {
		return nil, err
	}

	var (
		nNew, nExisting, nBlocklisted, fillName, fillLang int
		ids                                               = make([]int, 0, len(existing))
	)
	for _, s := range sh.Subs {
		ex, ok := existing[s.Email]
		if !ok {
			nNew++
			continue
		}
		nExisting++
		ids = append(ids, ex.id)
		if ex.status == models.SubscriberStatusBlockListed {
			nBlocklisted++
		}
		// What the fill statement changes (D6): a non-blank file name over an empty or
		// placeholder stored name; a lang where the stored one is absent or blank.
		if s.Name != "" && s.Name != ex.name && (ex.name == "" || ex.name == PlaceholderName(s.Email)) {
			fillName++
		}
		if l, ok := s.Attribs["lang"].(string); ok && l != "" && ex.lang == "" {
			fillLang++
		}
	}

	if opt.Mode == ModeBlocklist {
		res.New, res.Existing, res.Blocklisted = intp(nNew), intp(nExisting), intp(nBlocklisted)
		res.WillBlocklist = intp(len(sh.Subs) - nBlocklisted)
		res.AlreadyBlocklisted = intp(nBlocklisted)
		return res, nil
	}

	if !scoped {
		res.New, res.Existing, res.Blocklisted = intp(nNew), intp(nExisting), intp(nBlocklisted)
		res.WillFillName, res.WillFillLang = fillName, fillLang
	}

	lists, err := sheetListCounts(ctx, db, ids, opt.ListIDs, opt.SubStatus)
	if err != nil {
		return nil, err
	}
	for i := range lists {
		lists[i].WillAdd = len(sh.Subs) - lists[i].Already - lists[i].SkippedOptout
	}
	res.Lists = lists
	return res, nil
}

// sheetListCounts reads, per selected list, how many of the file's existing people hold a row
// on it (any status) and how many the opt-out guard would refuse -- brand_optout_skips, the
// function the import statements call, under both of their conditions (never a blocklisted
// person; nobody when the status is unsubscribed).
func sheetListCounts(ctx context.Context, db Querier, subIDs, listIDs []int, status string) ([]SheetListPreview, error) {
	out := []SheetListPreview{}
	if len(listIDs) == 0 {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT id, name FROM lists WHERE id = ANY($1) ORDER BY id`, pq.Array(listIDs))
	if err != nil {
		return nil, err
	}
	pos := map[int]int{}
	for rows.Next() {
		var l SheetListPreview
		if err := rows.Scan(&l.ID, &l.Name); err != nil {
			rows.Close()
			return nil, err
		}
		pos[l.ID] = len(out)
		out = append(out, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(subIDs) == 0 {
		return out, nil
	}

	scan := func(q string, set func(l *SheetListPreview, n int)) error {
		rows, err := db.QueryContext(ctx, q, pq.Array(subIDs), pq.Array(listIDs))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, n int
			if err := rows.Scan(&id, &n); err != nil {
				return err
			}
			if i, ok := pos[id]; ok {
				set(&out[i], n)
			}
		}
		return rows.Err()
	}
	if err := scan(`SELECT list_id, COUNT(DISTINCT subscriber_id) FROM subscriber_lists
		WHERE subscriber_id = ANY($1) AND list_id = ANY($2) GROUP BY list_id`,
		func(l *SheetListPreview, n int) { l.Already = n }); err != nil {
		return nil, err
	}
	if status != models.SubscriptionStatusUnsubscribed {
		if err := scan(`SELECT k.list_id, COUNT(DISTINCT k.subscriber_id) FROM brand_optout_skips($1, $2) k
			JOIN subscribers s ON s.id = k.subscriber_id WHERE s.status <> 'blocklisted' GROUP BY k.list_id`,
			func(l *SheetListPreview, n int) { l.SkippedOptout = n }); err != nil {
			return nil, err
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
