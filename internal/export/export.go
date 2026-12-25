// Package export builds Phase 2 day-results exports (Excel .xlsx, CSV, and print-ready HTML/PDF)
// using only the Go standard library so builds stay pure-Go (CGO_ENABLED=0).
package export

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"html/template"
	"slices"
	"strings"
	"unicode"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/session"
)

// SafeFilename builds an ASCII-friendly download filename prefix from a session name and date.
func SafeFilename(name, date string) string {
	slugify := func(s string) string {
		var b strings.Builder
		for _, r := range strings.ToLower(strings.TrimSpace(s)) {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				b.WriteRune(r)
			} else if unicode.IsSpace(r) || r == '-' || r == '_' {
				if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
					b.WriteByte('-')
				}
			}
		}
		return strings.Trim(b.String(), "-")
	}
	slug := slugify(name)
	if slug == "" {
		slug = "shinpanda-session"
	}
	if cleanDate := slugify(date); cleanDate != "" {
		slug += "-" + cleanDate
	}
	return slug
}

// sanitizeCell neutralizes spreadsheet formula injection in untrusted text fields,
// including payloads prefixed with whitespace or control characters.
func sanitizeCell(s string) string {
	if s == "" {
		return ""
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r', '\n':
		return "'" + s
	}
	trimmed := strings.TrimLeft(s, " \t\r\n")
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@':
			return "'" + s
		}
	}
	return s
}

// Audience selects whether an export is intended for public posting or private organizer archiving.
type Audience string

const (
	AudiencePublic  Audience = "public"
	AudienceArchive Audience = "archive"
)

type boutExportRow struct {
	Number        int
	Code          string
	Group         string
	Stage         string
	Label         string
	Red           string
	White         string
	Outcome       string
	Winner        string
	RedScore      string
	WhiteScore    string
	Score         string
	Marks         string
	PaperVerified string
	Operator      string
	Corrections   int
	Flags         string
}

func formatMark(m core.Match, mark core.ScoreMark, notation string) string {
	if mark.Kind == core.EnchoStarted {
		return "Encho"
	}
	side := "Red"
	if mark.CompetitorID == m.WhiteID {
		side = "White"
	}
	var label string
	if mark.Kind == core.HansokuGiven {
		label = "△ hansoku"
	} else if notation == "kana" {
		switch mark.Target {
		case "men":
			label = "メ (men)"
		case "kote":
			label = "コ (kote)"
		case "do":
			label = "ド (do)"
		case "tsuki":
			label = "ツ (tsuki)"
		default:
			label = mark.Target
		}
	} else {
		switch mark.Target {
		case "men":
			label = "M (men)"
		case "kote":
			label = "K (kote)"
		case "do":
			label = "D (do)"
		case "tsuki":
			label = "T (tsuki)"
		default:
			label = mark.Target
		}
	}
	out := side + " " + label
	if mark.Torikeshi {
		out += " [torikeshi]"
	}
	return out
}

func formatOutcome(kind core.OutcomeKind, out *core.RecordedOutcome, public bool) string {
	switch kind {
	case core.OutcomePoints:
		return "Points"
	case core.OutcomeHikiwake:
		return "Hikiwake (Draw)"
	case core.OutcomeHantei:
		return "Hantei (Referee decision)"
	case core.OutcomeFusen:
		return "Fusen (Forfeit)"
	case core.OutcomeKiken:
		if public {
			return "Kiken"
		}
		if out != nil && out.Cause != "" {
			switch out.Cause {
			case core.KikenSelf:
				return "Kiken (injury)"
			case core.KikenOpponentFoul:
				return "Kiken (opponent foul)"
			case core.KikenUnclear:
				return "Kiken (unclear cause)"
			default:
				return fmt.Sprintf("Kiken (%s)", out.Cause)
			}
		}
		return "Kiken (Injury withdrawal)"
	default:
		return string(kind)
	}
}

