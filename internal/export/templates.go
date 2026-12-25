package export

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kevin-buckham/shinpanda/internal/session"
)

// TemplateColumn maps one canonical bout field to an organizer-chosen header.
type TemplateColumn struct {
	Field  string `json:"field"`
	Header string `json:"header"`
}

// ExportTemplate defines a reusable column layout for CSV and XLSX exports (D17).
type ExportTemplate struct {
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	BuiltIn bool             `json:"builtIn,omitempty"`
	Columns []TemplateColumn `json:"columns"`
}

// AllowedTemplateFields lists every valid field key, marking which fields are
// private (omitted automatically on Public exports even if selected in a template).
var AllowedTemplateFields = map[string]bool{
	"number":         false,
	"code":           false,
	"group":          false,
	"stage":          false,
	"label":          false,
	"red":            false,
	"white":          false,
	"red_score":      false,
	"white_score":    false,
	"score":          false,
	"winner":         false,
	"outcome":        false,
	"marks":          false,
	"paper_verified": true, // private
	"operator":       true, // private
	"corrections":    true, // private
	"flags":          true, // private
}

// BuiltInTemplates returns the standard Phase 5 export presets.
func BuiltInTemplates() []ExportTemplate {
	return []ExportTemplate{
		{
			ID:      "standard",
			Name:    "Shinpanda Standard",
			BuiltIn: true,
			Columns: []TemplateColumn{
				{Field: "number", Header: "#"},
				{Field: "code", Header: "Code"},
				{Field: "group", Header: "Division"},
				{Field: "stage", Header: "Stage"},
				{Field: "label", Header: "Bout"},
				{Field: "red", Header: "Red"},
				{Field: "white", Header: "White"},
				{Field: "red_score", Header: "Red Score"},
				{Field: "white_score", Header: "White Score"},
				{Field: "score", Header: "Score"},
				{Field: "winner", Header: "Winner"},
				{Field: "outcome", Header: "Method"},
				{Field: "marks", Header: "Marks"},
				{Field: "paper_verified", Header: "Paper Check"},
				{Field: "operator", Header: "Recorder"},
				{Field: "corrections", Header: "Corrections"},
				{Field: "flags", Header: "Flags"},
			},
		},
		{
			ID:      "compact",
			Name:    "Compact Results",
			BuiltIn: true,
			Columns: []TemplateColumn{
				{Field: "code", Header: "Match"},
				{Field: "group", Header: "Division"},
				{Field: "label", Header: "Round"},
				{Field: "red", Header: "Red (Aka)"},
				{Field: "white", Header: "White (Shiro)"},
				{Field: "score", Header: "Score"},
				{Field: "winner", Header: "Winner"},
				{Field: "outcome", Header: "Decision"},
			},
		},
		{
			ID:      "federation",
			Name:    "Federation / Regional Summary",
			BuiltIn: true,
			Columns: []TemplateColumn{
				{Field: "group", Header: "Division"},
				{Field: "stage", Header: "Pool / Bracket"},
				{Field: "code", Header: "Match ID"},
				{Field: "red", Header: "Red Competitor"},
				{Field: "white", Header: "White Competitor"},
				{Field: "marks", Header: "Ippon / Hansoku"},
				{Field: "winner", Header: "Official Winner"},
				{Field: "outcome", Header: "Win Type"},
				{Field: "paper_verified", Header: "Sheet Verified"},
			},
		},
	}
}

func templatesFile(dataDir string) string {
	return filepath.Join(dataDir, "export_templates.json")
}

// ListTemplates returns built-in templates plus any custom templates saved in dataDir.
func ListTemplates(dataDir string) []ExportTemplate {
	out := BuiltInTemplates()
	if dataDir == "" {
		return out
	}
	raw, err := os.ReadFile(templatesFile(dataDir))
	if err != nil {
		return out
	}
	var custom []ExportTemplate
	if err := json.Unmarshal(raw, &custom); err != nil {
		return out
	}
	for _, tpl := range custom {
		tpl.BuiltIn = false
		if err := validateTemplate(tpl); err == nil {
			out = append(out, tpl)
		}
	}
	return out
}

