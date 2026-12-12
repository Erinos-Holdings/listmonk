package subimporter

// Fork (integrations listmonk/IMPORT-SHEET-SPEC) -- the pure half of the sheet import: I1 to I6.
// Every fixture is synthetic (example.test addresses).

import (
	"bytes"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/knadh/listmonk/models"
	"golang.org/x/text/encoding/charmap"
)

// I1 -- an unknown, reserved, attributes or repeated header refuses the file with nothing parsed;
// the error names the header and the accepted set.
func TestSheetHeaderRefusals(t *testing.T) {
	im := testImporter(t)
	accepted := strings.Join(SheetHeaders(), ", ")
	for _, c := range []struct {
		name, hdr, names string
		check            func(*SheetHeaderError) bool
	}{
		{"unknown", "email,name,lang,phone", "phone", func(e *SheetHeaderError) bool { return reflect.DeepEqual(e.Unknown, []string{"phone"}) }},
		{"reserved", "email,name,lang,Shop_Links", "shop_links", func(e *SheetHeaderError) bool { return reflect.DeepEqual(e.Reserved, []string{"shop_links"}) }},
		{"retired loyalty key", "email,name,lang,loyalty_rewards_creator_site_url", "loyalty_rewards_creator_site_url", func(e *SheetHeaderError) bool { return len(e.Reserved) == 1 }},
		{"attributes", "email,name,attributes,lang", "attributes", func(e *SheetHeaderError) bool { return e.Attributes && len(e.Unknown) == 0 }},
		{"repeated", "email,name,lang,EMAIL", "email", func(e *SheetHeaderError) bool { return reflect.DeepEqual(e.Repeated, []string{"email"}) }},
		{"blank header", "email,name,lang,,", "empty column", func(e *SheetHeaderError) bool {
			return e.Blank && len(e.Unknown) == 0 && len(e.Repeated) == 0
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			sh, err := ParseSheet(im, []byte(c.hdr+"\nok@example.test,Ok,fr,x\n"))
			if sh != nil {
				t.Fatalf("a refused header parsed rows: %+v", sh)
			}
			var he *SheetHeaderError
			if !errors.As(err, &he) {
				t.Fatalf("want *SheetHeaderError, got %T %v", err, err)
			}
			if !c.check(he) {
				t.Fatalf("header error fields: %+v", he)
			}
			msg := err.Error()
			if !strings.Contains(msg, c.names) || !strings.Contains(msg, accepted) {
				t.Fatalf("error must name %q and the accepted set %q: %s", c.names, accepted, msg)
			}
			if !reflect.DeepEqual(he.Accepted, SheetHeaders()) {
				t.Fatalf("accepted %v want %v", he.Accepted, SheetHeaders())
			}
		})
	}
	// Normalisation: a BOM, spaces and case are not a refusal.
	sh, err := ParseSheet(im, append([]byte{0xEF, 0xBB, 0xBF}, []byte(" Email ,NAME, Lang\nok@example.test,Ok,fr\n")...))
	if err != nil || len(sh.Subs) != 1 {
		t.Fatalf("normalised headers: %v %+v", err, sh)
	}
}

// I2 -- a file missing email, name or lang is refused.
func TestSheetRequiredHeaders(t *testing.T) {
	im := testImporter(t)
	for missing, hdr := range map[string]string{"email": "name,lang", "name": "email,lang", "lang": "email,name", "email, name, lang": "x"} {
		_, err := ParseSheet(im, []byte(hdr+"\nok@example.test,Ok\n"))
		var he *SheetHeaderError
		if !errors.As(err, &he) {
			t.Fatalf("%s: want *SheetHeaderError, got %v", hdr, err)
		}
		if strings.Join(he.Missing, ", ") != missing {
			t.Fatalf("%s: missing %v want %s", hdr, he.Missing, missing)
		}
	}
	if _, err := ParseSheet(im, []byte("")); err == nil {
		t.Fatal("an empty file must be refused")
	}
}

