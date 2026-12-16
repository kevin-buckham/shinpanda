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
  return <details>
    <summary>{place.destination} · Review empty place</summary>
    <p className="muted">{place.loser} is ineligible from {place.source}. Closing the {place.decision.side} place grants a bye.</p>
    <form onSubmit={submit}>
      {(required || operatorName) && (
        <label>
          Volunteer full name{required ? '' : ' (optional)'}
          <input
            name="initials"
            required={required}
            defaultValue={operatorName || ''}
            placeholder="e.g. Kevin Buckham"
          />
        </label>
      )}
      <button>Close as bye</button>
      {error && <p role="alert">{error}</p>}
    </form>
  </details>
}

export default function CloseFeed({ session, act }) {
  if (!session.emptyPlaces?.length) return null
  return <section><h2>Consolation places to review</h2>
    {session.emptyPlaces.map(place => <ClosePlace place={place} act={act}
      key={[place.decision.matchID, place.decision.side, place.decision.revision].join('/')} />)}
  </section>
}
