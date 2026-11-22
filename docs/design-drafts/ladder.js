// The two views share one draw. A feeder contributes a name only after a confirmed win.
globalThis.DraftLadder = (() => {
  const rounds = ['Round of 16', 'Quarterfinals', 'Semifinals', 'Final'];
  const entrants = [
    ['Nao Sato', 'Rei Hara'], ['Aya Kubo', 'Emi Kato'],
    ['Tomoe Imai', 'Aki Mori'], ['Ren Ito', 'Riku Seki'],
    ['Yui Noda', 'Rin Hori'], ['Mao Ota', 'Haru Ono'],
    ['Sora Abe', 'Tomo Arai'], ['Yuki Mita', 'Kai Ueda'],
  ];
  const firstWinners = [0, 1, 1, 0, 0, 1, 0, 1];
  const views = new WeakMap();

  function matches(overrides = {}) {
    const result = [];
    let previous = [];
    for (const [round, prefix] of ['R', 'Q', 'S', 'F'].entries()) {
      const current = [];
      for (let index = 0; index < 8 / 2 ** round; index++) {
        const id = round === 3 ? 'F' : prefix + (index + 1);
        const feeds = previous.slice(index * 2, index * 2 + 2);
        let names = round === 0 ? entrants[index].slice() : feeds.map(bout => bout.winner);
        const data = overrides[id] || {};
        const court = data.court ?? (round < 2 ? 'A' : 'C');
        let state = 'pending', winner = null, score = '';
        if (round === 0) {
          state = 'done';
          winner = names[firstWinners[index]];
          score = firstWinners[index] === 0 ? '2–0' : '0–2';
        } else if (id === 'Q1') {
          state = 'live';
        } else if (id === 'Q2') {
          state = 'done';
          winner = 'Aki Mori';
          score = '1–0';
        }
        state = data.state ?? state;
        if ((state === 'live' || state === 'done') && Array.isArray(data.names) &&
            data.names.length === 2 && data.names.every(name => typeof name === 'string' && name.trim())) {
          names = data.names.slice();
        }
        if (Object.hasOwn(data, 'winner')) {
          if (data.winner !== winner) score = '';
          winner = data.winner;
        }
        if (state !== 'done' || !names.every(Boolean) || !names.includes(winner)) winner = null;
        if (state !== 'done' || (id === 'Q2' && !winner)) score = '';
        const bout = { id, round, index, court, state, winner, score: data.score ?? score,
          names, feeds: feeds.map(bout => bout.id) };
        current.push(bout);
        result.push(bout);
      }
      previous = current;
    }
    return result;
  }

  function node(tag, className, text) {
    const element = document.createElement(tag);
    if (className) element.className = className;
    if (text != null) element.textContent = text;
    return element;
  }

  function status(bout) {
    if (bout.state === 'done') return 'Completed';
    if (bout.state === 'live') return 'Fighting';
    return bout.names.every(Boolean) ? 'Ready' : 'Awaiting pairing';
  }

  function participant(bout, side) {
    return bout.names[side] || 'Winner of ' + bout.feeds[side];
  }

  function fighterRow(bout, side) {
    const row = node('span', 'dl-name');
    const color = side === 0 ? 'Red' : 'White';
    row.append(node('small', 'dl-side dl-' + color.toLowerCase(), color),
      node('span', '', participant(bout, side)));
    return row;
  }

  function summary(bout) {
    if (bout.state === 'done') {
      const result = bout.winner ? bout.winner + ' won' : 'No confirmed winner';
      return bout.score ? result + ' · ' + bout.score : result;
    }
    return bout.score || '';
  }

  function reporting(bouts) {
    const list = node('div', 'dl-report');
    rounds.forEach((round, index) => {
      const group = node('section');
      group.append(node('h4', '', round));
      const entries = node('ol');
      for (const bout of bouts.filter(b => b.round === index)) {
        const li = node('li');
        const pair = node('span', 'dl-pair');
        pair.append(fighterRow(bout, 0), fighterRow(bout, 1));
        li.append(node('b', 'dl-id', bout.id), pair,
          node('span', 'dl-meta', 'Court ' + bout.court + ' · ' + status(bout)));
        if (summary(bout)) li.append(node('small', 'dl-result', summary(bout)));
        entries.append(li);
      }
      group.append(entries);
      list.append(group);
    });
    return list;
  }

  function ladder(bouts) {
    const scroll = node('div', 'dl-scroll');
    scroll.tabIndex = 0;
    scroll.setAttribute('role', 'region');
    scroll.setAttribute('aria-label', 'Elimination ladder. Round of 16 on the right, final on the left. Scroll horizontally to see all rounds.');
    const grid = node('div', 'dl-grid');
    bouts.forEach(bout => {
      const column = 4 - bout.round, span = 2 ** (bout.round + 1);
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
      const card = node('article', 'dl-card');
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
        signature: null, scrollLeft: ui?.scrollLeft ?? null };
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
      container.replaceChildren(bar, panel);
    }
    const bouts = matches(overrides);
    const signature = JSON.stringify(bouts);
    if (ui.signature === signature) return;
    ui.bouts = bouts;
    ui.signature = signature;
    draw(ui);
  }

  function draw(ui) {
    const oldScroll = ui.panel.querySelector('.dl-scroll');
    const hadFocus = oldScroll && document.activeElement === oldScroll;
    if (oldScroll) ui.scrollLeft = oldScroll.scrollLeft;
    for (const [key, button] of Object.entries(ui.buttons)) button.setAttribute('aria-pressed', String(key === ui.view));
    if (ui.view === 'reporting') {
      ui.panel.replaceChildren(reporting(ui.bouts));
    } else {
      const scroll = ladder(ui.bouts);
      ui.panel.replaceChildren(scroll);
      // Begin at the entrants on narrow screens. Reuse the reader’s position on updates.
      scroll.scrollLeft = ui.scrollLeft ?? scroll.scrollWidth;
      if (hadFocus) scroll.focus({preventScroll:true});
    }
  }

  return { matches, render };
})();
