(() => {
  "use strict";

  const formats = [
    { id: "round-robin", label: "Round robin" },
    { id: "single-elimination", label: "Single elimination" },
    { id: "opening-split", label: "Opening round + consolation" },
    { id: "pools-knockout", label: "Pools then knockout" },
    { id: "double-elimination", label: "Double elimination" },
  ];

  function plan(names, format, options = {}) {
    if (!formats.some(item => item.id === format)) throw new RangeError("Unknown individual format");
    const entrants = names.map(name => ({ name }));
    const n = entrants.length;
    const bouts = [];
    const notes = [];
    const pools = [];
    const previewOnly = format === "double-elimination";

    function bout(stage, red, white) {
      const id = `B${bouts.length + 1}`;
      bouts.push({
        id, stage,
        red: red.name ?? red, white: white.name ?? white,
        redDirect: typeof red === "object", whiteDirect: typeof white === "object",
      });
      return id;
    }

    function roundRobin(field, stage) {
      const ring = field.slice();
      if (ring.length % 2) ring.push(null);
      for (let round = 1; round < ring.length; round++) {
        for (let i = 0; i < ring.length / 2; i++) {
          const a = ring[i], b = ring[ring.length - 1 - i];
          if (a !== null && b !== null) {
            const swap = i === 0 ? round % 2 === 0 : i % 2 === 0;
            bout(`${stage} · Round ${round}`, swap ? b : a, swap ? a : b);
          }
        }
        ring.splice(1, 0, ring.pop());
      }
    }

    function seedPositions(size) {
      // Standard seed positions distribute opening byes across the bracket.
      let seeds = [1];
      while (seeds.length < size) {
        const sum = seeds.length * 2 + 1;
        seeds = seeds.flatMap(seed => [seed, sum - seed]);
      }
      return seeds;
    }

    function knockout(field, stage) {
      let slots = seedPositions(field.length).map(seed => field[seed - 1]);
      while (slots.length > 1) {
        const next = [];
        const round = ({2:"Final",4:"Semifinals",8:"Quarterfinals"})[slots.length] || `Round of ${slots.length}`;
        for (let i = 0; i < slots.length; i += 2) {
          const [a,b] = [slots[i], slots[i+1]];
          next.push(a && b ? `Winner of ${bout(`${stage} · ${round}`,a,b)}` : a || b);
        }
        slots = next;
      }
    }

    if (previewOnly) {
      if (globalThis.WhiteboardDouble) return globalThis.WhiteboardDouble.plan(names);
      const minBouts = Math.max(0, 2*n - 2);
      notes.push("Count preview only. A challenger from the lower bracket must beat the undefeated finalist twice. The second final adds one bout.");
      return { minBouts, maxBouts: minBouts + Number(n >= 2), bouts, notes, pools, previewOnly };
    }

    if (format === "round-robin") roundRobin(entrants, "Round robin");
    if (format === "single-elimination") knockout(entrants, "Main");
    if (format === "opening-split" && n >= 2) {
      const main = [], consolation = [];
      const paired = n % 2 ? n - 3 : n;
      for (let i = 0; i < paired; i += 2) {
        const id = bout("Opening pairs", entrants[i], entrants[i+1]);
        main.push(`Winner of ${id}`);
        consolation.push(`Loser of ${id}`);
      }
      if (paired < n) {
        const pool = entrants.slice(paired);
        pools.push(pool);
        roundRobin(pool, "Opening pool");
        main.push("1st in opening pool");
        consolation.push("2nd in opening pool", "3rd in opening pool");
        notes.push("With an odd field, the last three entrants each have two bouts in an opening pool. First place joins the main bracket. Second and third join consolation. Resolve tied ranks before advancing.");
      }
      knockout(consolation, "Consolation");
      knockout(main, "Main");
      notes.push(n >= 4 ? "Everyone gets at least two bouts. Consolation has its own winner." :
        "This small field has too few entrants for two full ladders.");
    }
    if (format === "pools-knockout" && n > 0) {
      const requested = Number(options.poolCount);
      const count = Math.max(1, Math.min(Math.floor(n / 2), Number.isInteger(requested) && requested > 0 ? requested : Math.round(n / 3)));
      const qualifiers = Number(options.qualifiers) === 2 && n >= 2 ? 2 : 1;
      for (let i = 0; i < count; i++) pools.push([]);
      entrants.forEach((entrant,i) => pools[i % count].push(entrant));
      pools.forEach((field,i) => roundRobin(field,`Pool ${i+1}`));
      const seeds = pools.map((_,i) => `1st in Pool ${i+1}`);
      if (qualifiers === 2) {
        const positions = seedPositions(count * 2);
        const halves = [positions.slice(0, positions.length / 2), positions.slice(positions.length / 2)];
        halves.forEach((half, side) => {
          const winnersAcross = halves[1-side].filter(rank => rank <= count);
          const runnerSlots = half.filter(rank => rank > count && rank <= count * 2);
          runnerSlots.forEach((rank, i) => { seeds[rank - 1] = `2nd in Pool ${winnersAcross[i]}`; });
        });
      }
      knockout(seeds, "Knockout");
      if (count === 1 && qualifiers === 1) {
        notes.push("The pool standings decide first place. Resolve a tie for first at the table.");
      } else {
        notes.push(`Top ${qualifiers} from each pool advance. Resolve tied qualifying ranks before the knockout.`);
      }
    }
    return { minBouts:bouts.length, maxBouts:bouts.length, bouts, notes, pools: pools.map(pool => pool.map(entrant => entrant.name)), previewOnly };
  }

  globalThis.WhiteboardFormats = { formats, plan };
})();
