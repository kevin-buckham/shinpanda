import React, { createContext, useContext, useState } from 'react'
import Timer from './Timer'
import { entrantLabel } from './preparation-model.mjs'

const sides = ['red', 'white']
export const MarkNotation = createContext('latin')
const symbols = {
  men: ['M', 'メ'],
  kote: ['K', 'コ'],
  do: ['D', 'ド'],
  tsuki: ['T', 'ツ'],
  hansoku: ['△', '△'],
}
const strikes = Object.keys(symbols)
function markLabel(type, notation) {
  const symbol = symbols[type]?.[notation === 'kana' ? 1 : 0]
  return symbol ? symbol + ' · ' + type : type
}
function recordedMark(mark, notation) {
  return (
    mark.side +
    ' ' +
    markLabel(mark.type, notation) +
    (mark.torikeshi ? ' (cancelled)' : '')
  )
}
const initialsField = (
  <label>
    Volunteer initials
    <input required name="initials" autoComplete="off" pattern=".*\S.*" />
  </label>
)
const fields = (form) => Object.fromEntries(new FormData(form))
const winnerLabel = (b) =>
  b.winner === 'draw'
    ? 'Draw'
    : b[b.winner] +
      (b.outcomeKind === 'fusen' ? ' wins by fusen (forfeit)' : ' wins')
const score = (b) =>
  b.scoreKnown ? b.redPoints + ' – ' + b.whitePoints : 'Score unreported'

export function Pair({ send, roster = [], showTitle = true }) {
  const [selected, choose] = useState({ red: '', white: '' })
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        const data = fields(e.currentTarget)
        sides.forEach((s) => {
          if (selected[s])
            data[s] = roster.find((p) => p.id === selected[s]).name
        })
        send({ action: 'start', ...data })
      }}
    >
      {showTitle && <h2>Start a bout</h2>}
      <div className="columns">
        {sides.map((side) => (
          <div key={side}>
            {!!roster.length && (
              <label>
                {side} roster entrant
                <select
                  name={side + 'ID'}
                  value={selected[side]}
                  onChange={(e) =>
                    choose({ ...selected, [side]: e.target.value })
                  }
                >
                  <option value="">Enter a new name</option>
                  {roster
                    .filter(
                      (p) =>
                        p.id !== selected[side === 'red' ? 'white' : 'red'],
                    )
                    .map((p) => (
                      <option key={p.id} value={p.id}>
                        {entrantLabel(p, roster)}
                      </option>
                    ))}
                </select>
              </label>
            )}
            {!selected[side] && (
              <label>
                {side === 'red' ? 'Red' : 'White'} competitor
                <input required name={side} autoComplete="off" />
              </label>
            )}
          </div>
        ))}
      </div>
      <button className="primary">Start bout</button>
    </form>
  )
}

