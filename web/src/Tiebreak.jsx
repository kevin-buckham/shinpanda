import React, { useContext, useState } from 'react'
import { entrantLabel } from './preparation-model.mjs'
import { OperatorContext } from './Court'
import { shouldRequireOperator } from './operator.mjs'

function PlayoffForm({ playoff, session, act }) {
  const { operatorName, attributionPolicy } = useContext(OperatorContext)
  const required = shouldRequireOperator(attributionPolicy, true)
  const { group, stage, poolID, rank, revision, previous, order, initials } = playoff
  const [selected, setSelected] = useState(previous ? order : order.map(() => ''))
  const [error, setError] = useState('')
  const roster = session.roster || []
  function name(id) {
    const person = roster.find((entry) => entry.id === id)
    return person ? entrantLabel(person, roster) : id
  }
  async function submit(event) {
    event.preventDefault()
    const fields = new FormData(event.currentTarget)
    try {
      await act({
        action: 'tiebreak', initials: fields.get('initials') || operatorName || '',
        tiebreak: { poolID, rank, revision, previous: previous || '', order: selected },
      })
    } catch (err) {
      setError(err.message)
    }
  }
  return <details open={!previous}>
    <summary>{group}{group !== stage ? ' · ' + stage : ''} · Places {rank}–{rank + order.length - 1}
      {previous ? ' · Recorded by ' + initials : ' · Awaiting playoff'}</summary>
    <form onSubmit={submit}>
      <p>Enter the finishing order from the playoff.</p>
      {selected.map((value, i) => <label key={i}>Place {rank + i}
        <select required value={value} onChange={e => setSelected(selected.map((id, j) => j === i ? e.target.value : id))}>
          <option value="">Choose competitor</option>
          {order.map(id => <option key={id} value={id} disabled={selected.includes(id) && value !== id}>{name(id)}</option>)}
        </select>
      </label>)}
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
      <button>Save playoff places</button>{error && <p role="alert">{error}</p>}
    </form>
  </details>
}

export default function Tiebreak({ session, act }) {
  if (!session.playoffs?.length) return null
  return <section><h2>Pool playoffs</h2>{session.playoffs.map(p =>
    <PlayoffForm key={[p.poolID, p.rank, p.revision, p.previous].join('/')} playoff={p} session={session} act={act}/>)}</section>
}
