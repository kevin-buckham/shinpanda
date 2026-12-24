package export

import (
	"bytes"
	"fmt"
	"html/template"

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
  header { display: flex; justify-content: space-between; align-items: flex-start; gap: 1rem; border-bottom: 2px solid #1b365d; padding-bottom: 0.75rem; margin-bottom: 1.25rem; }
  h1 { font: 700 1.7rem Georgia, serif; margin: 0 0 0.25rem; }
  h2 { font: 700 1.2rem Georgia, serif; margin: 1.5rem 0 0.5rem; border-bottom: 1px solid #cbd2dc; padding-bottom: 0.25rem; }
  .meta { color: #4a5568; font-size: 0.9rem; margin: 0; }
  .actions { display: flex; gap: 0.5rem; }
  .actions button, .actions a { font: 600 0.9rem system-ui, sans-serif; padding: 0.5rem 0.9rem; border-radius: 5px; border: 1px solid #1b365d; background: #1b365d; color: #fff; text-decoration: none; cursor: pointer; }
  .actions a.secondary { background: #fff; color: #1b365d; }
  table { width: 100%; border-collapse: collapse; margin: 0.5rem 0 1.25rem; font-size: 0.9rem; }
  th, td { border: 1px solid #9aa5b4; padding: 0.5rem 0.55rem; vertical-align: middle; }
  th { background: #edf1f7; text-align: left; font-weight: 700; }
  .code { font-weight: 700; white-space: nowrap; width: 4.5rem; text-align: center; }
  .side-red { border-left: 4px solid #b42318; }
  .side-white { border-left: 4px solid #64748b; }
  .dojo { display: block; font-size: 0.78rem; color: #4a5568; }
  .score-box { width: 7.5rem; height: 2rem; text-align: center; color: #94a3b8; font-size: 0.75rem; }
  .sign-box { width: 5.5rem; }
  .footer-sign { display: flex; justify-content: space-between; margin-top: 1.5rem; font-size: 0.88rem; color: #334155; gap: 2rem; }
  .footer-sign div { flex: 1; border-bottom: 1px solid #64748b; padding-bottom: 1.2rem; }
  .empty { color: #5c6a64; font-style: italic; }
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
    <p class="meta">{{.Date}} · {{.Court}} · Official paper record (match codes match Shinpanda desk &amp; TV)</p>
  </div>
  <div class="actions">
    <button type="button" id="print-btn">Print / Save as PDF</button>
    <a class="secondary" href="/#session={{.ID}}">Back to session</a>
  </div>
</header>

{{if .Sections}}
  {{range .Sections}}
  <section>
    <h2>{{.Group}}</h2>
    <table>
      <thead>
        <tr>
          <th class="code">Code</th>
          <th>Bout</th>
          <th>Red (Aka)</th>
          <th class="score-box">Red Marks</th>
          <th class="score-box">White Marks</th>
          <th>White (Shiro)</th>
          <th class="sign-box">Winner / Init.</th>
        </tr>
      </thead>
      <tbody>
        {{range .Rows}}
        <tr>
          <td class="code">{{.Code}}</td>
          <td>{{.Label}}</td>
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

// BlankSheetsHTML renders printable pre-play court scoresheets with immutable match codes.
func BlankSheetsHTML(v session.View) ([]byte, error) {
	dojoByID := make(map[string]string, len(v.Roster))
	for _, r := range v.Roster {
		dojoByID[string(r.ID)] = r.Dojo
	}
	byGroup := map[string][]blankSheetRow{}
	var order []string
	for i, q := range v.Queue {
		if _, ok := byGroup[q.Group]; !ok {
			order = append(order, q.Group)
		}
		code := q.MatchCode
		if code == "" {
			code = fmt.Sprintf("#%d", i+1)
		}
		red := q.Red
		if red == "" {
			red = q.RedFeed
		}
		white := q.White
		if white == "" {
			white = q.WhiteFeed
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
			RedDojo:   dojoByID[string(q.RedID)],
			White:     white,
			WhiteDojo: dojoByID[string(q.WhiteID)],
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
