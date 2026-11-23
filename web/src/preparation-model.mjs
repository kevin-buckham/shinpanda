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

export function entrantLabel(person, roster) {
  const peers = roster.filter((p) => p.name === person.name);
  if (peers.length === 1) return person.name;
  const same = peers.filter(
    (p) => p.group === person.group && p.dojo === person.dojo,
  );
  const parts = [person.name, person.group, person.dojo];
  if (same.length > 1)
    parts.push("#" + (same.findIndex((p) => p.id === person.id) + 1));
  return parts.filter(Boolean).join(" · ");
}