// I3 -- the template's header line is exactly the parser's accepted set, in order; no data row;
// a BOM first; the template plus one row parses.
func TestSheetTemplateAgreesWithParser(t *testing.T) {
	tpl := SheetTemplate()
	if !bytes.HasPrefix(tpl, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatalf("template must start with a UTF-8 BOM: %q", tpl)
	}
	lines := strings.Split(strings.TrimRight(string(tpl[3:]), "\r\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("template must be one line, got %q", lines)
	}
	if got, want := strings.TrimSpace(lines[0]), strings.Join(SheetHeaders(), ","); got != want {
		t.Fatalf("template header %q want %q", got, want)
	}
	if want := "email,name,lang"; strings.Join(SheetHeaders()[:3], ",") != want {
		t.Fatalf("headers must start %s", want)
	}
	row := "a@example.test,Ann,fr"
	for range SheetAttribs {
		row += ",v"
	}
	sh, err := ParseSheet(testImporter(t), append(append([]byte(nil), tpl...), []byte(row+"\r\n")...))
	if err != nil || len(sh.Subs) != 1 || sh.Rows != 1 {
		t.Fatalf("template + one row: %v %+v", err, sh)
	}
	if sh.Encoding != EncodingUTF8 {
		t.Fatalf("template encoding %s", sh.Encoding)
	}
}

// I4 -- the rosters: SheetAttribs are lower-case identifiers, unique, disjoint from the reserved
// keys and the core headers; ReservedAttribs is the literal nine-key pin.
func TestSheetRosters(t *testing.T) {
	if err := validateSheetRoster(SheetAttribs); err != nil {
		t.Fatalf("SheetAttribs: %v", err)
	}
	for _, bad := range [][]string{{"Store"}, {"store", "store"}, {"shop_links"}, {"lang"}, {"email"}, {"attributes"}, {"my field"}, {""}} {
		if err := validateSheetRoster(bad); err == nil {
			t.Errorf("roster %q must be refused", bad)
		}
	}
	if err := validateSheetRoster([]string{"store", "city_2"}); err != nil {
		t.Errorf("a good roster: %v", err)
	}
	want := []string{"confirms", "creator", "loyalty_rewards_creator_site_url", "open_seed", "shop_links",
		"signups", "suppressed", "suppressed_reversed", "verification"}
	got := append([]string(nil), ReservedAttribs...)
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ReservedAttribs %v want exactly %v (removing one is the deliberate act)", got, want)
	}
}

// I5 -- a parsed row's Attribs are a non-nil map holding only a valid lang code and roster keys
// with non-blank string values (run with a test roster).
func TestSheetRowAttribs(t *testing.T) {
	roster := []string{"store", "city"}
	data := "email,name,lang,store,city\n" +
		"a@example.test,A,,,\n" + // nothing to store: {}
		"b@example.test,B,FR-ca, Main St ,\n" +
		"c@example.test,C,klingon,,  \n" +
		"d@example.test,D,de,s,c\n"
	sh, err := parseSheet(testImporter(t), []byte(data), roster)
	if err != nil {
		t.Fatal(err)
	}
	if len(sh.Subs) != 4 {
		t.Fatalf("subs %d", len(sh.Subs))
	}
	allowed := map[string]bool{"lang": true, "store": true, "city": true}
	for _, s := range sh.Subs {
		if s.Attribs == nil {
			t.Fatalf("%s: Attribs is nil (would be stored as JSON null)", s.Email)
		}
		for k, v := range s.Attribs {
			str, ok := v.(string)
			if !allowed[k] || !ok || strings.TrimSpace(str) == "" || str != strings.TrimSpace(str) {
				t.Fatalf("%s: attribute %q=%v not allowed", s.Email, k, v)
			}
			if k == "lang" && !models.IsCampaignLang(str) {
				t.Fatalf("%s: lang %q is not a code", s.Email, str)
			}
		}
	}
	if len(sh.Subs[0].Attribs) != 0 {
		t.Fatalf("a: %v want {}", sh.Subs[0].Attribs)
	}
	if got := sh.Subs[1].Attribs; got["lang"] != "fr" || got["store"] != "Main St" || len(got) != 2 {
		t.Fatalf("b: %v", got)
	}
	if got := sh.Subs[2].Attribs; len(got) != 0 {
		t.Fatalf("c: %v", got)
	}
	if got := sh.Subs[3].Attribs; len(got) != 3 {
		t.Fatalf("d: %v", got)
	}
	// The shipped roster: only lang ever.
	sh, err = ParseSheet(testImporter(t), []byte("email,name,lang\na@example.test,A,\nb@example.test,B,it\n"))
	if err != nil {
		t.Fatal(err)
	}
	if sh.Subs[0].Attribs == nil || len(sh.Subs[0].Attribs) != 0 || len(sh.Subs[1].Attribs) != 1 {
		t.Fatalf("shipped roster attribs: %v %v", sh.Subs[0].Attribs, sh.Subs[1].Attribs)
	}
}