export function ResultForm({ bout: b, send, correct = false, paper = false }) {
  const notation = useContext(MarkNotation)
  const [known, setKnown] = useState(
    correct ? b.scoreKnown : !paper || !!b.marks?.length,
  )
  const [editMarks, setEditMarks] = useState(false)
  const [marks, setMarks] = useState(b.marks || [])
  const leader =
    (b.winner &&
      (b.outcomeKind === 'fusen' ? b.winner + '-fusen' : b.winner)) ||
    (b.redPoints > b.whitePoints
      ? 'red'
      : b.whitePoints > b.redPoints
        ? 'white'
        : b.allowDraw && !paper
          ? 'draw'
          : '')
  function submit(e) {
    e.preventDefault()
    const data = fields(e.currentTarget)
    const preserveMarks =
      correct &&
      !editMarks &&
      known &&
      b.marks?.length > 0 &&
      Number(data.redPoints) === b.redPoints &&
      Number(data.whitePoints) === b.whitePoints
    send({
      action: correct ? 'correct' : paper ? 'paper' : 'confirm',
      boutID: b.id,
      ...data,
      previous: b.revision || '',
      scoreKnown: known || editMarks,
      ...(known && !editMarks && (correct || paper)
        ? {
            redPoints: Number(data.redPoints),
            whitePoints: Number(data.whitePoints),
          }
        : {}),
      ...(editMarks || preserveMarks
        ? { marks: editMarks ? marks : b.marks }
        : {}),
    })
  }
  return (
    <form onSubmit={submit}>
      <h3>{correct ? 'Correct official result' : 'Confirm official result'}</h3>
      <label>
        Outcome
        <select name="winner" required defaultValue={leader}>
          <option value="" disabled>
            Choose outcome
          </option>
          {sides.map((s) => (
            <option key={s} value={s}>
              {b[s]} ({s}) wins
            </option>
          ))}
          <option value="draw">Draw</option>
          {sides.map((side) => (
            <option key={side + '-fusen'} value={side + '-fusen'}>
              {b[side]} ({side}) wins by fusen (forfeit)
            </option>
          ))}
        </select>
      </label>
      {(correct || paper) && (
        <label className="check">
          <input
            type="checkbox"
            checked={known}
            onChange={(e) => setKnown(e.target.checked)}
          />{' '}
          Include score totals
        </label>
      )}
      {(correct || paper) && known && !editMarks && (
        <div className="columns">
          {sides.map((s) => (
            <label key={s}>
              {s} points
              <input
                type="number"
                name={s + 'Points'}
                min="0"
                step="1"
                required
                defaultValue={b[s + 'Points'] || 0}
              />
            </label>
          ))}
        </div>
      )}
      {(correct || paper) && (
        <>
          <label className="check">
            <input
              type="checkbox"
              checked={editMarks}
              onChange={(e) => setEditMarks(e.target.checked)}
            />{' '}
            {correct ? 'Correct marks' : 'Enter marks'}
          </label>
          {editMarks && (
            <div>
              {marks.map((mark, i) => (
                <div className="row" key={i}>
                  <select
                    aria-label={'Side for mark ' + (i + 1)}
                    value={mark.side}
                    onChange={(e) =>
                      setMarks(
                        marks.map((m, j) =>
                          j === i ? { ...m, side: e.target.value } : m,
                        ),
                      )
                    }
                  >
                    {sides.map((s) => (
                      <option key={s}>{s}</option>
                    ))}
                  </select>
                  <select
                    aria-label={'Type for mark ' + (i + 1)}
                    value={mark.type}
                    onChange={(e) =>
                      setMarks(
                        marks.map((m, j) =>
                          j === i ? { ...m, type: e.target.value } : m,
                        ),
                      )
                    }
                  >
                    {strikes.map((t) => (
                      <option key={t} value={t}>
                        {markLabel(t, notation)}
                      </option>
                    ))}
                  </select>
                  <button
                    type="button"
                    onClick={() => setMarks(marks.filter((_, j) => i !== j))}
                  >
                    Remove
                  </button>
                </div>
              ))}
              <button
                type="button"
                onClick={() =>
                  setMarks([...marks, { side: 'red', type: 'men' }])
                }
              >
                Add mark
              </button>
            </div>
          )}
          {correct && (
            <label>
              Reason for correction (optional)
              <input name="reason" />
            </label>
          )}
        </>
      )}
      {initialsField}
      <button className="primary">
        {correct ? 'Save correction' : 'Confirm result'}
      </button>
    </form>
  )
}

