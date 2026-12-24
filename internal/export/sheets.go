package export

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"

	"github.com/kevin-buckham/shinpanda/internal/session"
)

type blankSheetRow struct {
	Code      string
	Label     string
	Stage     string
	Red       string
	RedDojo   string
	White     string
	WhiteDojo string
}

type blankSheetSection struct {
	Group string
	Rows  []blankSheetRow
}

var blankSheetsTmpl = template.Must(template.New("sheets").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Name}} · Printable Court Sheets</title>
<style>
  :root { color-scheme: light; font-family: system-ui, -apple-system, sans-serif; color: #192b28; }
  body { max-width: 980px; margin: 0 auto; padding: 1.5rem; background: #fff; line-height: 1.4; }
  header { display: flex; justify-content: space-between; align-items: flex-start; gap: 1rem; border-bottom: 2px solid #1b365d; padding-bottom: 0.75rem; margin-bottom: 1rem; }
  h1 { font: 700 1.65rem Georgia, serif; margin: 0 0 0.25rem; }
  h2 { font: 700 1.2rem Georgia, serif; margin: 1.35rem 0 0.45rem; border-bottom: 1px solid #9aa5b4; padding-bottom: 0.25rem; display: flex; justify-content: space-between; align-items: baseline; }
  h2 small { font: 500 0.82rem system-ui, sans-serif; color: #334155; }
  .meta { color: #334155; font-size: 0.88rem; margin: 0; }
  .legend { color: #1e293b; font-size: 0.8rem; margin: 0.35rem 0 0; }
  .actions { display: flex; gap: 0.5rem; }
  .actions button, .actions a { font: 600 0.9rem system-ui, sans-serif; padding: 0.5rem 0.9rem; border-radius: 5px; border: 1px solid #1b365d; background: #1b365d; color: #fff; text-decoration: none; cursor: pointer; }
  .actions a.secondary { background: #fff; color: #1b365d; }
  table { width: 100%; border-collapse: collapse; margin: 0.45rem 0 1.15rem; font-size: 0.9rem; }
  th, td { border: 1px solid #64748b; padding: 0.48rem 0.55rem; vertical-align: middle; }
  th { background: #e8eef5; text-align: left; font-weight: 700; color: #0f172a; }
  .code { font-weight: 700; white-space: nowrap; width: 4rem; text-align: center; }
  .bout-col { width: 7.5rem; font-size: 0.84rem; color: #334155; }
  .side-red { border-left: 4px solid #b42318; }
  .side-white { border-left: 4px solid #475569; }
  .dojo { display: block; font-size: 0.78rem; color: #334155; }
  th.score-box { text-align: center; color: #0f172a; font-size: 0.82rem; width: 7.5rem; }
  td.score-box { width: 7.5rem; height: 2.2rem; text-align: center; vertical-align: bottom; font-size: 0.68rem; color: #475569; }
  .sign-box { width: 7rem; font-size: 0.78rem; color: #334155; }
  .footer-sign { display: flex; justify-content: space-between; margin-top: 1.4rem; font-size: 0.88rem; color: #1e293b; gap: 2rem; }
  .footer-sign div { flex: 1; border-bottom: 1px solid #475569; padding-bottom: 1.2rem; }
  .empty { color: #475569; font-style: italic; }
  @media print {
    body { max-width: none; padding: 0; }
    .actions { display: none; }
    section { break-inside: avoid-page; }
    section + section { page-break-before: always; }
    tr { break-inside: avoid; }
  }
</style>
</head>
<body>
<header>
  <div>
    <h1>{{.Name}} · Court Scoresheet</h1>
    <p class="meta">{{.Date}} · {{.Court}} · Draw rev {{.Revision}} · Match codes match Shinpanda desk &amp; TV</p>
    <p class="legend">Marks: <strong>M</strong> Men · <strong>K</strong> Kote · <strong>D</strong> Do · <strong>T</strong> Tsuki · <strong>△</strong> Hansoku · <strong>E</strong> Encho · Circle first ippon · Note Hantei / Fusen / Kiken in Winner column</p>
  </div>
  <div class="actions">
    <button type="button" id="print-btn">Print / Save as PDF</button>
    <a class="secondary" href="/#session={{.ID}}">Back to session</a>
  </div>
</header>

{{if .Sections}}
  {{range .Sections}}
  <section>
    <h2><span>{{.Group}}</span><small>{{len .Rows}} bouts · Rev {{$.Revision}}</small></h2>
    <table>
      <thead>
        <tr>
          <th class="code">Code</th>
          <th class="bout-col">Round</th>
          <th>Red (Aka)</th>
          <th class="score-box">Red Marks / △</th>
          <th class="score-box">White Marks / △</th>
          <th>White (Shiro)</th>
          <th class="sign-box">Winner / Outcome / Init.</th>
        </tr>
      </thead>
      <tbody>
        {{range .Rows}}
        <tr>
          <td class="code">{{.Code}}</td>
          <td class="bout-col">{{.Label}}</td>
          <td class="side-red"><strong>{{.Red}}</strong>{{if .RedDojo}}<span class="dojo">{{.RedDojo}}</span>{{end}}</td>
          <td class="score-box"></td>
          <td class="score-box"></td>
          <td class="side-white"><strong>{{.White}}</strong>{{if .WhiteDojo}}<span class="dojo">{{.WhiteDojo}}</span>{{end}}</td>
          <td class="sign-box"></td>
        </tr>
        {{end}}
      </tbody>
    </table>
    <div class="footer-sign">
      <div>Shushin / Head Referee:</div>
      <div>Table / Scorekeeper:</div>
      <div>Checked at Head Table:</div>
    </div>
  </section>
  {{end}}
{{else}}
  <p class="empty">No generated matches yet. Generate matches for a division first to print blank court sheets.</p>
{{end}}
<script src="/print.js"></script>
</body>
</html>`))

// cleanSheetName removes redundant division and dojo suffixes already shown in
// the section header and dojo subtitle while keeping any #N disambiguator.
func cleanSheetName(raw, group, dojo string) string {
	parts := strings.Split(raw, " · ")
	if len(parts) <= 1 {
		return raw
	}
	base := parts[0]
	var keep []string
	for _, p := range parts[1:] {
		if p == group || (dojo != "" && p == dojo) {
			continue
		}
		keep = append(keep, p)
	}
	if len(keep) == 0 {
		return base
	}
	return base + " (" + strings.Join(keep, ", ") + ")"
}

// BlankSheetsHTML renders printable pre-play court scoresheets with immutable match codes.
func BlankSheetsHTML(v session.View) ([]byte, error) {
	return BlankSheetsHTMLForDivision(v, "")
}

// BlankSheetsHTMLForDivision renders printable pre-play court scoresheets,
// optionally restricted to a single division name.
func BlankSheetsHTMLForDivision(v session.View, division string) ([]byte, error) {
	division = strings.TrimSpace(division)
	dojoByID := make(map[string]string, len(v.Roster))
	for _, r := range v.Roster {
		dojoByID[string(r.ID)] = r.Dojo
	}
	byGroup := map[string][]blankSheetRow{}
	var order []string
	for i, q := range v.Queue {
		if division != "" && q.Group != division {
			continue
		}
		if _, ok := byGroup[q.Group]; !ok {
			order = append(order, q.Group)
		}
		code := q.MatchCode
		if code == "" {
			code = fmt.Sprintf("#%d", i+1)
		}
		redDojo := dojoByID[string(q.RedID)]
		whiteDojo := dojoByID[string(q.WhiteID)]
		red := q.Red
		if red == "" {
			red = q.RedFeed
		} else {
			red = cleanSheetName(red, q.Group, redDojo)
		}
		white := q.White
		if white == "" {
			white = q.WhiteFeed
		} else {
			white = cleanSheetName(white, q.Group, whiteDojo)
		}
		label := q.Label
		if q.Stage != "" && q.Stage != q.Group {
			label = q.Stage + " · " + label
		}
		byGroup[q.Group] = append(byGroup[q.Group], blankSheetRow{
			Code:      code,
			Label:     label,
			Stage:     q.Stage,
			Red:       red,
			RedDojo:   redDojo,
			White:     white,
			WhiteDojo: whiteDojo,
		})
	}
	sections := make([]blankSheetSection, 0, len(order))
	for _, group := range order {
		sections = append(sections, blankSheetSection{Group: group, Rows: byGroup[group]})
	}
	data := struct {
		session.View
		Sections []blankSheetSection
	}{View: v, Sections: sections}
	var buf bytes.Buffer
	if err := blankSheetsTmpl.Execute(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