func buildBoutRows(v session.View, audience Audience) []boutExportRow {
	public := audience == AudiencePublic
	queueByID := make(map[core.EntityID]session.QueueRow, len(v.Queue))
	for _, q := range v.Queue {
		queueByID[q.ID] = q
	}
	freeLabel := "Free matches"
	for _, a := range v.Activities {
		if strings.EqualFold(a.Group, freeLabel) {
			freeLabel = "Unscheduled bouts"
			break
		}
	}
	notation := v.MarkNotation
	if notation == "" {
		notation = "latin"
	}
	rows := make([]boutExportRow, 0, len(v.History))
	for i, b := range v.History {
		m := b.Match
		q := queueByID[m.ID]
		group := q.Group
		stage := q.Stage
		label := q.Label
		code := m.MatchCode
		if code == "" {
			code = q.MatchCode
		}
		if group == "" {
			group = freeLabel
		}
		if label == "" {
			label = fmt.Sprintf("Bout %d", i+1)
		}
		winner := "Draw"
		outcome := ""
		score := "Score unreported"
		redScore, whiteScore := "", ""
		flags := ""
		if m.Result != nil {
			outcome = formatOutcome(m.Result.Kind, m.Outcome, public)
			switch m.Result.Winner {
			case m.RedID:
				winner = b.Red
			case m.WhiteID:
				winner = b.White
			case "":
				winner = "Draw"
			}
			if !m.Result.ScoreUnreported || m.Result.Kind == core.OutcomeFusen {
				r, w := m.Score.Totals()
				if m.Result.Kind == core.OutcomeFusen || m.Result.Kind == core.OutcomeKiken {
					r, w = m.Result.RedIppon, m.Result.WhiteIppon
				}
				redScore = fmt.Sprint(r)
				whiteScore = fmt.Sprint(w)
				score = fmt.Sprintf("%d - %d", r, w)
			}
			if !public {
				flags = strings.Join(m.Result.Flags, "; ")
			}
		}
		markList := make([]string, 0, len(m.OfficialScorecard))
		for _, mk := range m.OfficialScorecard {
			markList = append(markList, formatMark(m, mk, notation))
		}
		op := ""
		corrections := 0
		paperChecked := ""
		if !public {
			op = b.Initials
			if b.LatestInitials != "" && b.LatestInitials != b.Initials {
				if op != "" {
					op = fmt.Sprintf("%s (corrected by %s)", op, b.LatestInitials)
				} else {
					op = b.LatestInitials
				}
			}
			corrections = len(m.Corrections)
			if m.Result != nil && m.ResultEvent.Valid() && m.PaperVerifiedResult == m.ResultEvent {
				paperChecked = "Checked"
				if m.PaperVerifiedBy != "" {
					paperChecked += " (" + m.PaperVerifiedBy + ")"
				}
			} else {
				paperChecked = "Unchecked"
			}
		}
		rows = append(rows, boutExportRow{
			Number:        i + 1,
			Code:          code,
			Group:         group,
			Stage:         stage,
			Label:         label,
			Red:           b.Red,
			White:         b.White,
			Outcome:       outcome,
			Winner:        winner,
			RedScore:      redScore,
			WhiteScore:    whiteScore,
			Score:         score,
			Marks:         strings.Join(markList, " | "),
			PaperVerified: paperChecked,
			Operator:      op,
			Corrections:   corrections,
			Flags:         flags,
		})
	}
	return rows
}

// CSV exports a consolidated UTF-8 (with BOM for Excel compatibility) organizer archive CSV report.
func CSV(v session.View) ([]byte, error) {
	return CSVWithAudience(v, AudienceArchive)
}

