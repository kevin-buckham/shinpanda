(() => {
  "use strict";
  const sides = ["red", "white"];
  const labels = {practice: "Fixed order · Practice", competition: "Fixed order · Competition", kachinuki: "Kachinuki · Winner stays"};
  const practice = new URLSearchParams(globalThis.location?.search).get("from") === "practice";
  const storageKey = "shinpanda.whiteboard.team-board.v1." + (practice ? "practice" : "example");
  const examples = [
    {red:["Ash","Fern","Lark","Reed","Wren"], white:["Aster","Birch","Cedar","Dove","Elm"]},
    {red:["Ash","Aster","Fern","Birch","Lark"], white:["Cedar","Reed","Dove","Wren","Elm"]},
  ];
  const valid = group => group && sides.every(s => Array.isArray(group[s]) && group[s].length === 5 && group[s].every(name => typeof name === "string" && name.trim()));
  let source = examples;
  if (practice) {
    try {
      const imported = JSON.parse(sessionStorage.getItem("shinpanda.whiteboard.teams"));
      if (Array.isArray(imported) && imported.length && imported.every(valid)) source = imported;
    } catch { /* Offline drafts also work without storage. */ }
  }
  let saved;
  try { saved = JSON.parse(localStorage.getItem(storageKey)); } catch {}
  const activities = source.map((group, index) => {
    const prior = saved?.source === JSON.stringify(source) && saved.activities?.[index];
    return prior && prior.format in labels ? prior : {...group, format:"practice", included:false, representatives:{}, draw:false};
  });
  function save() {
    try { localStorage.setItem(storageKey, JSON.stringify({source:JSON.stringify(source), activities})); } catch {}
  }

  function project(activity, index, getResult) {
    const {red, white, format} = activity;
    const rows = [];
    const wins = {red:0, white:0}, ippon = {red:0, white:0};
    const state = {rows, wins, ippon, minBouts:0, maxBouts:0, message:"", tied:false};
    if (!valid(activity)) {
      state.message = "Enter five names on each side to schedule this encounter.";
      return state;
    }
    function add(redSlot, whiteSlot, type) {
      const id = JSON.stringify([storageKey,index,format,type,redSlot,whiteSlot,red[redSlot],white[whiteSlot]]);
      const result = getResult(id);
      const row = {id, red:red[redSlot], white:white[whiteSlot], type, result};
      rows.push(row);
      if (result && type !== "Representative") {
        if (result.winner !== "draw") wins[result.winner]++;
        sides.forEach(side => { ippon[side] += result[side+"Points"]; });
      }
      return result;
    }
    let winner;
    if (format === "kachinuki") {
      let r = 0, w = 0;
      while (r < 5 && w < 5) {
        const result = add(r, w, "Relay");
        if (!result) {
          const done = rows.length - 1;
          state.minBouts = done + Math.min(5-r,5-w);
          state.maxBouts = done + (5-r) + (5-w);
          state.message = "Winner stays on. A draw advances both lines. If both lines finish together, the organizer can call a representative bout.";
          return state;
        }
        if (result.winner !== "red") r++;
        if (result.winner !== "white") w++;
      }
      if (r !== w) winner = r === 5 ? "White" : "Red";
    } else {
      for (let i = 0; i < 5; i++) add(i,i,"Position");
      if (format === "practice" || rows.some(row => !row.result)) {
        state.minBouts = 5;
        const remaining = rows.filter(row => !row.result).length;
        const canTie = Math.abs(wins.red - wins.white) <= remaining;
        state.maxBouts = format === "competition" && canTie ? 6 : 5;
        state.message = format === "practice" ? "Five independent practice bouts." : "Team wins decide the encounter, then total ippon. A tie on both goes to a representative bout.";
        return state;
      }
      const margin = wins.red - wins.white || ippon.red - ippon.white;
      if (margin) winner = margin > 0 ? "Red" : "White";
    }
    state.minBouts = state.maxBouts = rows.length;
    if (winner) {
      state.message = winner + " wins the encounter.";
      return state;
    }
    state.tied = true;
    if (format === "kachinuki" && activity.draw) {
      state.message = "Encounter recorded as a draw.";
      return state;
    }
    state.maxBouts++;
    if (format === "competition") state.minBouts++;
    state.message = "Select a representative from each side for the decider.";
    const reps = activity.representatives;
    if (sides.every(s => Number.isInteger(reps?.[s]) && reps[s] >= 0 && reps[s] < 5)) {
      const result = add(reps.red, reps.white, "Representative");
      state.minBouts = state.maxBouts;
      if (result) state.message = (result.winner === "red" ? "Red" : "White") + " wins the representative bout and encounter.";
    }
    return state;
  }
  const projection = (activity, index) => project(activity, index, id => globalThis.WhiteboardDesk?.result(id));
  function budget() {
    const total = {minBouts:0, maxBouts:0};
    activities.forEach((activity,index) => {
      if (!activity.included) return;
      const plan = projection(activity,index);
      total.minBouts += plan.minBouts;
      total.maxBouts += plan.maxBouts;
    });
    return total;
  }
  globalThis.WhiteboardTeams = {budget,project};
  const root = globalThis.document?.getElementById("wb-teams");
  if (!root) return;
  function el(tag, text) {
    const element = document.createElement(tag);
    if (text !== undefined) element.textContent = text;
    return element;
  }
  function notify() {
    window.dispatchEvent(new CustomEvent("whiteboard-teamtime", {detail:budget()}));
  }
  function selector(label, entries, value, onChange) {
    const field = el("label",label), select = el("select");
    for (const [key,name] of entries) select.add(new Option(name,key));
    select.value = value;
    select.onchange = () => onChange(select.value);
    field.append(select);
    return field;
  }
  root.append(el("h2","Team practice"));
  const renders = [];
  activities.forEach((activity,index) => {
    const details = el("details"), summary = el("summary"), title = el("strong", "Team encounter " + (index + 1)), subtitle = el("small");
    details.open = activity.included;
    summary.append(title,subtitle);
    details.append(summary);
    const included = el("label","Include in this session");
    included.className = "wb-team-include";
    const toggle = el("input");
    toggle.type = "checkbox";
    toggle.checked = activity.included;
    included.prepend(toggle);
    const settings = el("div");
    settings.className = "wb-team-settings";
    settings.append(included,selector("Encounter format",Object.entries(labels),activity.format,value => {
      activity.format = value;
      activity.representatives = {};
      activity.draw = false;
      update();
    }));
    const lines = el("div");
    lines.className = "wb-roster-grid";
    sides.forEach(side => {
      const field = el("label",(side === "red" ? "Red" : "White") + " · Five in lineup order");
      const input = el("textarea");
      input.rows = 5;
      input.value = activity[side].join("\n");
      input.oninput = () => {
        activity[side] = input.value.split(/\r?\n/).map(name => name.trim()).filter(Boolean);
        activity.representatives = {};
        activity.draw = false;
        update();
      };
      field.append(input);
      lines.append(field);
    });
    const output = el("div");
    details.append(settings,lines,output);
    root.append(details);
    toggle.onchange = () => { activity.included = toggle.checked; update(); };
    function update() { save(); render(); notify(); }
    function render() {
      const plan = projection(activity,index);
      const count = plan.minBouts === plan.maxBouts ? plan.minBouts : plan.minBouts + "–" + plan.maxBouts;
      subtitle.textContent = labels[activity.format] + " · " + count + " bouts" + (activity.included ? " · Included" : "");
      output.replaceChildren(el("p",plan.message));
      if (activity.format === "competition") output.append(el("p","Red–White · Wins " + plan.wins.red + "–" + plan.wins.white + " · Ippon " + plan.ippon.red + "–" + plan.ippon.white));
      if (plan.tied) {
        const decisions = el("div");
        decisions.className = "wb-team-settings";
        if (activity.format === "kachinuki") decisions.append(selector("Decide tied encounter",[["reps","Representative bout"],["draw","Leave as a draw"]],activity.draw ? "draw" : "reps",value => { activity.draw = value === "draw"; update(); }));
        if (!activity.draw) sides.forEach(side => decisions.append(selector((side === "red" ? "Red" : "White") + " representative",[["","Choose competitor"],...activity[side].map((name,i) => [i,name])],activity.representatives[side] ?? "",value => { activity.representatives[side] = value === "" ? null : Number(value); update(); })));
        output.append(decisions);
      }
      plan.rows.forEach((row,i) => {
        const item = el("div");
        item.className = "wb-team-row";
        item.append(el("small",row.type === "Representative" ? "Decider" : row.type + " " + (i+1)),el("span",row.red+" / "+row.white));
        const button = el("button",row.result ? (row.result.winner === "draw" ? "Draw" : row.result.winner === "red" ? "Red won" : "White won") + " · Review" : "Score");
        button.disabled = !activity.included;
        button.onclick = () => globalThis.WhiteboardDesk.open({...row, minutes:Number(document.getElementById("fight")?.value ?? 2), allowDraw:row.type !== "Representative"});
        item.append(button);
        output.append(item);
      });
    }
    renders.push(render);
    render();
  });
  window.addEventListener("whiteboard-result", () => { renders.forEach(render => render()); notify(); });
})();