// FindTemplate locates a template by ID, falling back to "standard".
func FindTemplate(dataDir, id string) (ExportTemplate, bool) {
	if id == "" {
		return BuiltInTemplates()[0], true
	}
	for _, tpl := range ListTemplates(dataDir) {
		if tpl.ID == id {
			return tpl, true
		}
	}
	return ExportTemplate{}, false
}

func validateTemplate(tpl ExportTemplate) error {
	if strings.TrimSpace(tpl.ID) == "" || len(tpl.ID) > 64 {
		return errors.New("template ID must be 1–64 characters")
	}
	for _, r := range tpl.ID {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return errors.New("template ID may only contain lowercase letters, digits, hyphens, and underscores")
		}
	}
	if strings.TrimSpace(tpl.Name) == "" || len(tpl.Name) > 80 {
		return errors.New("template name must be 1–80 characters")
	}
	if len(tpl.Columns) == 0 || len(tpl.Columns) > 24 {
		return errors.New("template must have between 1 and 24 columns")
	}
	for _, col := range tpl.Columns {
		if _, ok := AllowedTemplateFields[col.Field]; !ok {
			return fmt.Errorf("unknown template column field %q", col.Field)
		}
		if strings.TrimSpace(col.Header) == "" {
			return errors.New("every template column needs a header")
		}
	}
	return nil
}

