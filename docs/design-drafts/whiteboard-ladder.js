// Bout positions and paths come from the selected format's planned feeds.
globalThis.WhiteboardLadder = (() => {
  const sides = ['red', 'white'];
  const observers = new WeakMap();
  function element(tag, cls, text) {
    const node = document.createElement(tag);
    node.className = cls;
    if (text != null) node.textContent = text;
    return node;
  }
  function lane(stage) {
    if (stage.startsWith('Upper')) return 'Upper bracket';
    if (stage.startsWith('Lower')) return 'Lower bracket';
    if (/^(Grand|Second) final/.test(stage)) return 'Grand final';
    return stage.split(' · ')[0];
  }
  function render(host, plan, projected, onOpen, format) {
    observers.get(host)?.disconnect();
    host.replaceChildren();
    const nodes = new Map(), edges = [], groups = new Map();
    plan.bouts.forEach((bout, index) => {
      if (/^(?:Pool \d+|Opening pool|Round robin) ·/.test(bout.stage)) return;
      const node = {bout, row:projected[index], group:lane(bout.stage), depth:0, outgoing:[]};
      function connect(source, kind, side) {
        if (!source) return;
        node.depth = Math.max(node.depth, source.depth + 1);
        const edge = {source, target:node, kind, side};
        edges.push(edge);
        source.outgoing.push(edge);
      }
      if (bout.resetAfter) connect(nodes.get(bout.resetAfter), 'Reset', null);
      else for (const side of sides) {
        if (bout[side+'Direct']) continue;
        const feed = /^(Winner|Loser) of (B\d+)$/.exec(bout[side]);
        if (feed) connect(nodes.get(feed[2]), feed[1], side);
      }
      nodes.set(bout.id,node);
      if (!groups.has(node.group)) groups.set(node.group, new Map());
      const cols = groups.get(node.group);
      if (!cols.has(node.depth)) cols.set(node.depth, []);
      cols.get(node.depth).push(node);
    });
    if (!nodes.size) {
      host.append(element('p','wl-empty',format === 'round-robin' ? 'Pool bouts are listed in reporting order.' : 'This field has no elimination bouts.'));
      return;
    }
    const scroll = element('div','dl-scroll wl-scroll');
    scroll.tabIndex = 0;
    scroll.setAttribute('role','region');
    scroll.setAttribute('aria-label','Elimination ladder, scroll horizontally to follow later bouts');
    const grid = element('div','wl-grid');
    const width = 1 + Math.max(...Array.from(nodes.values(), n => n.depth));
    grid.style.setProperty('--wl-cols',width);
    const svg = document.createElementNS('http://www.w3.org/2000/svg','svg');
    svg.setAttribute('aria-hidden','true');
    grid.append(svg);
    const laneOrder = ['Opening pairs','Upper bracket','Main','Knockout','Consolation','Lower bracket','Grand final'];
    let y = 1;
    for (const group of [...groups.keys()].sort((a,b) => laneOrder.indexOf(a)-laneOrder.indexOf(b))) {
      const cols = groups.get(group);
      const label = element('h4','wl-lane',group);
      label.style.gridArea = y + ' / 1 / auto / -1';
      grid.append(label);
      ++y;
      const height = Math.max(...Array.from(cols.values(), col => col.length));
      for (const [depth,col] of cols) col.forEach((node,i) => {
        const {bout,row} = node;
        const card = element('article','dl-card wl-card');
        const pending = !row.redDirect || !row.whiteDirect;
        if (pending) card.classList.add('dl-incomplete');
        card.dataset.lane = group;
        card.style.gridColumn = depth + 1;
        card.style.gridRow = y + Math.floor((i+.5)*height/col.length);
        card.append(element('small','dl-card-meta',bout.id+' · '+bout.stage));
        node.card = card;
        node.slots = {};
        for (const side of sides) {
          const slot = element('div','dl-name'+(row[side+'Direct']?'':' dl-unresolved'));
          const name = element('span','',row[side]);
          if (!bout[side+'Direct'] && row[side+'Direct']) name.title = bout[side];
          if (!bout[side+'Direct'] && row[side+'Direct'] && / in (?:Pool|opening pool)/.test(bout[side])) {
            name.append(element('small','wl-source',bout[side]));
          }
          if (row.result?.winner === side) name.append(element('span','dl-win','Winner'));
          slot.append(element('span','dl-side dl-'+side,side === 'red'?'Red':'White'),name);
          card.append(slot);
          node.slots[side] = slot;
        }
        for (const edge of node.outgoing) {
          const route = edge.kind === 'Reset' ? 'Lower finalist wins' : edge.kind;
          card.append(element('small','wl-route wl-'+edge.kind.toLowerCase(),route+' → '+edge.target.bout.id+' · '+edge.target.group));
        }
        if (row.skip) card.append(element('small','wl-muted','Second final unnecessary'));
        else if (!pending) {
          const open = element('button','wl-open',row.result?'View scorecard':'Score bout');
          open.type = 'button';
          open.onclick = () => onOpen(bout,row);
          card.append(open);
        }
        grid.append(card);
      });
      y += height;
    }
    scroll.append(grid);
    host.append(scroll);
    function draw() {
      const origin = grid.getBoundingClientRect();
      if (!origin.width) return;
      svg.replaceChildren();
      for (const {source,target,side,kind} of edges) {
        const a = source.card.getBoundingClientRect(), b = (side ? target.slots[side] : target.card).getBoundingClientRect();
        const x1 = a.right-origin.left, y1 = a.top+a.height/2-origin.top;
        const x2 = target.card.getBoundingClientRect().left-origin.left, y2 = b.top+b.height/2-origin.top;
        const bend = x2 - (kind === 'Loser' ? 11 : side === 'white' ? 21 : 29);
        const path = document.createElementNS(svg.namespaceURI,'path');
        path.setAttribute('d','M '+x1+' '+y1+' H '+bend+' V '+y2+' H '+x2);
        path.setAttribute('class','wl-'+kind.toLowerCase());
        svg.append(path);
      }
    }
    draw();
    const observer = new ResizeObserver(() => {
      if (!grid.isConnected) { observer.disconnect(); return; }
      draw();
    });
    observer.observe(grid);
    observers.set(host,observer);
  }
  return {render};
})();
