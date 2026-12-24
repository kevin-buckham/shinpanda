package export

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/session"
)

func buildSampleSession(t *testing.T) session.View {
	t.Helper()
	s, err := session.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	v, err := s.Create("exp-1", "UVic Club Day / Fall")
	if err != nil {
		t.Fatal(err)
	}
	// Include a formula-like competitor name and an HTML-like dojo name to verify sanitization/escaping.
	if _, err := s.Prepare(v.ID, "register", "reg-j", "", session.PreparationCommand{
		Group: "Juniors",
		Dojo:  "<b>UVIC</b>",
		Names: []string{"=CMD('calc')", "Mira Sato", "Tavi Park"},
	}); err != nil {
		t.Fatal(err)
	}
	v, err = s.Prepare(v.ID, "prepare", "draw-j", "", session.PreparationCommand{
		Group:  "Juniors",
		Format: "round-robin",
	})
	if err != nil {
		t.Fatal(err)
	}
	q := v.Queue[0]
	if _, err := s.StartScheduledWithOptions(v.ID, "start-1", string(q.ID), string(q.RedID), string(q.WhiteID), false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Mark(v.ID, "m1", string(q.ID), "red", "men", "Kevin Buckham"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Mark(v.ID, "m2", string(q.ID), "white", "kote", "Kevin Buckham"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Mark(v.ID, "m3", string(q.ID), "red", "do", "Kevin Buckham"); err != nil {
		t.Fatal(err)
	}
	v, err = s.Confirm(v.ID, "end-1", string(q.ID), "red", "Kevin Buckham")
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCSVExport(t *testing.T) {
	v := buildSampleSession(t)
	raw, err := CSV(v)
	if err != nil {
		t.Fatalf("CSV failed: %v", err)
	}
	if !bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("expected UTF-8 BOM at start of CSV")
	}
	r := csv.NewReader(bytes.NewReader(raw[3:]))
	r.FieldsPerRecord = -1
	records, err := r.ReadAll()
	if err != nil {
		t.Fatalf("CSV parse failed: %v", err)
	}
	joined := string(raw)
	if !strings.Contains(joined, "Kevin Buckham") {
		t.Fatal("expected full volunteer name in CSV")
	}
	if !strings.Contains(joined, "'=CMD('calc')") {
		t.Fatalf("expected formula-injection neutralization in CSV, got:\n%s", joined)
	}
	if !strings.Contains(joined, "POOL STANDINGS") || !strings.Contains(joined, "COMPLETED BOUTS") || !strings.Contains(joined, "ROSTER") {
		t.Fatalf("missing sections in CSV (%d rows)", len(records))
	}
}

func TestXLSXExportStructureAndXMLValidity(t *testing.T) {
	v := buildSampleSession(t)
	raw, err := XLSX(v)
	if err != nil {
		t.Fatalf("XLSX failed: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("invalid zip archive: %v", err)
	}
	files := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		if _, err := b.ReadFrom(rc); err != nil {
			_ = rc.Close()
			t.Fatal(err)
		}
		_ = rc.Close()
		files[f.Name] = b.Bytes()

		// Every XML/rels part must be well-formed XML.
		dec := xml.NewDecoder(bytes.NewReader(b.Bytes()))
		for {
			if _, err := dec.Token(); err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				t.Fatalf("invalid XML in %s: %v", f.Name, err)
			}
		}
	}
	for _, want := range []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/styles.xml", "xl/worksheets/sheet1.xml", "xl/worksheets/sheet2.xml", "xl/worksheets/sheet3.xml", "xl/worksheets/sheet4.xml"} {
		if _, ok := files[want]; !ok {
			t.Fatalf("missing required XLSX part %s", want)
		}
	}
	wb := string(files["xl/workbook.xml"])
	for _, sheetName := range []string{"Day Summary", "Juniors", "All Bouts", "Roster"} {
		if !strings.Contains(wb, sheetName) {
			t.Fatalf("workbook missing sheet %q: %s", sheetName, wb)
		}
	}
	allBouts := string(files["xl/worksheets/sheet3.xml"])
	if !strings.Contains(allBouts, "Kevin Buckham") {
		t.Fatal("All Bouts sheet missing volunteer attribution")
	}
	rosterSheet := string(files["xl/worksheets/sheet4.xml"])
	if strings.Contains(rosterSheet, `>=CMD(`) || !strings.Contains(rosterSheet, `&#39;=CMD(`) {
		t.Fatalf("expected formula cell neutralized in Roster sheet XML: %s", rosterSheet)
	}
}

func TestPrintHTMLExportEscapesHTMLAndIncludesSummary(t *testing.T) {
	v := buildSampleSession(t)
	raw, err := PrintHTML(v)
	if err != nil {
		t.Fatalf("PrintHTML failed: %v", err)
	}
	html := string(raw)
	if strings.Contains(html, "<b>UVIC</b>") {
		t.Fatal("unescaped HTML found in PrintHTML output")
	}
	if !strings.Contains(html, "&lt;b&gt;UVIC&lt;/b&gt;") {
		t.Fatal("expected HTML-escaped dojo name in PrintHTML output")
	}
	if !strings.Contains(html, "Kevin Buckham") || !strings.Contains(html, "Pool Standings") || !strings.Contains(html, "/print.js") {
		t.Fatal("missing expected sections or print script in PrintHTML output")
	}
}

func TestSafeFilenameAndUniqueSheetName(t *testing.T) {
	if got := SafeFilename("UVic Club Day / Fall!", "2026-12-15"); got != "uvic-club-day-fall-2026-12-15" {
		t.Fatalf("SafeFilename = %q", got)
	}
	if got := SafeFilename("Club", `"bad\r\n;date"`); strings.ContainsAny(got, "\"\r\n;") {
		t.Fatalf("SafeFilename did not sanitize date: %q", got)
	}
	for _, tricky := range []string{" =CMD('x')", "\n=SUM(A1)", "\t+1+1", "  -2+3", " @SUM(A1)"} {
		if !strings.HasPrefix(sanitizeCell(tricky), "'") {
			t.Fatalf("sanitizeCell(%q) did not neutralize formula: %q", tricky, sanitizeCell(tricky))
		}
	}
	used := map[string]bool{}
	s1 := uniqueSheetName("Adults: A/B [very long division name exceeding 31 chars]", used)
	s2 := uniqueSheetName("Adults: A/B [very long division name exceeding 31 chars]", used)
	if len([]rune(s1)) > 31 || len([]rune(s2)) > 31 || s1 == s2 {
		t.Fatalf("invalid unique sheet names: %q, %q", s1, s2)
	}
	if strings.ContainsAny(s1, `:/\?*[]`) {
		t.Fatalf("illegal Excel character remained in %q", s1)
	}
	// Apostrophe sitting right at rune 31 must be stripped after truncation.
	trickyQuote := uniqueSheetName("123456789012345678901234567890'extra", used)
	if strings.HasSuffix(trickyQuote, "'") || strings.HasPrefix(trickyQuote, "'") {
		t.Fatalf("sheet name has leading/trailing apostrophe: %q", trickyQuote)
	}
	hist := uniqueSheetName("History", used)
	if strings.EqualFold(hist, "History") {
		t.Fatalf("reserved Excel sheet name History was not renamed: %q", hist)
	}
}

func TestPublicExportsStripPrivateDataAndBlankSheetsIncludeCodes(t *testing.T) {
	v := buildSampleSession(t)
	csvPub, err := CSVWithAudience(v, AudiencePublic)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(csvPub), "Kevin Buckham") || strings.Contains(string(csvPub), "ROSTER") {
		t.Fatalf("public CSV leaked private data: %s", string(csvPub))
	}
	if !strings.Contains(string(csvPub), "J-1") {
		t.Fatalf("public CSV missing permanent match code J-1: %s", string(csvPub))
	}
	printPub, err := PrintHTMLWithAudience(v, AudiencePublic)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(printPub), "Kevin Buckham") || strings.Contains(string(printPub), "Recorded By") {
		t.Fatalf("public PrintHTML leaked private volunteer info")
	}
	sheets, err := BlankSheetsHTML(v)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sheets), "J-1") || !strings.Contains(string(sheets), "/print.js") || strings.Contains(string(sheets), "<b>UVIC</b>") {
		t.Fatalf("blank court sheets missing expected codes or escaping")
	}
}