// SaveTemplate persists a custom export template in dataDir (mode 0600).
func SaveTemplate(dataDir string, tpl ExportTemplate) ([]ExportTemplate, error) {
	tpl.ID = strings.ToLower(strings.TrimSpace(tpl.ID))
	tpl.Name = strings.TrimSpace(tpl.Name)
	tpl.BuiltIn = false
	for _, b := range BuiltInTemplates() {
		if b.ID == tpl.ID {
			return nil, errors.New("cannot overwrite a built-in export template")
		}
	}
	if err := validateTemplate(tpl); err != nil {
		return nil, err
	}
	existing := []ExportTemplate{}
	if raw, err := os.ReadFile(templatesFile(dataDir)); err == nil {
		_ = json.Unmarshal(raw, &existing)
	}
	replaced := false
	for i := range existing {
		if existing[i].ID == tpl.ID {
			existing[i] = tpl
			replaced = true
			break
		}
	}
	if !replaced {
		if len(existing) >= 32 {
			return nil, errors.New("maximum of 32 custom export templates reached")
		}
		existing = append(existing, tpl)
	}
	data, err := json.MarshalIndent(existing, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writePrivateAtomic(templatesFile(dataDir), data); err != nil {
		return nil, err
	}
	return ListTemplates(dataDir), nil
}

// DeleteTemplate removes a custom export template by ID.
func DeleteTemplate(dataDir, id string) ([]ExportTemplate, error) {
	for _, b := range BuiltInTemplates() {
		if b.ID == id {
			return nil, errors.New("built-in export templates cannot be deleted")
		}
	}
	existing := []ExportTemplate{}
	if raw, err := os.ReadFile(templatesFile(dataDir)); err == nil {
		_ = json.Unmarshal(raw, &existing)
	}
	next := slices.DeleteFunc(existing, func(t ExportTemplate) bool { return t.ID == id })
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writePrivateAtomic(templatesFile(dataDir), data); err != nil {
		return nil, err
	}
	return ListTemplates(dataDir), nil
}

func writePrivateAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

func effectiveTemplateColumns(tpl ExportTemplate, audience Audience) []TemplateColumn {
	public := audience == AudiencePublic
	cols := make([]TemplateColumn, 0, len(tpl.Columns))
	for _, col := range tpl.Columns {
		isPrivate, ok := AllowedTemplateFields[col.Field]
		if !ok {
			continue
		}
		if public && isPrivate {
			continue
		}
		cols = append(cols, col)
	}
	if len(cols) == 0 {
		return BuiltInTemplates()[1].Columns
	}
	return cols
}

func boutFieldValue(r boutExportRow, field string) string {
	switch field {
	case "number":
		return fmt.Sprint(r.Number)
	case "code":
		return r.Code
	case "group":
		return r.Group
	case "stage":
		return r.Stage
	case "label":
		return r.Label
	case "red":
		return r.Red
	case "white":
		return r.White
	case "red_score":
		return r.RedScore
	case "white_score":
		return r.WhiteScore
	case "score":
		return r.Score
	case "winner":
		return r.Winner
	case "outcome":
		return r.Outcome
	case "marks":
		return r.Marks
	case "paper_verified":
		return r.PaperVerified
	case "operator":
		return r.Operator
	case "corrections":
		return fmt.Sprint(r.Corrections)
	case "flags":
		return r.Flags
	default:
		return ""
	}
}

// CSVWithTemplate exports a UTF-8 BOM CSV using the selected column template,
// enforcing Public vs Archive privacy rules and formula-injection sanitization.
func CSVWithTemplate(v session.View, audience Audience, tpl ExportTemplate) ([]byte, error) {
	if tpl.ID == "" || tpl.ID == "standard" {
		return CSVWithAudience(v, audience)
	}
	cols := effectiveTemplateColumns(tpl, audience)
	rows := buildBoutRows(v, audience)
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(&buf)
	writeRow := func(cells []string) error {
		safe := make([]string, len(cells))
		for i, c := range cells {
			safe[i] = sanitizeCell(c)
		}
		return w.Write(safe)
	}
	headers := make([]string, len(cols))
	for i, c := range cols {
		headers[i] = c.Header
	}
	if err := writeRow(headers); err != nil {
		return nil, err
	}
	for _, r := range rows {
		vals := make([]string, len(cols))
		for i, c := range cols {
			vals[i] = boutFieldValue(r, c.Field)
		}
		if err := writeRow(vals); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// XLSXWithTemplate exports a multi-sheet OOXML Excel workbook whose All Bouts
// sheet follows the selected column template (with Public/Archive privacy enforced).
func XLSXWithTemplate(v session.View, audience Audience, tpl ExportTemplate) ([]byte, error) {
	if tpl.ID == "" || tpl.ID == "standard" {
		return XLSXWithAudience(v, audience)
	}
	cols := effectiveTemplateColumns(tpl, audience)
	bouts := buildBoutRows(v, audience)
	usedNames := map[string]bool{}
	var sheets []xlsxSheet

	summaryRows := []xlsxRow{
		{Header: true, Cells: []string{"Shinpanda Day Results Summary", ""}},
		{Cells: []string{"Session", v.Name}},
		{Cells: []string{"Date", v.Date}},
		{Cells: []string{"Template", tpl.Name}},
		{Cells: []string{"Completed Bouts", fmt.Sprintf("%d of %d", v.Completed, v.Total)}},
	}
	if len(v.Placements) > 0 {
		summaryRows = append(summaryRows, xlsxRow{}, xlsxRow{Header: true, Cells: []string{"Division", "Place", "Competitor", "Status"}})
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

	headers := make([]string, len(cols))
	for i, c := range cols {
		headers[i] = c.Header
	}
	boutRows := []xlsxRow{{Header: true, Cells: headers}}
	for _, r := range bouts {
		vals := make([]string, len(cols))
		for i, c := range cols {
			vals[i] = boutFieldValue(r, c.Field)
		}
		boutRows = append(boutRows, xlsxRow{Cells: vals})
	}
	sheets = append(sheets, xlsxSheet{
		Name: uniqueSheetName("Results", usedNames),
		Rows: boutRows,
	})
	return packageXLSXSheets(sheets)
}
