export const formats = {
  "round-robin": "Round robin",
  "opening-split": "Opening pairs, championship and consolation",
  single: "Single elimination",
  team: "Five-a-side training",
};

export const defaultTiming = {
  minutes: 2,
  change: 1,
  setup: 15,
  rotations: 10,
  delays: 10,
  discussion: 10,
  budget: 120,
};

export function boutCount(format, n) {
  if (n < 2) return 0;
  if (format === "round-robin") return (n * (n - 1)) / 2;
  if (format === "single") return n - 1;
  if (format === "opening-split") {
    const opening = n % 2 === 0 ? n / 2 : (n - 3) / 2 + 3;
    return opening + n - 2;
  }
  return 5;
}

export function courtMinutes(count, timing) {
  return (
    count * (+timing.minutes + +timing.change) +
    +timing.setup +
    +timing.rotations +
    +timing.delays +
    +timing.discussion
  );
}

export function displayName(person) {
  return person.displayName || person.name;
}

export function entrantLabel(person, roster) {
  const name = displayName(person);
  const peers = roster.filter((p) => displayName(p) === name);
  if (peers.length === 1) return name;
  const same = peers.filter(
    (p) => p.group === person.group && p.dojo === person.dojo,
  );
  const parts = [name, person.group, person.dojo];
  if (same.length > 1)
    parts.push("#" + (same.findIndex((p) => p.id === person.id) + 1));
  return parts.filter(Boolean).join(" · ");
}

// A saved draw keeps its actual bout count when competitors later move or withdraw.
export function divisionPlan(session) {
  const timing = { ...defaultTiming, ...session.timing };
  const activities = session.activities || [];
  const divisions = session.divisions || [
    { group: "Juniors" },
    { group: "Adults" },
  ];
  const rows = divisions.map(({ group, minutes, format: plannedFormat }) => {
    const entrants = (session.roster || []).filter(
      (p) => p.group === group && p.status !== "withdrawn",
    );
    const saved = activities.find(
      (a) => a.group === group && a.format !== "team",
    );
    const format =
      saved?.format ||
      plannedFormat ||
      (group === "Adults" ? "opening-split" : "round-robin");
    const count = saved?.count ?? boutCount(format, entrants.length);
    const duration = minutes || timing.minutes;
    return {
      group,
      entrants,
      saved,
      format,
      count,
      duration,
      override: minutes || 0,
      court: count * (duration + timing.change),
    };
  });
  const teams = activities.filter((a) => a.format === "team");
  const teamBouts = teams.reduce((sum, a) => sum + a.count, 0);
  const bouts = rows.reduce((sum, r) => sum + r.count, teamBouts);
  const minutes = rows.reduce(
    (sum, r) => sum + r.court,
    courtMinutes(teamBouts, timing),
  );
  return { rows, teams, bouts, minutes, timing };
}
