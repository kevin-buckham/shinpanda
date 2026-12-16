import React from 'react'

const policy = {
  'round-robin':
    'Remove their remaining calls and exclude them from pool standings. Earlier completed bouts stay on record.',
  single: 'Turn each unfought bracket match into a bye for their opponent.',
  'opening-split':
    'Turn unfought bracket positions into byes, and omit them from pool standings if in an opening pool.',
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
        <aside key={group + entrantID} className="absence-callout" role="region" aria-label="Revise withdrawn competitor schedule">
          <h4>
            {name} is withdrawn — revise {ids.length} remaining {group}{' '}
            {ids.length === 1 ? 'bout' : 'bouts'}?
          </h4>
          <p>
            {policy[activity?.format]} No fusen (forfeit) will be awarded unless
            the referees separately decide one.
          </p>
          <p>
            <strong>
              {ids.length} pending {ids.length === 1 ? 'bout' : 'bouts'} · −
              {minutes} min from schedule
            </strong>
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
            Update schedule for withdrawal
          </button>
        </aside>
      )
    })
}