export function Court({ bout: b, send, assignment }) {
  const notation = useContext(MarkNotation)
  const [paper, setPaper] = useState(false)
  const [decided, setDecided] = useState(false)
  return (
    <article>
      <div className="row spread">
        <div>
          <h2>On court</h2>
          {assignment && (
            <small>
              {[assignment.group, assignment.stage, assignment.label]
                .filter(Boolean)
                .join(' · ')}
            </small>
          )}
        </div>
        <button onClick={() => setPaper(!paper)}>
          {paper ? 'Score live' : 'Enter paper result'}
        </button>
      </div>
      <div className="columns">
        {sides.map((s) => (
          <section key={s} className={'side ' + s}>
            <span>{s} tasuki</span>
            <h3>{b[s]}</h3>
            <strong>{b[s + 'Points'] || 0}</strong>
            {!paper && !decided && (
              <div className="buttons">
                {strikes.map((type) => (
                  <button
                    key={type}
                    aria-label={s + ' ' + type}
                    title={s + ' ' + type}
                    onClick={() =>
                      send({ action: 'mark', boutID: b.id, side: s, type })
                    }
                  >
                    {markLabel(type, notation)}
                  </button>
                ))}
              </div>
            )}
          </section>
        ))}
      </div>
      <p>
        {(b.marks || []).map((m, i) => (
          <span className="mark" key={i}>
            {recordedMark(m, notation)}{' '}
          </span>
        ))}
      </p>
      {b.marks?.length > 0 && (
        <details>
          <summary>Undo or cancel a mark</summary>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              send({
                action: 'undo',
                boutID: b.id,
                previous: b.revision,
                ...fields(e.currentTarget),
              })
            }}
          >
            <label>
              Mark
              <select name="target" defaultValue={b.marks.at(-1).origin}>
                {b.marks.map((m, i) => (
                  <option key={m.origin} value={m.origin}>
                    {i + 1}. {recordedMark(m, notation)}
                  </option>
                ))}
              </select>
            </label>
            <label>
              Reason
              <select name="reason">
                <option>Mistaken entry</option>
                <option>Torikeshi (referee cancelled point)</option>
                <option>Withdrawn hansoku</option>
              </select>
            </label>
            {initialsField}
            <button>Undo selected mark</button>
          </form>
        </details>
      )}
      <Timer bout={b} onDecision={setDecided} notation={notation} />
      {decided && !paper && (
        <aside aria-live="polite">
          <strong>Deciding point recorded. Confirm the official result.</strong>
          <details>
            <summary>Record an additional referee-awarded mark</summary>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                send({
                  action: 'mark',
                  boutID: b.id,
                  ...fields(e.currentTarget),
                })
              }}
            >
              <label>
                Competitor
                <select name="side">
                  {sides.map((side) => (
                    <option key={side} value={side}>
                      {b[side]} ({side})
                    </option>
                  ))}
                </select>
              </label>
              <label>
                Mark
                <select name="type">
                  {strikes.map((t) => (
                    <option key={t} value={t}>
                      {markLabel(t, notation)}
                    </option>
                  ))}
                </select>
              </label>
              {initialsField}
              <button>Add official mark</button>
            </form>
          </details>
        </aside>
      )}
      <ResultForm
        key={String(b.marks?.length) + String(paper)}
        bout={b}
        send={send}
        paper={paper}
      />
    </article>
  )
}

export function Previous({ bouts, send, opened }) {
  const notation = useContext(MarkNotation)
  return (
    <section>
      <h2>Previous results</h2>
      {bouts.length === 0 && <p>No completed bouts yet.</p>}
      {bouts.map((b) => (
        <details key={b.id} open={opened === b.id || undefined}>
          <summary>
            {b.red} / {b.white} · {winnerLabel(b)} · {score(b)}
          </summary>
          <p>Confirmed by {b.initials}</p>
          {(b.flags || []).map((flag) => (
            <p key={flag} role="status">
              {flag}
            </p>
          ))}
          <p>
            {(b.marks || []).map((m) => recordedMark(m, notation)).join(' · ')}
          </p>
          {!!b.history?.length && (
            <>
              <h3>Scorecard history</h3>
              <ol>
                {b.history.map((h, i) => (
                  <li key={i}>
                    {typeof h === 'string'
                      ? h
                      : [
                          h.action,
                          h.winner && winnerLabel({ ...b, ...h }),
                          h.winner &&
                            typeof h.scoreKnown === 'boolean' &&
                            score(h),
                          h.initials,
                          h.reason,
                          h.marks
                            ?.map((m) => recordedMark(m, notation))
                            .join(', '),
                        ]
                          .filter(Boolean)
                          .join(' · ')}
                  </li>
                ))}
              </ol>
            </>
          )}
          <details>
            <summary>Correct this result</summary>
            <ResultForm key={b.revision} correct bout={b} send={send} />
          </details>
        </details>
      ))}
    </section>
  )
}
