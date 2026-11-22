// Shared by the local design drafts. Strike IDs stay the same in either notation.
globalThis.DraftScoring = (() => {
  const symbols = {
    men: ['M', 'メ'], kote: ['K', 'コ'], do: ['D', 'ド'], tsuki: ['T', 'ツ'],
    hansoku: ['△', '△'], penalty: ['H', '反'],
  };

  function symbol(type, kana) {
    return symbols[type][kana ? 1 : 0];
  }

  function marks(events) {
    const scored = new Set();
    const penalties = { red: 0, white: 0 };
    return events.map(({ side, type, voided }) => {
      const mark = { first: false, awardSide: null, awardFirst: false };
      if (voided) return mark;
      if (type === 'hansoku') {
        penalties[side]++;
        if (penalties[side] % 2 === 0) {
          mark.awardSide = side === 'red' ? 'white' : 'red';
          mark.awardFirst = !scored.has(mark.awardSide);
          scored.add(mark.awardSide);
        }
      } else {
        mark.first = !scored.has(side);
        scored.add(side);
      }
      return mark;
    });
  }

  function atPointLimit(events, pointsToWin = 2) {
    const totals = { red: 0, white: 0 };
    const annotations = marks(events);
    return events.some(({ side, type, voided }, i) => {
      if (voided) return false;
      const scoringSide = type === 'hansoku' ? annotations[i].awardSide : side;
      if (!scoringSide) return false;
      totals[scoringSide]++;
      return totals[scoringSide] >= pointsToWin;
    });
  }

  function clock(seconds = 180, now = () => performance.now()) {
    let left = seconds * 1000;
    let startedAt = null;
    let used = false;
    function remainingMs() {
      return startedAt === null ? left : Math.max(0, left - (now() - startedAt));
    }
    return {
      initialSeconds: seconds,
      remaining: () => Math.ceil(remainingMs() / 1000),
      running: () => startedAt !== null && remainingMs() > 0,
      used: () => used,
      start() {
        if (startedAt === null && left > 0) {
          startedAt = now();
          used = true;
        }
      },
      stop() {
        left = remainingMs();
        startedAt = null;
      },
      reset() {
        if (!used || this.running()) return false;
        left = seconds * 1000;
        used = false;
        startedAt = null;
        return true;
      },
    };
  }

  function clockStatus(timer) {
    if (timer.remaining() === 0) return 'Time expired';
    if (timer.running()) return 'Running';
    return timer.used() ? 'Clock stopped' : 'Ready';
  }

  function formatTime(seconds) {
    return Math.floor(seconds / 60) + ':' + String(seconds % 60).padStart(2, '0');
  }

  function expiryCall(kana) {
    return kana ? '“時間です！” (Jikan desu!)' : '“TIME!”';
  }

  return { symbol, marks, atPointLimit, clock, clockStatus, formatTime, expiryCall };
})();
