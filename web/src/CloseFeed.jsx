import React, { useContext, useState } from 'react'
import { OperatorContext } from './Court'
import { shouldRequireOperator } from './operator.mjs'

function ClosePlace({ place, act }) {
  const { operatorName, attributionPolicy } = useContext(OperatorContext)
  const required = shouldRequireOperator(attributionPolicy, true)
  const [error, setError] = useState('')
  async function submit(event) {
    event.preventDefault()
    const initials =
      new FormData(event.currentTarget).get('initials') || operatorName || ''
    try {
      await act({ action: 'close-place', closePlace: place.decision, initials })
    } catch (err) {
      setError(err.message)
    }
  }
  const sourceLabel = [place.sourceCode, place.source]
    .filter(Boolean)
    .join(' · ')
  const reasonText = place.reason ? ` (${place.reason})` : ''
  const recipient = place.opponent || 'the other competitor in this bout'
  return (
    <details>
      <summary>{place.destination} · Review empty place</summary>
      <p className="muted">
        <strong>{place.loser}</strong> can’t enter consolation from{' '}
        <strong>{sourceLabel}</strong>
        {reasonText}. Give <strong>{recipient}</strong> a bye?
      </p>
      <form onSubmit={submit}>
        {(required || operatorName) && (
          <label>
            Volunteer full name{required ? '' : ' (optional)'}
            <input
              name="initials"
              required={required}
              defaultValue={operatorName || ''}
              placeholder="e.g. Alex Sato"
            />
          </label>
        )}
        <button className="primary">Give bye</button>
        {error && <p role="alert">{error}</p>}
      </form>
    </details>
  )
}

export default function CloseFeed({ session, act, compact = false, onOpenReview }) {
  const count = session.emptyPlaces?.length || 0
  if (!count) return null
  if (compact) {
    return (
      <div className="consolation-notice row spread" role="status">
        <span>
          <strong>
            {count} consolation {count === 1 ? 'place needs' : 'places need'}{' '}
            organizer review
          </strong>{' '}
          (empty bracket slot after injury/forfeit).
        </span>
        {onOpenReview && (
          <button type="button" onClick={onOpenReview}>
            Review in Results
          </button>
        )}
      </div>
    )
  }
  return (
    <section>
      <h2>Consolation places to review</h2>
      {session.emptyPlaces.map((place) => (
        <ClosePlace
          place={place}
          act={act}
          key={[
            place.decision.matchID,
            place.decision.side,
            place.decision.revision,
          ].join('/')}
        />
      ))}
    </section>
  )
}
