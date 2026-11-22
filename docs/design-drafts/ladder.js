// The two views share one draw. A feeder contributes a name only after a confirmed win.
globalThis.DraftLadder = (() => {
  const rounds = ['Round of 16', 'Quarterfinals', 'Semifinals', 'Final'];
  const openingPairs = [
    [['Mara Chen','UVIC'], ['Robin Ellis','RNF']], [['Priya Bains','TOZ'], ['Emi Kato','RNB']],
    [['Tomoe Imai','LAN'], ['Avery Tsang','RNB']], [['Min-jae Park','STV'], ['Ellis Wong','MK']],
    [['Clara Kim','UBC'], ['Rin Hori','STV']], [['Hye-jin Lim','UVIC'], ['Haru Ono','SFU']],
    [['Rowan Fraser','VAN'], ['Tomo Arai','RNB']], [['Jamie Lau','STV'], ['Kai Ueda','YOU']],
  ];
  const entrants = openingPairs.map(pair => pair.map(([name]) => name));
  const dojos = new Map(openingPairs.flat());
  function dojoCode(name) { return dojos.get(name) || ''; }
  function displayName(name) {
    const code = dojoCode(name);
    return code ? name + ' (' + code + ')' : name;
  }
  const firstWinners = [0, 1, 1, 0, 0, 1, 0, 1];
  const views = new WeakMap();
  const directionKey = 'shinpanda.ladder.finalSide';
  let preferredSide = 'right';
  try {
    if (globalThis.localStorage.getItem(directionKey) === 'left') preferredSide = 'left';
  } catch { /* Local files can have storage disabled. */ }

  function matches(overrides = {}, {consolation = false} = {}) {
    const result = [];
    let previous = [];
    const stages = [[0,'R'],[1,'Q'],[2,'S'],[3,'F']];
    // The side stage sits between championship rounds in reporting order.
    if (consolation) stages.splice(1, 0, [0.5,'C']);
    for (const [round, prefix] of stages) {
      const current = [];
      for (let index = 0; index < (prefix === 'C' ? 4 : 8 / 2 ** round); index++) {
        const id = round === 3 ? 'F' : prefix + (index + 1);
        const feeds = previous.slice(index * 2, index * 2 + 2);
        let names = round === 0 ? entrants[index].slice() : feeds.map(bout => feedName(bout, prefix === 'C'));
        const data = overrides[id] || {};
        const court = data.court ?? (round < 2 ? 'A' : 'C');
        let state = 'pending', winner = null, score = '';
        if (round === 0) {
          state = 'done';
          winner = names[firstWinners[index]];
          score = firstWinners[index] === 0 ? '2–0' : '0–2';
        } else if (!consolation && id === 'Q1') {
          state = 'live';
        }
        state = data.state ?? state;
        if ((state === 'live' || state === 'done' || data.parked) && Array.isArray(data.names) &&
            data.names.length === 2 && data.names.every(name => typeof name === 'string' && name.trim())) {
          names = data.names.slice();
        }
        if (Object.hasOwn(data, 'winner')) {
          if (data.winner !== winner) score = '';
          winner = data.winner;
        }
        if (state !== 'done' || !names.every(Boolean) || !names.includes(winner)) winner = null;
        if (state !== 'done') score = '';
        const bout = { id, round, index, court, state, winner, score: data.score ?? score,
          names, feeds: feeds.map(bout => bout.id),
          held: data.held, scheduledDeck: data.scheduledDeck, queuePosition: data.queuePosition, parked: Boolean(data.parked) };
        current.push(bout);
        result.push(bout);
      }
      if (prefix !== 'C') previous = current;
    }
    return result;
  }

  function feedName(bout, loser) {
    if (!bout.winner) return null;
    return loser ? bout.names.find(name => name !== bout.winner) : bout.winner;
  }

  function node(tag, className, text) {
    const element = document.createElement(tag);
    if (className) element.className = className;
    if (text != null) element.textContent = text;
    return element;
  }

  function status(bout) {
    if (bout.state === 'done') return 'Completed';
    if (bout.state === 'review') return 'Result under review';
    if (bout.state === 'live') return 'In progress';
    if (!bout.names.every(Boolean)) return 'Awaiting pairing';
    if (bout.scheduledDeck) return 'On deck after the opening round';
    if (bout.held) return 'Scheduled later';
    const place = bout.queuePosition === 1 ? 'On deck' : bout.queuePosition ? 'Queue ' + bout.queuePosition : 'Ready';
    return bout.parked ? place + ' · Paused' : place;
  }

  function participant(bout, side) {
    return displayName(bout.names[side]) || (bout.round === 0.5 ? 'Loser of ' : 'Winner of ') + bout.feeds[side];
  }

  function fighterRow(bout, side) {
    const row = node('span', bout.names[side] ? 'dl-name' : 'dl-name dl-unresolved');
    const color = side === 0 ? 'Red' : 'White';
    row.append(node('small', 'dl-side dl-' + color.toLowerCase(), color),
      node('span', '', participant(bout, side)));
    return row;
  }

  function summary(bout) {
    if (bout.state === 'done') {
      const result = bout.winner ? displayName(bout.winner) + ' won' : 'No confirmed winner';
      return bout.score ? result + ' · ' + bout.score : result;
    }
    return bout.score || '';
  }

  // The caller supplies only the remaining eligible bouts of one court and round.
  function callFrom(order, chosenId) {
    const start = order.indexOf(chosenId);
    return start < 0 ? [] : order.slice(start).concat(order.slice(0, start));
  }

  function reportingOrder(round) {
    if (!round.some(b => b.queuePosition)) return round;
    function rank(b) {
      if (b.state === 'done') return -2;
      if (b.state === 'live') return -1;
      return b.queuePosition ?? Infinity;
    }
    return round.slice().sort((a,b) => a.court.localeCompare(b.court) || rank(a)-rank(b) || a.index-b.index);
  }

  function reporting(bouts, ui) {
    const list = node('div', 'dl-report');
    Array.from(new Set(bouts.map(b => b.round))).forEach(index => {
      const round = index === 0.5 ? 'Consolation' : rounds[index];
      const group = node('section');
      group.append(node('h4', '', round));
      const entries = node('ol');
      for (const bout of reportingOrder(bouts.filter(b => b.round === index))) {
        const li = node('li');
        const pair = node('span', 'dl-pair');
        pair.append(fighterRow(bout, 0), fighterRow(bout, 1));
        li.append(node('b', 'dl-id', bout.id), pair,
          node('span', 'dl-meta', 'Court ' + bout.court + ' · ' + status(bout)));
        if (summary(bout)) li.append(node('small', 'dl-result', summary(bout)));
        const action = ui.actions.get(bout.id);
        if (action) {
          const button = node('button', 'dl-call', action.label);
          button.type = 'button';
          button.setAttribute('aria-label', action.label + ' · ' + bout.id + ' · Court ' + bout.court);
          button.onclick = () => ui.actions.get(bout.id)?.run();
          li.append(button);
        }
        entries.append(li);
      }
      group.append(entries);
      list.append(group);
    });
    return list;
  }

  function ladder(bouts, finalSide) {
    const scroll = node('div', 'dl-scroll');
    scroll.tabIndex = 0;
    scroll.setAttribute('role', 'region');
    const firstSide = finalSide === 'right' ? 'left' : 'right';
    scroll.setAttribute('aria-label', 'Elimination ladder. Round of 16 on the ' + firstSide + ', final on the ' + finalSide + '. Scroll horizontally to see all rounds.');
    const grid = node('div', 'dl-grid dl-final-' + finalSide);
    bouts.forEach(bout => {
      const column = finalSide === 'right' ? 1 + bout.round : 4 - bout.round;
      const span = 2 ** (bout.round + 1);
      if (bout.index === 0) {
        const title = node('h4', 'dl-heading', rounds[bout.round]);
        title.style.gridColumn = column;
        title.style.gridRow = 1;
        grid.append(title);
      }
      const slot = node('div', 'dl-slot');
      slot.style.gridColumn = column;
      slot.style.gridRow = (2 + bout.index * span) + ' / span ' + span;
      if (bout.round !== 3) slot.classList.add(bout.index % 2 ? 'dl-lower' : 'dl-upper');
      const card = node('article', bout.names.every(Boolean) ? 'dl-card' : 'dl-card dl-incomplete');
      if (bout.round > 0) card.classList.add('dl-fed');
      card.setAttribute('aria-label', rounds[bout.round] + ' · ' + bout.id);
      card.append(node('b', 'dl-card-meta', bout.id + ' · Court ' + bout.court + ' · ' + status(bout)));
      for (let side = 0; side < 2; side++) {
        const fighter = fighterRow(bout, side);
        if (bout.winner && bout.names[side] === bout.winner) fighter.append(node('small', 'dl-win', 'won'));
        card.append(fighter);
      }
      if (bout.score) card.append(node('small', '', bout.score + ' (red–white)'));
      slot.append(card);
      grid.append(slot);
    });
    scroll.append(grid);
    return scroll;
  }

  function render(container, overrides = {}, options = {}) {
    let ui = views.get(container);
    if (!ui || ui.bar.parentNode !== container) {
      const bar = node('div', 'dl-controls'), panel = node('div', 'dl-panel');
      const buttons = {};
      ui = { bar, panel, buttons, view: ui?.view || (options.view === 'ladder' ? 'ladder' : 'reporting'),
        signature: null, scrollLeft: ui?.scrollLeft ?? null, finalSide: ui?.finalSide ?? preferredSide };
      views.set(container, ui);
      for (const [key, text] of Object.entries({reporting:'Reporting order', ladder:'Elimination ladder'})) {
        const button = node('button', '', text);
        button.type = 'button';
        button.onclick = () => {
          if (ui.view !== key) { ui.view = key; draw(ui); }
        };
        buttons[key] = button;
        bar.append(button);
      }
      const direction = node('label', 'dl-direction', 'Final position ');
      const select = node('select');
      for (const [value, text] of [['right', 'Right'], ['left', 'Left']]) {
        const option = node('option', '', text);
        option.value = value;
        select.append(option);
      }
      select.value = ui.finalSide;
      select.onchange = () => {
        preferredSide = ui.finalSide = select.value;
        try { globalThis.localStorage.setItem(directionKey, preferredSide); } catch { /* Keep the choice for this page. */ }
        draw(ui, true);
      };
      direction.append(select);
      bar.append(direction);
      ui.direction = direction;
      container.replaceChildren(bar, panel);
    }
    const bouts = matches(overrides, options);
    ui.actions = new Map();
    for (const bout of bouts) {
      const action = options.actionFor?.(bout);
      if (action) ui.actions.set(bout.id, action);
    }
    const signature = JSON.stringify([bouts, Array.from(ui.actions, ([id, action]) => [id, action.label])]);
    if (ui.signature === signature) return;
    ui.bouts = bouts;
    ui.signature = signature;
    draw(ui);
  }

  function draw(ui, directionChanged = false) {
    const oldScroll = ui.panel.querySelector('.dl-scroll');
    const hadFocus = oldScroll && document.activeElement === oldScroll;
    if (directionChanged) ui.scrollLeft = null;
    else if (oldScroll) ui.scrollLeft = oldScroll.scrollLeft;
    ui.direction.hidden = ui.view !== 'ladder';
    for (const [key, button] of Object.entries(ui.buttons)) button.setAttribute('aria-pressed', String(key === ui.view));
    if (ui.view === 'reporting') {
      ui.panel.replaceChildren(reporting(ui.bouts, ui));
    } else {
      const scroll = ladder(ui.bouts.filter(b => b.round !== 0.5), ui.finalSide);
      ui.panel.replaceChildren(scroll);
      // Begin at the entrants on narrow screens. Reuse the reader’s position on updates.
      scroll.scrollLeft = ui.scrollLeft ?? (ui.finalSide === 'right' ? 0 : scroll.scrollWidth);
      if (hadFocus) scroll.focus({preventScroll:true});
    }
  }

  return { feedName, matches, render, dojoCode, displayName, callFrom, reportingOrder };
})();