// I6 -- the row rules, the rows identity, delimiter and encoding detection.
func TestSheetRowRules(t *testing.T) {
	im := testImporter(t)
	data := "email,name,lang\n" +
		"ann@example.test, Ann Lee ,fr\n" + // 2
		"bob@example.test,,\n" + // 3 blank name and lang kept
		"cy@example.test,Cy,klingon\n" + // 4 unrecognised lang kept, counted
		"not-an-email,Bad,en\n" + // 5 skipped
		",NoEmail,en\n" + // 6 skipped
		"ANN@example.test,Ann Two,de\n" + // 7 duplicate of 2
		"short@example.test,Short\n" + // 8 short row skipped
		"long@example.test,Long,en,extra\n" + // 9 long row skipped
		",,\n" + // 10 blank line: ignored, not counted
		"dwayne@example.test,Dwayne \"The Rock\" Johnson,en\n" + // 11 bare quote kept
		"dee@example.test,Dee,KLINGON\n" + // 12 second unrecognised value
		"\n" +
		"ann@example.test,Ann Three,\n" + // 14 second duplicate of 2
		"eve@example.test,Eve,EN-gb\n" // 15
	sh, err := ParseSheet(im, []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if sh.Delimiter != DelimComma || sh.Encoding != EncodingUTF8 {
		t.Fatalf("delimiter %s encoding %s", sh.Delimiter, sh.Encoding)
	}
	byEmail := map[string]SubReq{}
	for _, s := range sh.Subs {
		byEmail[s.Email] = s
	}
	if len(sh.Subs) != 6 {
		t.Fatalf("subs %d want 6: %+v", len(sh.Subs), sh.Subs)
	}
	if s := byEmail["ann@example.test"]; s.Name != "Ann Lee" || s.Attribs["lang"] != "fr" {
		t.Fatalf("first row must win and be trimmed: %+v", s)
	}
	if s := byEmail["bob@example.test"]; s.Name != "" || len(s.Attribs) != 0 {
		t.Fatalf("blank name and lang kept: %+v", s)
	}
	if s, ok := byEmail["cy@example.test"]; !ok || len(s.Attribs) != 0 {
		t.Fatalf("unrecognised lang keeps the row without a language: %+v", s)
	}
	if s := byEmail["dwayne@example.test"]; s.Name != `Dwayne "The Rock" Johnson` {
		t.Fatalf("bare quote: %q", s.Name)
	}
	if s := byEmail["eve@example.test"]; s.Attribs["lang"] != "en" {
		t.Fatalf("EN-gb -> en: %+v", s)
	}
	if len(sh.Unrecognised) != 2 || sh.Unrecognised[0] != (LangCount{"klingon", 1}) || sh.Unrecognised[1] != (LangCount{"KLINGON", 1}) {
		t.Fatalf("unrecognised %+v", sh.Unrecognised)
	}
	if sh.Languages["fr"] != 1 || sh.Languages["en"] != 2 || sh.Languages["none"] != 3 {
		t.Fatalf("languages %v", sh.Languages)
	}
	if sh.BlankNames != 1 {
		t.Fatalf("blank names %d", sh.BlankNames)
	}
	rows := map[int]string{}
	for _, s := range sh.Skipped {
		rows[s.Row] = s.Email + "|" + s.Reason
	}
	for _, r := range []int{5, 6, 8, 9} {
		if _, ok := rows[r]; !ok {
			t.Fatalf("row %d must be skipped with its number: %+v", r, sh.Skipped)
		}
	}
	if len(sh.Skipped) != 4 || !strings.HasPrefix(rows[5], "not-an-email|") {
		t.Fatalf("skipped %+v", sh.Skipped)
	}
	if len(sh.Duplicates) != 1 || sh.Duplicates[0].Email != "ann@example.test" || !reflect.DeepEqual(sh.Duplicates[0].Rows, []int{2, 7, 14}) {
		t.Fatalf("duplicates %+v", sh.Duplicates)
	}
	if sh.DuplicateRows != 2 {
		t.Fatalf("duplicate rows %d", sh.DuplicateRows)
	}
	if sh.Rows != 12 || sh.Rows != len(sh.Subs)+len(sh.Skipped)+sh.DuplicateRows {
		t.Fatalf("rows %d != subs %d + skipped %d + duplicates %d", sh.Rows, len(sh.Subs), len(sh.Skipped), sh.DuplicateRows)
	}

	// Delimiter detection: semicolon and tab; comma on a tie.
	for want, file := range map[string]string{
		DelimSemicolon: "email;name;lang\na@example.test;Ann, Lee;fr\n",
		DelimTab:       "email\tname\tlang\na@example.test\tAnn; Lee\tfr\n",
	} {
		sh, err := ParseSheet(im, []byte(file))
		if err != nil || sh.Delimiter != want || len(sh.Subs) != 1 {
			t.Fatalf("%s: %v %+v", want, err, sh)
		}
	}
	if d, name := sheetDelimiter("a;b,c\tx"); d != ',' || name != DelimComma {
		t.Fatalf("tie must pick comma: %q %s", d, name)
	}

	// Encoding: Windows-1252 bytes are decoded and reported.
	b, err := charmap.Windows1252.NewEncoder().Bytes([]byte("email,name,lang\nm@example.test,Mariné,fr\n"))
	if err != nil {
		t.Fatal(err)
	}
	sh, err = ParseSheet(im, b)
	if err != nil || sh.Encoding != EncodingWindows1252 || sh.Subs[0].Name != "Mariné" {
		t.Fatalf("1252: %v %+v", err, sh)
	}
}
