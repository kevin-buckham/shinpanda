// Shared by the local design drafts. Strike IDs stay the same in either notation.
globalThis.DraftScoring = (() => {
  const symbols = {
    men: ['M', 'メ'], kote: ['K', 'コ'], do: ['D', 'ド'], tsuki: ['T', 'ツ'],
    hansoku: ['△', '△'], penalty: ['H', '反'],
  };

  function symbol(type, kana) {
    return symbols[type][kana ? 1 : 0];
  }

  function suggestedResult(red, white, redOutcome, whiteOutcome) {
    if (red === white) return '';
    return red > white ? redOutcome : whiteOutcome;
  }

  function marks(events, circleRule = 'side') {
    const scored = new Set();
    function recordPoint(side) {
      const first = circleRule === 'bout' ? scored.size === 0 : !scored.has(side);
      scored.add(side);
      return first;
    }
    const penalties = { red: 0, white: 0 };
    return events.map(({ side, type, voided }) => {
      const mark = { first: false, awardSide: null, awardFirst: false };
      if (voided) return mark;
      if (type === 'hansoku') {
        penalties[side]++;
        if (penalties[side] % 2 === 0) {
          mark.awardSide = side === 'red' ? 'white' : 'red';
          mark.awardFirst = recordPoint(mark.awardSide);
        }
      } else {
        mark.first = recordPoint(side);
      }
      return mark;
    });
  }

  function scoreline(events, circleRule) {
    const points = [];
    const hansoku = { red: false, white: false };
    const annotations = marks(events, circleRule);
    events.forEach(({ side, type, voided }, index) => {
      if (voided) return;
      const { first, awardSide, awardFirst } = annotations[index];
      if (type === 'hansoku') {
        hansoku[side] = awardSide === null;
        if (awardSide) points.push({ side: awardSide, type: 'penalty', first: awardFirst });
      } else {
        points.push({ side, type, first });
      }
    });
    return { points, hansoku };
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

  function validTiming(regulation, encho, policy) {
    return (policy === 'single' || policy === 'unlimited') && [regulation, encho].every(value => Number.isSafeInteger(value) && value > 0);
  }

  const pulsePanels = new WeakMap();

  function clock(seconds = 180, now = () => performance.now(), extension = seconds, division = null, policy = 'unlimited') {
    let elapsed = 0, startedAt = null, used = false;
    let enchoNumber = 0, firstEnchoMark = null;
    function duration() { return enchoNumber ? extension : seconds; }
    function elapsedMs() {
      if (startedAt === null) return elapsed;
      return Math.min(duration() * 1000, elapsed + Math.max(0, now() - startedAt));
    }
    function remainingMs() { return Math.max(0, duration() * 1000 - elapsedMs()); }
    function clearPeriod(timer) {
      elapsed = 0;
      startedAt = null;
      used = false;
      pulsePanels.delete(timer);
    }
    return {
      division,
      get initialSeconds() { return duration(); },
      get regulationSeconds() { return seconds; },
      get enchoPolicy() { return policy; },
      get enchoSeconds() { return extension; },
      get enchoNumber() { return enchoNumber; },
      get period() { return enchoNumber ? 'encho' : 'regulation'; },
      remaining: () => Math.ceil(remainingMs() / 1000),
      running: () => startedAt !== null && remainingMs() > 0,
      used: () => used,
      start() {
        if (startedAt === null && remainingMs() > 0) {
          startedAt = now();
          used = true;
        }
      },
      stop() {
        elapsed = elapsedMs();
        startedAt = null;
      },
      reset() {
        if (!used || this.running()) return false;
        clearPeriod(this);
        return true;
      },
      configure(regulation, encho, nextPolicy = policy) {
        if (!validTiming(regulation, encho, nextPolicy) || this.running()) return false;
        this.stop();
        seconds = regulation;
        extension = encho;
        policy = nextPolicy;
        if (remainingMs() > 0) pulsePanels.delete(this);
        return true;
      },
      prepareEncho(markCount) {
        if (!Number.isSafeInteger(markCount) || markCount < 0 || this.running()) return false;
        if (firstEnchoMark === null) firstEnchoMark = markCount;
        enchoNumber++;
        clearPeriod(this);
        return true;
      },
      atPointLimit(events, pointsToWin = 2) {
        if (atPointLimit(events, pointsToWin)) return true;
        if (firstEnchoMark === null) return false;
        const annotations = marks(events);
        return events.some((event, index) => index >= firstEnchoMark && !event.voided &&
          (event.type !== 'hansoku' || annotations[index].awardSide));
      },
    };
  }

  function divisionTiming(id, label, regulation, encho, policy = 'unlimited') {
    return {
      id, label,
      get regulationSeconds() { return regulation; },
      get enchoPolicy() { return policy; },
      get enchoSeconds() { return encho; },
      configure(seconds, extension, nextPolicy = policy) {
        if (!validTiming(seconds, extension, nextPolicy)) return false;
        regulation = seconds;
        encho = extension;
        policy = nextPolicy;
        return true;
      },
      createClock(now) { return clock(regulation, now, encho, this, policy); },
    };
  }

  const divisions = [
    divisionTiming('open', '1–2 dan', 180, 120, 'single'),
    divisionTiming('junior', 'Junior kyu', 120, 60),
    divisionTiming('teams', 'Open teams', 180, 120),
    divisionTiming('dan3', '3 dan', 180, 180),
    divisionTiming('dan4plus', '4 dan+', 180, 180),
    divisionTiming('womens', 'Women’s open', 180, 180),
    divisionTiming('nonbogu', 'Non-bogu', 120, 60),
  ];

  function paintClock(panel, timer) {
    if (!timer) {
      delete panel.dataset.clockState;
      delete panel.dataset.expiryPulse;
      return;
    }
    const state = clockStatus(timer);
    panel.dataset.clockState = state;
    if (state === 'Time expired') {
      if (!pulsePanels.has(timer)) {
        panel.dataset.expiryPulse = 'true';
        pulsePanels.set(timer, panel);
      } else if (pulsePanels.get(timer) !== panel) {
        delete panel.dataset.expiryPulse;
      }
    } else {
      delete panel.dataset.expiryPulse;
    }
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

  return { symbol, suggestedResult, marks, scoreline, atPointLimit, clock, divisions, paintClock, clockStatus, formatTime, expiryCall };
})();