// CSVWithAudience exports a UTF-8 CSV report tailored for either public posting or organizer archiving.
func CSVWithAudience(v session.View, audience Audience) ([]byte, error) {
	public := audience == AudiencePublic
	var buf bytes.Buffer
	// UTF-8 BOM ensures Excel on Windows displays kanji/kana names properly.
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(&buf)
	writeRow := func(cells ...string) error {
		safe := make([]string, len(cells))
		for i, c := range cells {
			safe[i] = sanitizeCell(c)
		}
		return w.Write(safe)
	}

	title := "SHINPANDA DAY RESULTS SUMMARY"
	if public {
		title = "SHINPANDA PUBLIC RESULTS"
	}
	if err := writeRow(title); err != nil {
		return nil, err
	}
	for _, kv := range [][2]string{
		{"Session", v.Name},
		{"Date", v.Date},
		{"Court", v.Court},
		{"Completed Bouts", fmt.Sprintf("%d of %d", v.Completed, v.Total)},
		{"Competitors", fmt.Sprintf("%d", len(v.Roster))},
	} {
		if err := writeRow(kv[0], kv[1]); err != nil {
			return nil, err
		}
	}
	if err := writeRow(); err != nil {
		return nil, err
	}

	if len(v.Placements) > 0 {
		if err := writeRow("PLACEMENTS"); err != nil {
			return nil, err
		}
		if err := writeRow("Division", "Place", "Competitor", "Status"); err != nil {
			return nil, err
		}
		for _, p := range v.Placements {
			status := p.Pending
			if status == "" && p.Name != "" {
				status = "Confirmed"
			}
			if err := writeRow(p.Group, p.Label, p.Name, status); err != nil {
				return nil, err
			}
		}
		if err := writeRow(); err != nil {
			return nil, err
		}
	}

	if len(v.PoolStandings) > 0 {
		if err := writeRow("POOL STANDINGS"); err != nil {
			return nil, err
		}
		if err := writeRow("Division", "Pool", "Rank", "Competitor", "Played", "Wins", "Draws", "Losses", "Points", "Ippon For", "Ippon Against", "Status"); err != nil {
			return nil, err
		}
		for _, r := range v.PoolStandings {
			status := r.Status
			if status == "" {
				status = "Final"
			}
			if err := writeRow(
				r.Group, r.Pool, fmt.Sprint(r.Rank), r.Name,
				fmt.Sprint(r.Played), fmt.Sprint(r.Wins), fmt.Sprint(r.Draws), fmt.Sprint(r.Losses),
				fmt.Sprint(r.Points), fmt.Sprint(r.IpponFor), fmt.Sprint(r.IpponAgainst), status,
			); err != nil {
				return nil, err
			}
		}
		if err := writeRow(); err != nil {
			return nil, err
		}
	}

	bouts := buildBoutRows(v, audience)
	if err := writeRow("COMPLETED BOUTS"); err != nil {
		return nil, err
	}
	if public {
		if err := writeRow("#", "Code", "Division", "Stage", "Bout", "Red", "White", "Outcome", "Winner", "Red Score", "White Score", "Score", "Marks"); err != nil {
			return nil, err
		}
		for _, b := range bouts {
			if err := writeRow(
				fmt.Sprint(b.Number), b.Code, b.Group, b.Stage, b.Label,
				b.Red, b.White, b.Outcome, b.Winner, b.RedScore, b.WhiteScore, b.Score, b.Marks,
			); err != nil {
				return nil, err
			}
		}
	} else {
		if err := writeRow("#", "Code", "Division", "Stage", "Bout", "Red", "White", "Outcome", "Winner", "Red Score", "White Score", "Score", "Marks", "Paper", "Recorded By", "Edits", "Flags"); err != nil {
			return nil, err
		}
		for _, b := range bouts {
			if err := writeRow(
				fmt.Sprint(b.Number), b.Code, b.Group, b.Stage, b.Label,
				b.Red, b.White, b.Outcome, b.Winner, b.RedScore, b.WhiteScore, b.Score,
				b.Marks, b.PaperVerified, b.Operator, fmt.Sprint(b.Corrections), b.Flags,
			); err != nil {
				return nil, err
			}
		}
	}
	if err := writeRow(); err != nil {
		return nil, err
	}

	if !public {
		if err := writeRow("ROSTER"); err != nil {
			return nil, err
		}
		if err := writeRow("Name", "Display Name", "Division", "Dojo", "Status"); err != nil {
			return nil, err
		}
		for _, p := range v.Roster {
			disp := p.DisplayName
			if disp == "" {
				disp = p.Name
			}
			if err := writeRow(p.Name, disp, p.Group, p.Dojo, p.Status); err != nil {
				return nil, err
			}
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type xlsxSheet struct {
	Name string
	Rows []xlsxRow
}

type xlsxRow struct {
	Header bool
	Cells  []string
}

func uniqueSheetName(raw string, used map[string]bool) string {
	// Excel forbids : \ / ? * [ ], leading/trailing apostrophes, the reserved
	// name "History", and names longer than 31 characters.
	cleaned := strings.Map(func(r rune) rune {
		switch r {
		case ':', '\\', '/', '?', '*', '[', ']':
			return ' '
		default:
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}
	}, strings.TrimSpace(raw))
	trimExcel := func(s string) string {
		s = strings.TrimSpace(s)
		s = strings.Trim(s, "'")
		return strings.TrimSpace(s)
	}
	cleaned = trimExcel(cleaned)
	if cleaned == "" {
		cleaned = "Sheet"
	}
	runes := []rune(cleaned)
	if len(runes) > 31 {
		runes = runes[:31]
	}
	base := trimExcel(string(runes))
	if base == "" {
		base = "Sheet"
	}
	if strings.EqualFold(base, "History") {
		base = "History Division"
	}
	candidate := base
	for i := 2; used[strings.ToLower(candidate)] || strings.EqualFold(candidate, "History"); i++ {
		suffix := fmt.Sprintf(" %d", i)
		maxBase := 31 - len([]rune(suffix))
		r := []rune(base)
		if len(r) > maxBase {
			r = r[:maxBase]
		}
		candidate = trimExcel(string(r)) + suffix
	}
	used[strings.ToLower(candidate)] = true
	return candidate
}

func colRef(colIdx int) string {
	// 0-based colIdx -> A, B, ..., Z, AA, AB...
	var parts []byte
	for n := colIdx + 1; n > 0; {
		n--
		parts = append(parts, byte('A'+(n%26)))
		n /= 26
	}
	slices.Reverse(parts)
	return string(parts)
}

func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

func isPlainNonNegativeInt(s string) bool {
	if s == "" || (len(s) > 1 && s[0] == '0') {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) <= 10
}

func buildSheetXML(sheet xlsxSheet) []byte {
	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	buf.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)

	// Compute reasonable column widths.
	maxCols := 0
	for _, r := range sheet.Rows {
		if len(r.Cells) > maxCols {
			maxCols = len(r.Cells)
		}
	}
	if maxCols > 0 {
		widths := make([]int, maxCols)
		for _, r := range sheet.Rows {
			for i, c := range r.Cells {
				n := len([]rune(c)) + 3
				if n > widths[i] {
					widths[i] = n
				}
			}
		}
		buf.WriteString(`<cols>`)
		for i, w := range widths {
			if w < 10 {
				w = 10
			}
			if w > 48 {
				w = 48
			}
			fmt.Fprintf(&buf, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, i+1, i+1, w)
		}
		buf.WriteString(`</cols>`)
	}

	buf.WriteString(`<sheetData>`)
	for rowIdx, row := range sheet.Rows {
		fmt.Fprintf(&buf, `<row r="%d">`, rowIdx+1)
		for colIdx, val := range row.Cells {
			if val == "" {
				continue
			}
			style := ""
			if row.Header {
				style = ` s="1"`
			}
			if !row.Header && isPlainNonNegativeInt(val) {
				fmt.Fprintf(&buf, `<c r="%s%d" t="n"%s><v>%s</v></c>`, colRef(colIdx), rowIdx+1, style, val)
				continue
			}
			fmt.Fprintf(&buf, `<c r="%s%d" t="inlineStr"%s><is><t xml:space="preserve">%s</t></is></c>`,
				colRef(colIdx), rowIdx+1, style, xmlEscape(sanitizeCell(val)))
		}
		buf.WriteString(`</row>`)
	}
	buf.WriteString(`</sheetData></worksheet>`)
	return buf.Bytes()
}

// XLSX exports a multi-sheet OOXML Excel organizer archive workbook.
func XLSX(v session.View) ([]byte, error) {
	return XLSXWithAudience(v, AudienceArchive)
}

// XLSXWithAudience exports a multi-sheet OOXML Excel workbook tailored for either
// public posting (AudiencePublic) or private organizer archiving (AudienceArchive).
func XLSXWithAudience(v session.View, audience Audience) ([]byte, error) {
	public := audience == AudiencePublic
	bouts := buildBoutRows(v, audience)
	usedNames := map[string]bool{}
	var sheets []xlsxSheet

	// 1. Day Summary sheet.
	summaryRows := []xlsxRow{
		{Header: true, Cells: []string{"Shinpanda Day Results Summary", ""}},
		{Cells: []string{"Session", v.Name}},
		{Cells: []string{"Date", v.Date}},
		{Cells: []string{"Court", v.Court}},
		{Cells: []string{"Completed Bouts", fmt.Sprintf("%d of %d", v.Completed, v.Total)}},
		{Cells: []string{"Competitors", fmt.Sprintf("%d", len(v.Roster))}},
		{},
	}
	if len(v.Activities) > 0 {
		summaryRows = append(summaryRows, xlsxRow{Header: true, Cells: []string{"Division / Activity", "Format", "Scheduled Bouts"}})
		for _, a := range v.Activities {
			summaryRows = append(summaryRows, xlsxRow{Cells: []string{a.Group, a.Format, fmt.Sprint(a.Count)}})
		}
		summaryRows = append(summaryRows, xlsxRow{})
	}
	if len(v.Placements) > 0 {
		summaryRows = append(summaryRows, xlsxRow{Header: true, Cells: []string{"Division", "Place", "Competitor", "Status"}})
		for _, p := range v.Placements {
			status := p.Pending
			if status == "" && p.Name != "" {
				status = "Confirmed"
			}
			summaryRows = append(summaryRows, xlsxRow{Cells: []string{p.Group, p.Label, p.Name, status}})
		}
	}
	sheets = append(sheets, xlsxSheet{
		Name: uniqueSheetName("Day Summary", usedNames),
		Rows: summaryRows,
	})

	// 2. One sheet per activity/division.
	seenGroups := map[string]bool{}
	var groups []string
	for _, a := range v.Activities {
		if !seenGroups[a.Group] {
			seenGroups[a.Group] = true
			groups = append(groups, a.Group)
		}
	}
	for _, b := range bouts {
		if !seenGroups[b.Group] {
			seenGroups[b.Group] = true
			groups = append(groups, b.Group)
		}
	}
	for _, group := range groups {
		var rows []xlsxRow
		rows = append(rows, xlsxRow{Header: true, Cells: []string{group}})
		// Pool standings for this group if any.
		var groupPools []session.PoolStandingRow
		for _, ps := range v.PoolStandings {
			if ps.Group == group {
				groupPools = append(groupPools, ps)
			}
		}
		if len(groupPools) > 0 {
			rows = append(rows, xlsxRow{}, xlsxRow{Header: true, Cells: []string{"Pool", "Rank", "Competitor", "Played", "Wins", "Draws", "Losses", "Points", "Ippon For", "Ippon Against", "Status"}})
			for _, r := range groupPools {
				st := r.Status
				if st == "" {
					st = "Final"
				}
				rows = append(rows, xlsxRow{Cells: []string{
					r.Pool, fmt.Sprint(r.Rank), r.Name,
					fmt.Sprint(r.Played), fmt.Sprint(r.Wins), fmt.Sprint(r.Draws), fmt.Sprint(r.Losses),
					fmt.Sprint(r.Points), fmt.Sprint(r.IpponFor), fmt.Sprint(r.IpponAgainst), st,
				}})
			}
		}
		// Placements for this group.
		var groupPlacements []session.Placement
		for _, p := range v.Placements {
			if p.Group == group {
				groupPlacements = append(groupPlacements, p)
			}
		}
		if len(groupPlacements) > 0 {
			rows = append(rows, xlsxRow{}, xlsxRow{Header: true, Cells: []string{"Place", "Competitor", "Status"}})
			for _, p := range groupPlacements {
				st := p.Pending
				if st == "" && p.Name != "" {
					st = "Confirmed"
				}
				rows = append(rows, xlsxRow{Cells: []string{p.Label, p.Name, st}})
			}
		}
		// Bouts for this group.
		if public {
			rows = append(rows, xlsxRow{}, xlsxRow{Header: true, Cells: []string{"#", "Code", "Stage", "Bout", "Red", "White", "Outcome", "Winner", "Red Score", "White Score", "Score", "Marks"}})
			for _, b := range bouts {
				if b.Group != group {
					continue
				}
				rows = append(rows, xlsxRow{Cells: []string{
					fmt.Sprint(b.Number), b.Code, b.Stage, b.Label, b.Red, b.White, b.Outcome, b.Winner, b.RedScore, b.WhiteScore, b.Score, b.Marks,
				}})
			}
		} else {
			rows = append(rows, xlsxRow{}, xlsxRow{Header: true, Cells: []string{"#", "Code", "Stage", "Bout", "Red", "White", "Outcome", "Winner", "Red Score", "White Score", "Score", "Marks", "Paper", "Recorded By", "Flags"}})
			for _, b := range bouts {
				if b.Group != group {
					continue
				}
				rows = append(rows, xlsxRow{Cells: []string{
					fmt.Sprint(b.Number), b.Code, b.Stage, b.Label, b.Red, b.White, b.Outcome, b.Winner, b.RedScore, b.WhiteScore, b.Score, b.Marks, b.PaperVerified, b.Operator, b.Flags,
				}})
			}
		}
		sheets = append(sheets, xlsxSheet{
			Name: uniqueSheetName(group, usedNames),
			Rows: rows,
		})
	}

	// 3. All Bouts sheet.
	var allBoutRows []xlsxRow
	if public {
		allBoutRows = []xlsxRow{
			{Header: true, Cells: []string{"#", "Code", "Division", "Stage", "Bout", "Red", "White", "Outcome", "Winner", "Red Score", "White Score", "Score", "Marks"}},
		}
		for _, b := range bouts {
			allBoutRows = append(allBoutRows, xlsxRow{Cells: []string{
				fmt.Sprint(b.Number), b.Code, b.Group, b.Stage, b.Label,
				b.Red, b.White, b.Outcome, b.Winner, b.RedScore, b.WhiteScore, b.Score, b.Marks,
			}})
		}
	} else {
		allBoutRows = []xlsxRow{
			{Header: true, Cells: []string{"#", "Code", "Division", "Stage", "Bout", "Red", "White", "Outcome", "Winner", "Red Score", "White Score", "Score", "Marks", "Paper", "Recorded By", "Edits", "Flags"}},
		}
		for _, b := range bouts {
			allBoutRows = append(allBoutRows, xlsxRow{Cells: []string{
				fmt.Sprint(b.Number), b.Code, b.Group, b.Stage, b.Label,
				b.Red, b.White, b.Outcome, b.Winner, b.RedScore, b.WhiteScore, b.Score,
				b.Marks, b.PaperVerified, b.Operator, fmt.Sprint(b.Corrections), b.Flags,
			}})
		}
	}
	sheets = append(sheets, xlsxSheet{
		Name: uniqueSheetName("All Bouts", usedNames),
		Rows: allBoutRows,
	})

	// 4. Roster sheet (organizer archive only).
	if !public {
		rosterRows := []xlsxRow{
			{Header: true, Cells: []string{"Name", "Display Name", "Division", "Dojo", "Status"}},
		}
		for _, p := range v.Roster {
			disp := p.DisplayName
			if disp == "" {
				disp = p.Name
			}
			rosterRows = append(rosterRows, xlsxRow{Cells: []string{p.Name, disp, p.Group, p.Dojo, p.Status}})
		}
		sheets = append(sheets, xlsxSheet{
			Name: uniqueSheetName("Roster", usedNames),
			Rows: rosterRows,
		})
	}

	return packageXLSXSheets(sheets)
}

func packageXLSXSheets(sheets []xlsxSheet) ([]byte, error) {
	// Package sheets into a valid OOXML ZIP archive.
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	addFile := func(name string, data []byte) error {
		f, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return err
	}

	var ctOverrides strings.Builder
	var wbSheets strings.Builder
	var wbRels strings.Builder
	for i, sh := range sheets {
		idx := i + 1
		fmt.Fprintf(&ctOverrides, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, idx)
		fmt.Fprintf(&wbSheets, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, xmlEscape(sh.Name), idx, idx)
		fmt.Fprintf(&wbRels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, idx, idx)
		if err := addFile(fmt.Sprintf("xl/worksheets/sheet%d.xml", idx), buildSheetXML(sh)); err != nil {
			return nil, err
		}
	}
	styleRelID := len(sheets) + 1
	fmt.Fprintf(&wbRels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`, styleRelID)

	contentTypes := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>` +
		`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
		`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>` +
		ctOverrides.String() + `</Types>`
	if err := addFile("[Content_Types].xml", []byte(contentTypes)); err != nil {
		return nil, err
	}

	rootRels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>` +
		`</Relationships>`
	if err := addFile("_rels/.rels", []byte(rootRels)); err != nil {
		return nil, err
	}

	workbook := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
		`<sheets>` + wbSheets.String() + `</sheets></workbook>`
	if err := addFile("xl/workbook.xml", []byte(workbook)); err != nil {
		return nil, err
	}

	workbookRels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		wbRels.String() + `</Relationships>`
	if err := addFile("xl/_rels/workbook.xml.rels", []byte(workbookRels)); err != nil {
		return nil, err
	}

	styles := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
		`<fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts>` +
		`<fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFE1E9DC"/><bgColor indexed="64"/></patternFill></fill></fills>` +
		`<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>` +
		`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
		`<cellXfs count="2"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="1" fillId="2" borderId="0" xfId="0" applyFont="1" applyFill="1"/></cellXfs>` +
		`</styleSheet>`
	if err := addFile("xl/styles.xml", []byte(styles)); err != nil {
		return nil, err
	}

	if err := zw.Close(); err != nil {
		return nil, err
	}
	return zipBuf.Bytes(), nil
}

var printTmpl = template.Must(template.New("print").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Name}} · Day Results</title>
<style>
  :root { color-scheme: light; font-family: system-ui, -apple-system, sans-serif; color: #192b28; }
  body { max-width: 960px; margin: 0 auto; padding: 1.5rem; background: #fff; line-height: 1.45; }
  header { display: flex; justify-content: space-between; align-items: flex-start; gap: 1rem; border-bottom: 2px solid #285449; padding-bottom: 0.75rem; margin-bottom: 1.25rem; }
  h1 { font: 700 1.85rem Georgia, serif; margin: 0 0 0.25rem; }
  h2 { font: 600 1.25rem Georgia, serif; margin: 1.5rem 0 0.5rem; border-bottom: 1px solid #d5d9d3; padding-bottom: 0.25rem; }
  .meta { color: #4a5a54; font-size: 0.92rem; margin: 0; }
  .actions { display: flex; gap: 0.5rem; }
  .actions button, .actions a { font: 600 0.9rem system-ui, sans-serif; padding: 0.5rem 0.9rem; border-radius: 5px; border: 1px solid #285449; background: #285449; color: #fff; text-decoration: none; cursor: pointer; }
  .actions a.secondary { background: #fff; color: #285449; }
  table { width: 100%; border-collapse: collapse; margin: 0.5rem 0 1rem; font-size: 0.88rem; }
  th, td { text-align: left; padding: 0.42rem 0.55rem; border-bottom: 1px solid #dfe3dc; vertical-align: top; }
  th { background: #eef3eb; font-weight: 700; }
  .num { font-variant-numeric: tabular-nums; white-space: nowrap; }
  .flag { color: #8c3518; font-weight: 600; }
  .empty { color: #5c6a64; font-style: italic; }
  @media print {
    body { max-width: none; padding: 0; }
    .actions { display: none; }
    h2 { break-after: avoid; }
    tr { break-inside: avoid; }
    section { break-inside: avoid-page; }
  }
</style>
</head>
<body>
<header>
  <div>
    <h1>{{.Name}}</h1>
    <p class="meta">{{.Date}} · {{.Court}} · {{.Completed}} of {{.Total}} bouts complete · {{len .Roster}} competitors</p>
  </div>
  <div class="actions">
    <button type="button" id="print-btn">Print / Save as PDF</button>
    <a class="secondary" href="/#session={{.ID}}">Back to session</a>
  </div>
</header>

<section>
  <h2>Placements &amp; Awards</h2>
  {{if .Placements}}
  <table>
    <thead><tr><th>Division</th><th>Place</th><th>Competitor</th><th>Status</th></tr></thead>
    <tbody>
    {{range .Placements}}
      <tr>
        <td>{{.Group}}</td>
        <td>{{.Label}}</td>
        <td><strong>{{if .Name}}{{.Name}}{{else}}—{{end}}</strong></td>
        <td>{{if .Pending}}{{.Pending}}{{else if .Name}}Confirmed{{else}}Awaiting result{{end}}</td>
      </tr>
    {{end}}
    </tbody>
  </table>
  {{else}}
  <p class="empty">No division placements recorded yet.</p>
  {{end}}
</section>

{{if .PoolStandings}}
<section>
  <h2>Pool Standings</h2>
  <table>
    <thead><tr><th>Division</th><th>Pool</th><th class="num">Rank</th><th>Competitor</th><th class="num">P</th><th class="num">W</th><th class="num">D</th><th class="num">L</th><th class="num">Pts</th><th class="num">Ippon +</th><th class="num">Ippon −</th><th>Status</th></tr></thead>
    <tbody>
    {{range .PoolStandings}}
      <tr>
        <td>{{.Group}}</td>
        <td>{{.Pool}}</td>
        <td class="num">{{.Rank}}</td>
        <td><strong>{{.Name}}</strong></td>
        <td class="num">{{.Played}}</td>
        <td class="num">{{.Wins}}</td>
        <td class="num">{{.Draws}}</td>
        <td class="num">{{.Losses}}</td>
        <td class="num">{{.Points}}</td>
        <td class="num">{{.IpponFor}}</td>
        <td class="num">{{.IpponAgainst}}</td>
        <td>{{if .Status}}{{.Status}}{{else}}Final{{end}}</td>
      </tr>
    {{end}}
    </tbody>
  </table>
</section>
{{end}}

<section>
  <h2>Completed Bouts</h2>
  {{if .Bouts}}
  <table>
    <thead><tr><th class="num">Code</th><th>Division</th><th>Bout</th><th>Red</th><th>White</th><th>Result</th><th class="num">Score</th><th>Marks</th>{{if not .Public}}<th>Paper</th><th>Recorded By</th>{{end}}</tr></thead>
    <tbody>
    {{range .Bouts}}
      <tr>
        <td class="num"><strong>{{if .Code}}{{.Code}}{{else}}#{{.Number}}{{end}}</strong></td>
        <td>{{.Group}}</td>
        <td>{{.Label}}</td>
        <td>{{.Red}}</td>
        <td>{{.White}}</td>
        <td><strong>{{.Winner}}</strong>{{if .Outcome}} <small>({{.Outcome}})</small>{{end}}{{if and (not $.Public) .Flags}}<div class="flag">{{.Flags}}</div>{{end}}</td>
        <td class="num">{{.Score}}</td>
        <td>{{.Marks}}</td>
        {{if not $.Public}}<td>{{.PaperVerified}}</td><td>{{.Operator}}</td>{{end}}
      </tr>
    {{end}}
    </tbody>
  </table>
  {{else}}
  <p class="empty">No completed bouts yet.</p>
  {{end}}
</section>

{{if not .Public}}
<section>
  <h2>Roster</h2>
  {{if .Roster}}
  <table>
    <thead><tr><th>Competitor</th><th>Division</th><th>Dojo</th><th>Status</th></tr></thead>
    <tbody>
    {{range .Roster}}
      <tr>
        <td>{{if .DisplayName}}{{.DisplayName}}{{else}}{{.Name}}{{end}}</td>
        <td>{{.Group}}</td>
        <td>{{.Dojo}}</td>
        <td>{{.Status}}</td>
      </tr>
    {{end}}
    </tbody>
  </table>
  {{else}}
  <p class="empty">No registered competitors.</p>
  {{end}}
</section>
{{end}}
<script src="/print.js"></script>
</body>
</html>`))

// PrintHTML renders an organizer-archive print-ready HTML day-results sheet.
func PrintHTML(v session.View) ([]byte, error) {
	return PrintHTMLWithAudience(v, AudienceArchive)
}

// PrintHTMLWithAudience renders a print-ready HTML results sheet for either public posting or organizer archive.
func PrintHTMLWithAudience(v session.View, audience Audience) ([]byte, error) {
	data := struct {
		session.View
		Public bool
		Bouts  []boutExportRow
	}{
		View:   v,
		Public: audience == AudiencePublic,
		Bouts:  buildBoutRows(v, audience),
	}
	var buf bytes.Buffer
	if err := printTmpl.Execute(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
