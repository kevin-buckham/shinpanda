// Resolve each slot against the actual pairing on its scorecard, in reporting order.
globalThis.WhiteboardProjection = (() => {
  function poolTable(label, names, matches, resultOf) {
    const table = new Map(names.map(name => [name, {name, played:0, w:0, d:0, l:0, points:0, ippon:0}]));
    let completed = 0;
    for (const match of matches) {
      const result = resultOf(match.id);
      if (!result) continue;
      completed++;
      for (const side of ['red', 'white']) {
        const row = table.get(match[side]);
        row.played++;
        if (result.winner === side) { row.w++; row.points += 3; }
        else if (result.winner === 'draw') { row.d++; row.points++; }
        else row.l++;
        row.ippon += result[side + 'Points'] || 0;
      }
    }
    const rows = [...table.values()].sort((a,b) => b.points - a.points || b.ippon - a.ippon);
    rows.forEach((row,i) => {
      const previous = rows[i-1];
      row.rank = previous && previous.points === row.points && previous.ippon === row.ippon ? previous.rank : i+1;
    });
    return {label, rows, complete:completed === matches.length && matches.length > 0};
  }
  function pools(plan) {
    const group = label => plan.bouts.filter(b => b.stage.split(' · ')[0] === label);
    if (plan.pools.length) {
      const opening = plan.bouts.some(b => b.stage.startsWith('Opening pool'));
      return plan.pools.map((names,i) => {
        const label = opening ? 'Opening pool' : 'Pool ' + (i+1);
        return {label,names,matches:group(label)};
      });
    }
    const matches = group('Round robin');
    return matches.length ? [{label:'Round robin',names:[...new Set(matches.flatMap(b => [b.red,b.white]))],matches}] : [];
  }
  function standings(plan, resolved) {
    const results = new Map(plan.bouts.map((b,i) => [b.id,resolved[i].result]));
    return pools(plan).map(({label,names,matches}) => poolTable(label,names,matches,id => results.get(id)));
  }
  function resolve(plan, getResult, getDecision = () => null) {
    const byId = new Map();
    const ranks = new Map();
    const groupPools = pools(plan);
    function rankPool(poolIndex) {
      if (ranks.has(poolIndex)) return ranks.get(poolIndex);
      const {label,names,matches} = groupPools[poolIndex];
      const {complete,rows:sorted} = poolTable(label,names,matches,id => byId.get(id)?.result);
      if (!complete) return [];
      const standings = sorted.map((row,i) => {
        const tied = sorted.filter(other => other.points === row.points && other.ippon === row.ippon);
        if (tied.length === 1) return {name:row.name};
        const candidates = tied.map(other => other.name);
        const decision = getDecision(poolIndex,i+1,candidates);
        return {name:candidates.includes(decision) ? decision : null, candidates, rank:i+1, poolIndex};
      });
      ranks.set(poolIndex,standings);
      return standings;
    }
    function slot(label, direct) {
      if (direct) return {name:label};
      const feed = /^(Winner|Loser) of (B[0-9]+)$/.exec(label);
      if (feed) {
        const source = byId.get(feed[2]);
        const side = source?.result?.winner;
        if (side !== 'red' && side !== 'white') return {};
        return {name:source[feed[1] === 'Winner' ? side : side === 'red' ? 'white' : 'red']};
      }
      const pool = /^(\d+)(?:st|nd|rd|th) in (?:Pool (\d+)|opening pool)$/.exec(label);
      return pool ? rankPool(pool[2] ? Number(pool[2])-1 : 0)[Number(pool[1])-1] || {} : {};
    }
    return plan.bouts.map(bout => {
      const red = slot(bout.red,bout.redDirect), white = slot(bout.white,bout.whiteDirect);
      const final = bout.resetAfter && byId.get(bout.resetAfter)?.result;
      const skip = Boolean(final && final.winner === 'red');
      const waiting = Boolean(bout.resetAfter && !final);
      const ready = red.name && white.name && !waiting && !skip;
      const saved = ready ? getResult(bout.id,red.name,white.name) : null;
      const result = saved && saved.red === red.name && saved.white === white.name && ['red','white','draw'].includes(saved.winner) ? saved : null;
      const row = {
        red:red.name || bout.red, white:white.name || bout.white,
        redDirect:Boolean(red.name && !waiting && !skip), whiteDirect:Boolean(white.name && !waiting && !skip),
        result, skip, conditional:Boolean(bout.resetAfter), redTie:red.candidates ? red : null, whiteTie:white.candidates ? white : null,
      };
      byId.set(bout.id,row);
      return row;
    });
  }
  return {resolve,standings};
})();
