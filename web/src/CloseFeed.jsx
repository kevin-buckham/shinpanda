import React, { useState } from 'react'

function ClosePlace({ place, act }) {
  const [error, setError] = useState('')
  async function submit(event) {
    event.preventDefault()
    const initials = new FormData(event.currentTarget).get('initials')
    try {
      await act({ action: 'close-place', closePlace: place.decision, initials })
    } catch (err) {
      setError(err.message)
    }
  }
  return <details>
    <summary>{place.destination} · Review empty place</summary>
    <p>The result of {place.source} leaves {place.loser} ineligible for consolation. Closing the {place.decision.side} place gives the other side a bye. If the result on the paper sheet differs, correct the opener in Results.</p>
    <form onSubmit={submit}>
      <label>Volunteer initials<input name="initials" required pattern=".*\S.*" /></label>
      <button>Close this place as a bye</button>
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
