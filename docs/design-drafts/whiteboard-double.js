// Each entrant leaves the lower bracket on their second loss. Empty slots advance as byes.
globalThis.WhiteboardDouble = (() => {
  function plan(names) {
    const bouts = [];
    function match(red, white, stage) {
      if (!red || !white) return { winner: red || white, loser: null };
      const id = 'B' + (bouts.length + 1);
      bouts.push({id, stage, red: red.label, white: white.label, redDirect: red.direct, whiteDirect: white.direct});
      return {
        winner: {label: 'Winner of ' + id, direct: false},
        loser: {label: 'Loser of ' + id, direct: false},
      };
    }
    function round(slots, stage) {
      const winners = [], losers = [];
      for (let i = 0; i < slots.length; i += 2) {
        const {winner, loser} = match(slots[i], slots[i + 1], stage);
        winners.push(winner);
        losers.push(loser);
      }
      return {winners, losers};
    }

    if (names.length >= 2) {
      let seeds = [1];
      while (seeds.length < names.length) {
        const width = seeds.length * 2;
        seeds = seeds.flatMap(seed => [seed, width + 1 - seed]);
      }
      let upper = seeds.map(seed => seed <= names.length ? {label: names[seed-1], direct:true} : null);
      let lower;
      let roundNumber = 1;
      while (upper.length > 1) {
        const {winners, losers} = round(upper, 'Upper bracket · Round ' + roundNumber);
        if (roundNumber === 1) {
          lower = losers;
        } else {
          lower = round(lower, 'Lower bracket · Elimination').winners;
          const incoming = losers.slice().reverse();
          lower = lower.map((survivor, i) => match(survivor, incoming[i], 'Lower bracket · Crossover').winner);
        }
        upper = winners;
        roundNumber++;
      }
      match(upper[0], lower[0], 'Grand final');
      const finalId = bouts.at(-1).id;
      match(upper[0], lower[0], 'Second final · If required');
      bouts.at(-1).resetAfter = finalId;
    }
    return {
      minBouts: Math.max(0, bouts.length - 1), maxBouts: bouts.length, bouts, pools: [], previewOnly: false,
      notes: ['One loss sends a competitor to the lower bracket. Its winner can still win the division. If they win the grand final, both finalists have one loss and play a deciding bout.'],
    };
  }
  return {plan};
})();
