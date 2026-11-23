(() => {
  "use strict";
  const $ = id => document.getElementById(id);
  const {formats, plan} = window.WhiteboardFormats;
  const sample = {
    juniors: ["Ash", "Fern", "Lark", "Reed", "Wren"],
    adults: ["Aster", "Birch", "Cedar", "Dove", "Elm", "Flint", "Gale", "Hazel", "Iris", "Jade"]
  };
  const practice = new URLSearchParams(location.search).get("from") === "practice";
  let roster = sample;
  let practiceHandoff = false;
  if (practice) {
    try {
      const data = JSON.parse(sessionStorage.getItem("shinpanda.whiteboard.roster"));
      if (data && ["juniors", "adults"].every(group => Array.isArray(data[group]) && data[group].every(name => typeof name === "string"))) { roster = data; practiceHandoff = true; }
    } catch { /* Local files can have storage disabled. */ }
  }
  const storageKey = "shinpanda.whiteboard.v1." + (practice ? "practice" : "example");
  let saved = {};
  try {
    saved = JSON.parse(localStorage.getItem(storageKey)) || {};
    if (practiceHandoff && saved.imported !== JSON.stringify(roster)) saved = {};
  } catch { /* Storage is optional for a practice draft. */ }
  const imported = practice ? (practiceHandoff ? JSON.stringify(roster) : saved.imported) : null;
  for (const group of ["juniors", "adults"]) $(group).value = typeof saved[group] === "string" ? saved[group] : roster[group].join("\n");
  let selected = formats.some(f => f.id === saved.selected) ? saved.selected : "opening-split";
  let preferredPools = Number(saved.preferredPools);
  $("qualifiers").value = saved.qualifiers === "2" ? "2" : "1";
  const timing = [
    ["session", "Session length", 120], ["fight", "Bout length", 2], ["change", "Changeover", 1],
    ["setup", "Setup", 15], ["rotations", "Rotations", 10], ["delays", "Delays", 10], ["discussion", "Discussion", 10]
  ];
  function node(tag, text, cls) {
    const el = document.createElement(tag);
    if (text !== undefined) el.textContent = text;
    if (cls) el.className = cls;
    return el;
  }
  for (const [id, title, initial] of timing) {
    const label = node("label", title + " (min)");
    const input = node("input");
    Object.assign(input, {type:"number", min:"0", step:"any", id, value:saved[id] ?? initial});
    label.append(input);
    $("times").append(label);
  }
  const names = id => $(id).value.split(/\r?\n/).map(s => s.trim()).filter(Boolean);
  const number = id => Math.max(0, Number($(id).value) || 0);
  const display = n => Number(n.toFixed(2)).toLocaleString();
  const range = (a, b) => a === b ? display(a) : display(a) + "–" + display(b);
  const decisions = saved.decisions || {};
  let showLadder = false;
  const opened = {Juniors:false, Adults:true};
  function renderGroup(title, field, format, options, draw) {
    const group = node("details", undefined, "wb-group");
    group.open = opened[title];
    group.ontoggle = () => { if (group.isConnected) opened[title] = group.open; };
    const summary = node("summary"), heading = node("span");
    heading.append(node("strong", title), node("small", formats.find(f => f.id === format).label + " · " + field.length + " people"));
    summary.append(heading, node("span", range(draw.minBouts, draw.maxBouts) + " bouts", "wb-count"));
    group.append(summary);
    const duplicates = field.filter((name, index) => field.indexOf(name) !== index);
    if (duplicates.length) {
      const notice = node("p", "Add initials or a dojo to distinguish " + [...new Set(duplicates)].join(", ") + " before scoring this group. ", "wb-note");
      const edit = node("a", "Edit names");
      edit.href = "#" + title.toLowerCase();
      notice.append(edit);
      group.append(notice);
    }
    if (field.length < 2) group.append(node("p", "Add two names to make a pairing.", "wb-note"));
    for (const note of draw.notes) group.append(node("p", note, "wb-note"));
    draw.pools.forEach((pool, index) => group.append(node("p", (format === "opening-split" ? "Opening pool" : "Pool " + (index + 1)) + " · " + pool.join(", "), "wb-note")));
    const stages = new Map(draw.bouts.map(bout => [bout.id, bout.stage.replace(/ · Round [0-9]+$/, "")]));
    const key = (id, red, white) => JSON.stringify([storageKey, title, format, stages.get(id), red, white]);
    const result = (id, red, white) => window.WhiteboardDesk?.result(key(id, red, white));
    function tieKey(poolIndex, candidates) {
      const poolStage = format === "opening-split" ? "Opening pool" : "Pool " + (poolIndex + 1);
      const scores = draw.bouts.filter(b => b.stage.split(" · ")[0] === poolStage).map(b => {
        const score = result(b.id, b.red, b.white);
        return [b.id, score?.winner, score?.redPoints, score?.whitePoints];
      });
      return JSON.stringify([storageKey, title, format, field, options, poolIndex, candidates, scores]);
    }
    const decision = (poolIndex, rank, candidates) => decisions[tieKey(poolIndex, candidates)]?.[rank];
    const resolved = duplicates.length ? draw.bouts : window.WhiteboardProjection.resolve(draw, result, decision);
    function tieControl(tie, side) {
      const label = node("label", side + " · Resolve rank " + tie.rank);
      const select = node("select");
      const id = tieKey(tie.poolIndex, tie.candidates);
      const ranks = decisions[id] || {};
      select.append(new Option("Choose after tiebreak", ""));
      for (const name of tie.candidates) {
        const opt = new Option(name, name);
        opt.disabled = Object.entries(ranks).some(([rank, choice]) => Number(rank) !== tie.rank && choice === name);
        select.append(opt);
      }
      select.value = ranks[tie.rank] || "";
      select.onchange = () => {
        decisions[id] = {...ranks, [tie.rank]:select.value};
        render();
      };
      label.append(select);
      return label;
    }
    if (resolved.some(row => row.result) && window.WhiteboardProjection.standings) {
      for (const standing of window.WhiteboardProjection.standings(draw, resolved)) {
        const section = node("details", undefined, "wb-standings");
        section.append(node("summary", standing.label + " standings · " + (standing.complete ? "Complete" : "Provisional")));
        const scroll = node("div"), table = node("table");
        const header = table.createTHead().insertRow();
        for (const title of ["Rank","Name","Bouts","W","D","L","Points","Ippon"]) header.append(node("th", title));
        const body = table.createTBody();
        for (const entry of standing.rows) {
          const row = body.insertRow();
          for (const value of [entry.rank, entry.name, entry.played, entry.w, entry.d, entry.l, entry.points, entry.ippon]) row.append(node("td", value));
        }
        scroll.append(table);
        section.append(scroll);
        group.append(section);
      }
    }
    const report = node("div");
    const ladder = node("div");
    function openAtTable(bout, row) {
      window.WhiteboardDesk.open({id:key(bout.id, row.red, row.white), red:row.red, white:row.white,
        minutes:number("fight"), allowDraw:format === "round-robin" || /pool/i.test(bout.stage)});
    }
    if (!duplicates.length && format !== "round-robin" && window.WhiteboardLadder) {
      const view = node("button");
      function switchView() {
        view.textContent = showLadder ? "Show match list" : "Show bracket";
        report.hidden = showLadder;
        ladder.hidden = !showLadder;
        if (showLadder) requestAnimationFrame(() => {
          if (ladder.isConnected && group.open) window.WhiteboardLadder.render(ladder, draw, resolved, openAtTable, format);
        });
      }
      view.onclick = () => { showLadder = !showLadder; switchView(); };
      group.addEventListener("toggle", switchView);
      group.append(view);
      switchView();
    }
    group.append(ladder, report);
    let stage;
    draw.bouts.forEach((bout, index) => {
      if (resolved[index].skip) return;
      if (stage !== bout.stage) {
        stage = bout.stage;
        report.append(node("h3", stage, "wb-stage"));
      }
      const row = node("div", undefined, "wb-bout");
      const pair = node("div", undefined, "wb-pair");
      const {red, white, redDirect, whiteDirect} = resolved[index];
      pair.append(node("span", red, redDirect ? "" : "wb-feed"), node("span", white, whiteDirect ? "" : "wb-feed"));
      if (resolved[index].conditional) pair.append(node("small", "If a second final is needed"));
      for (const [side, tie] of [["Red", resolved[index].redTie], ["White", resolved[index].whiteTie]]) {
        if (tie) pair.append(tieControl(tie, side));
      }
      row.append(node("code", bout.id), pair);
      if (!duplicates.length && redDirect && whiteDirect) {
        const prior = result(bout.id, red, white);
        if (prior?.winner) pair.append(node("small", prior.winner === "draw" ? "Draw" : (prior.winner === "red" ? red : white) + " won"));
        const button = node("button", prior?.winner ? "View result" : "At the table");
        button.onclick = () => openAtTable(bout, resolved[index]);
        row.append(button);
      }
      report.append(row);
    });
    return group;
  }
  for (const format of formats) {
    const label = node("label", undefined, "wb-format");
    const radio = node("input");
    Object.assign(radio, {type:"radio", name:"adult-format", value:format.id, checked:format.id === selected});
    radio.onchange = () => { selected = format.id; render(); };
    const copy = node("span");
    const meta = node("small");
    meta.id = "cost-" + format.id;
    copy.append(node("strong", format.label), meta);
    label.append(radio, copy);
    $("formats").append(label);
  }
  function render() {
    try {
      const current = {imported, decisions, selected, preferredPools, qualifiers:$("qualifiers").value, juniors:$("juniors").value, adults:$("adults").value};
      for (const [id] of timing) current[id] = $(id).value;
      localStorage.setItem(storageKey, JSON.stringify(current));
    } catch { /* The board also works in memory. */ }
    const juniors = names("juniors"), adults = names("adults");
    const maxPools = Math.max(1, Math.floor(adults.length / 2));
    const poolCount = Math.max(1, Math.min(maxPools, preferredPools || Math.round(adults.length / 3)));
    $("pool-count").max = maxPools;
    if (document.activeElement !== $("pool-count")) $("pool-count").value = poolCount;
    const options = {poolCount, qualifiers:Number($("qualifiers").value)};
    const juniorDraw = plan(juniors, "round-robin");
    const teams = window.WhiteboardTeams?.budget() || {minBouts:0, maxBouts:0};
    const unit = number("fight") + number("change");
    const reserve = ["setup","rotations","delays","discussion"].reduce((sum, id) => sum + number(id), 0);
    const budget = number("session");
    let adultDraw;
    for (const format of formats) {
      const draw = plan(adults, format.id, options);
      if (format.id === selected) adultDraw = draw;
      const minutes = (n, teamBouts) => (juniorDraw.minBouts + n + teamBouts) * unit + reserve;
      $("cost-" + format.id).textContent = range(draw.minBouts, draw.maxBouts) + " adult bouts · " + range(minutes(draw.minBouts, teams.minBouts), minutes(draw.maxBouts, teams.maxBouts)) + " min total" + (draw.previewOnly ? " (estimate)" : "");
    }
    const lo = adultDraw.minBouts + juniorDraw.minBouts + teams.minBouts, hi = adultDraw.maxBouts + juniorDraw.maxBouts + teams.maxBouts;
    const used = reserve + hi * unit;
    const left = budget - used;
    $("balance").textContent = display(Math.abs(left)) + (left >= 0 ? " min spare" : " min over budget") + (lo !== hi ? " at maximum" : "");
    $("timing").textContent = range(lo, hi) + " bouts × " + display(unit) + " min + " + display(reserve) + " min reserved · " + display(budget) + " min available";
    $("bar").style.width = Math.min(100, used / (budget || 1) * 100) + "%";
    $("bar").classList.toggle("over", left < 0);
    $("board").replaceChildren(renderGroup("Juniors", juniors, "round-robin", {}, juniorDraw), renderGroup("Adults", adults, selected, options, adultDraw));
  }
  $("pool-count").oninput = () => { preferredPools = Math.floor(number("pool-count")); render(); };
  $("pool-count").onblur = render;
  for (const id of ["times","juniors","adults","qualifiers"]) $(id).addEventListener("input", render);
  function renderArchive() {
    const bouts = window.WhiteboardDesk.list();
    $("archive-count").textContent = "(" + bouts.length + ")";
    const archive = $("archive");
    archive.replaceChildren();
    if (!bouts.length) archive.append(node("p", "Scorecards appear here when you open a bout."));
    for (const bout of bouts) {
      const row = node("div", undefined, "wb-archive-row");
      const text = node("div");
      text.append(node("strong", bout.red + " / " + bout.white));
      let activity = "Quick bout";
      if (!bout.quick) {
        try {
          const key = JSON.parse(bout.id);
          if (key[0] === storageKey) activity = key[1] + " · " + formats.find(f => f.id === key[2]).label + " · " + key[3];
          else activity = "Team encounter " + (Number(key[1]) + 1);
        } catch { activity = "Scorecard"; }
      }
      text.append(node("small", activity + " · " + (bout.winner === "draw" ? "Draw" : bout.winner ? (bout.winner === "red" ? bout.red : bout.white) + " won" : "In progress")));
      const button = node("button", bout.winner ? "View result" : "Resume");
      button.onclick = () => window.WhiteboardDesk.resume(bout.id);
      row.append(text, button);
      archive.append(row);
    }
  }
  window.addEventListener("whiteboard-deskchange", renderArchive);
  renderArchive();
  $("quick").onclick = () => window.WhiteboardDesk.quick(number("fight"));
  window.addEventListener("whiteboard-teamtime", render);
  window.addEventListener("whiteboard-result", render);
  render();
})();
