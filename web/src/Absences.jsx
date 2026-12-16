import React from 'react'

const policy = {
  'round-robin': 'Remove remaining calls and omit from pool standings.',
  single: 'Convert unfought bracket bouts into byes.',
  'opening-split': 'Convert unfought bouts to byes and omit from pool standings.',
  team: 'Skip unfought training positions.',
}

export default function Absences({ session, submit, people }) {
  return (session.absences || [])
    .filter((a) => people.some((p) => p.id === a.entrantID))
    .map(({ entrantID, group, ids, name }) => {
      const activity = session.activities?.find((a) => a.group === group)
      const rows = ids.map((id) => session.queue?.find((q) => q.id === id))
      const minutes =
        ids.length *
        ((session.divisions?.find((d) => d.group === group)?.minutes ||
          session.timing.minutes) +
          session.timing.change)
      return (
        <aside key={group + entrantID} className="absence-callout" role="region" aria-label="Revise withdrawn competitor schedule">
          <h4>
            {name} withdrawn · {ids.length} {ids.length === 1 ? 'bout' : 'bouts'} (−{minutes} min)
          </h4>
          <p className="muted">
            {policy[activity?.format]} Earlier bouts stay on record; no fusen
            (forfeit) is awarded.
          </p>
          <ul>
            {rows.map((row, i) => (
              <li key={ids[i]}>
                {row
                  ? [
                      row.label,
                      (row.red || row.redFeed) +
                        ' / ' +
                        (row.white || row.whiteFeed),
                    ].join(' · ')
                  : 'Unfought assignment'}
              </li>
            ))}
          </ul>
          <button
            type="button"
            className="primary"
            onClick={() => submit({ action: 'absence', entrantID, group, ids })}
          >
            Update schedule
          </button>
        </aside>
      )
    })
}
