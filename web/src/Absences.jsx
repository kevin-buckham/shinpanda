import React from 'react'

const policy = {
  'round-robin':
    'Omit the withdrawn entrant from pool placings and remove their remaining calls.',
  single: 'Turn each unfought elimination position into a bye.',
  'opening-split':
    'Turn unfought elimination positions into byes. Omit a withdrawn pool entrant from pool placings.',
  team: 'Skip the withdrawn entrant’s unfought training positions.',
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
        <details key={group + entrantID}>
          <summary>
            Revise remaining {group} bouts for {name}
          </summary>
          <p>{policy[activity?.format]} Earlier scorecards stay on record.</p>
          <p>
            {ids.length} pending bouts · {minutes} minutes removed from the
            schedule.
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
            onClick={() => submit({ action: 'absence', entrantID, group, ids })}
          >
            Accept schedule revision
          </button>
        </details>
      )
    })
}
