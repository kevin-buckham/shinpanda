import React, { createContext, useContext, useEffect, useRef, useState } from 'react'
import Timer from './Timer'
import { formatBoutContext } from './bout-label.mjs'
import { entrantLabel } from './preparation-model.mjs'
import { formatInitials, shouldRequireOperator } from './operator.mjs'
import { markSymbol, projectScoreline } from './scoreline.mjs'

const sides = ['red', 'white']
export const MarkNotation = createContext('latin')
export const OperatorContext = createContext({
  operatorName: '',
  attributionPolicy: 'none',
  openOperatorSignIn: () => {},
})

const symbols = {
  men: ['M', 'メ'],
  kote: ['K', 'コ'],
  do: ['D', 'ド'],
  tsuki: ['T', 'ツ'],
  hansoku: ['△', '△'],
}
const ipponTargets = ['men', 'kote', 'do', 'tsuki']
const targetTitles = {
  men: 'Men',
  kote: 'Kote',
  do: 'Do',
  tsuki: 'Tsuki',
  hansoku: 'Hansoku',
}
const targetHints = {
  men: 'Head',
  kote: 'Wrist',
  do: 'Torso',
  tsuki: 'Throat',
}
const strikes = Object.keys(symbols)

function markLabel(type, notation) {
  if (type === 'encho') return 'Encho'
  const symbol = symbols[type]?.[notation === 'kana' ? 1 : 0]
  const name = targetTitles[type] || type
  return symbol ? symbol + ' · ' + name : name
}

function recordedMark(mark, notation) {
  if (mark.type === 'encho') return 'Encho'
  const sideName = mark.side === 'red' ? 'Red' : 'White'
  const shortTarget =
    notation === 'kana'
      ? symbols[mark.type]?.[1] || targetTitles[mark.type] || mark.type
      : targetTitles[mark.type] || mark.type
  return (
    sideName +
    ' ' +
    shortTarget +
    (mark.torikeshi ? ' (torikeshi)' : '')
  )
}

const fields = (form) => Object.fromEntries(new FormData(form))

export function winnerLabel(b) {
  if (b.winner === 'draw') return 'Draw (Hikiwake)'
  const name = b[b.winner] || b.winner
  if (b.outcomeKind === 'fusen') return `${name} wins by fusen (forfeit)`
  if (b.outcomeKind === 'hantei') return `${name} wins by hantei (decision)`
  if (b.outcomeKind === 'kiken') {
    const cause =
      b.kikenCause === 'opponent_foul'
        ? 'opponent foul'
        : b.kikenCause === 'self'
          ? 'injury'
          : 'kiken'
    return `${name} wins by kiken (${cause})`
  }
  return `${name} wins`
}

const scoreText = (b) =>
  b.scoreKnown ? b.redPoints + ' – ' + b.whitePoints : 'Score unreported'

function defaultOutcomeFor(b, paper) {
  if (b.winner) {
    if (b.outcomeKind === 'fusen') return b.winner + '-fusen'
    if (b.outcomeKind === 'hantei') return b.winner + '-hantei'
    if (b.outcomeKind === 'kiken') return 'kiken'
    return b.winner
  }
  if (b.redPoints > b.whitePoints) return 'red'
  if (b.whitePoints > b.redPoints) return 'white'
  if (b.allowDraw && !paper) return 'draw'
  return ''
}

export function Pair({ send, roster = [], showTitle = true, lastBout = null }) {
  const [selected, choose] = useState({ red: '', white: '' })
  const [names, setNames] = useState({ red: '', white: '' })
  const redInputRef = useRef(null)
  const whiteInputRef = useRef(null)

  function findRosterID(id, name) {
    if (id) {
      const exact = roster.find((p) => p.id === id && p.status !== 'withdrawn')
      if (exact) return exact.id
    }
    if (!name) return ''
    const matches = roster.filter(
      (p) =>
        (p.name === name || p.displayName === name) &&
        p.status !== 'withdrawn',
    )
    return matches.length === 1 ? matches[0].id : ''
  }

  function startRematch() {
    if (!lastBout) return
    const redID = findRosterID(lastBout.redID, lastBout.red)
    const whiteID = findRosterID(lastBout.whiteID, lastBout.white)
    send({
      action: 'start',
      red: lastBout.red,
      white: lastBout.white,
      ...(redID ? { redID } : {}),
      ...(whiteID ? { whiteID } : {}),
    })
  }

  function keepWinner() {
    if (!lastBout || !lastBout.winner || lastBout.winner === 'draw') return
    const winSide = lastBout.winner === 'white' ? 'white' : 'red'
    const otherSide = winSide === 'red' ? 'white' : 'red'
    const winnerName = lastBout[winSide]
    if (!winnerName) return
    const winnerID = findRosterID(lastBout[winSide + 'ID'], winnerName)
    if (winnerID) {
      choose({ red: '', white: '', [winSide]: winnerID })
      setNames({ red: '', white: '' })
    } else {
      choose({ red: '', white: '' })
      setNames({ red: '', white: '', [winSide]: winnerName })
    }
    requestAnimationFrame(() =>
      (otherSide === 'white' ? whiteInputRef : redInputRef).current?.focus(),
    )
  }

  const canKeepWinner =
    lastBout &&
    !lastBout.isTeam &&
    lastBout.winner &&
    lastBout.winner !== 'draw' &&
    Boolean(lastBout[lastBout.winner])

  return (
    <form
      className="pair-form"
      onSubmit={(e) => {
        e.preventDefault()
        const payload = { action: 'start' }
        sides.forEach((s) => {
          if (selected[s]) {
            const p = roster.find((x) => x.id === selected[s])
            payload[s + 'ID'] = selected[s]
            payload[s] = p ? p.name : ''
          } else {
            payload[s] = names[s].trim()
          }
        })
        if (!payload.red || !payload.white) return
        send(payload)
      }}
    >
      <div className="row spread">
        {showTitle && <h2>Start a bout</h2>}
        {lastBout && !lastBout.isTeam && (
          <div className="buttons">
            <button
              type="button"
              onClick={startRematch}
              title={`Start ${lastBout.red} vs ${lastBout.white} again`}
            >
              Rematch
            </button>
            {canKeepWinner && (
              <button
                type="button"
                onClick={keepWinner}
                title={`Keep ${lastBout[lastBout.winner]} on and choose the next opponent`}
              >
                Winner stays ({lastBout[lastBout.winner]})
              </button>
            )}
          </div>
        )}
      </div>
      <div className="columns">
        {sides.map((side) => (
          <div key={side} className={'pair-side ' + side}>
            {!!roster.length && (
              <label>
                {side === 'red' ? 'Red (aka)' : 'White (shiro)'} roster entrant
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
                {side === 'red' ? 'Red (aka)' : 'White (shiro)'} competitor
                <input
                  ref={side === 'white' ? whiteInputRef : redInputRef}
                  required
                  name={side}
                  autoComplete="off"
                  value={names[side]}
                  onChange={(e) =>
                    setNames((cur) => ({ ...cur, [side]: e.target.value }))
                  }
                  placeholder={side === 'red' ? 'e.g. Mara Chen' : 'e.g. Emi Kato'}
                />
              </label>
            )}
          </div>
        ))}
      </div>
      <button className="primary">Start bout</button>
    </form>
  )
}

export function ResultForm({
  bout: b,
  send,
  correct = false,
  paper = false,
  onCancel,
  extraAction,
  tiedAtExpiry = false,
  canExtend = false,
  onStartEncho,
}) {
  const notation = useContext(MarkNotation)
  const { operatorName, attributionPolicy } = useContext(OperatorContext)

  const initialPaperMode = () => {
    if (correct) {
      if (!b.scoreKnown) return 'winner'
      if (b.marks?.length) return 'marks'
      return 'score'
    }
    if (paper) {
      return b.marks?.length ? 'marks' : 'winner'
    }
    return 'score'
  }

  const rawRed = b.rawRedPoints ?? b.redPoints ?? 0
  const rawWhite = b.rawWhitePoints ?? b.whitePoints ?? 0
  const [paperMode, setPaperMode] = useState(initialPaperMode)
  const [marks, setMarks] = useState(b.marks || [])
  const [redPts, setRedPts] = useState(String(rawRed))
  const [whitePts, setWhitePts] = useState(String(rawWhite))
  const [outcome, setOutcome] = useState(() => defaultOutcomeFor(b, paper))
  const [touchedOutcome, setTouchedOutcome] = useState(false)
  const [kikenSide, setKikenSide] = useState(
    b.outcomeKind === 'kiken' && b.affectedSide ? b.affectedSide : '',
  )
  const [kikenCause, setKikenCause] = useState(
    b.outcomeKind === 'kiken' && b.kikenCause ? b.kikenCause : '',
  )
  const [operatorDraft, setOperatorDraft] = useState(operatorName || '')
  const prevOperatorRef = useRef(operatorName || '')
  const [reason, setReason] = useState('')
  const [confirmVoid, setConfirmVoid] = useState(false)

  // Keep reactive leader & score synced without remounting the form when marks change.
  useEffect(() => {
    if (!touchedOutcome) {
      setOutcome(defaultOutcomeFor(b, paper))
    }
  }, [b.redPoints, b.whitePoints, b.winner, b.outcomeKind, b.allowDraw, paper, touchedOutcome])

  // Follow top-bar volunteer sign-in switches and sign-outs unless manually overridden.
  useEffect(() => {
    if (operatorName !== prevOperatorRef.current) {
      if (!operatorDraft || operatorDraft === prevOperatorRef.current) {
        setOperatorDraft(operatorName || '')
      }
      prevOperatorRef.current = operatorName || ''
    }
  }, [operatorName, operatorDraft])

  const isCorrectionOrOverride =
    correct ||
    outcome.includes('hantei') ||
    outcome.includes('fusen') ||
    outcome === 'kiken' ||
    outcome.startsWith('kiken:')
  const requireOperator = shouldRequireOperator(
    attributionPolicy,
    isCorrectionOrOverride,
  )
  const effectiveOperator = (operatorDraft || operatorName || '').trim()

  const isKiken = outcome === 'kiken' || outcome.startsWith('kiken:')
  const isFusen = outcome.includes('fusen')
  const kikenIncomplete = isKiken && (!kikenSide || !kikenCause)
  const kikenWinnerSide =
    kikenSide && kikenCause
      ? kikenCause === 'opponent_foul'
        ? kikenSide
        : kikenSide === 'red'
          ? 'white'
          : 'red'
      : ''

  // Mirror core/outcome.go so the volunteer sees the exact official score before saving.
  const kikenPreview = (() => {
    if (!isKiken || !kikenWinnerSide) return null
    const kikenAward = b.kikenIppon ?? b.ipponToWin ?? 2
    const winTarget = b.ipponToWin || 2
    let preRed = rawRed
    let preWhite = rawWhite
    let known = true
    if (correct || paper) {
      if (paperMode === 'winner') {
        known = false
      } else if (paperMode === 'marks') {
        const line = projectScoreline(marks)
        preRed = line.red.points.length
        preWhite = line.white.points.length
      } else {
        preRed = Math.max(0, Number(redPts) || 0)
        preWhite = Math.max(0, Number(whitePts) || 0)
      }
    }
    if (!known) return { known: false }
    let finalRed = preRed
    let finalWhite = preWhite
    if (kikenCause !== 'opponent_foul') {
      if (kikenWinnerSide === 'red') finalRed = Math.max(finalRed, kikenAward)
      else finalWhite = Math.max(finalWhite, kikenAward)
    }
    const loserSide = kikenWinnerSide === 'red' ? 'white' : 'red'
    const loserPts = loserSide === 'red' ? finalRed : finalWhite
    const bothAtTarget = finalRed >= winTarget && finalWhite >= winTarget
    return {
      known: true,
      finalRed,
      finalWhite,
      loserSide,
      loserPts,
      bothAtTarget,
    }
  })()

  function submit(e) {
    e.preventDefault()
    let finalWinner = outcome
    if (isKiken) {
      if (!kikenSide || !kikenCause) return
      finalWinner = `kiken:${kikenSide}:${kikenCause}`
    }
    const isMarks = (correct || paper) && !isFusen && paperMode === 'marks'
    const isScore = (correct || paper) && !isFusen && paperMode === 'score'
    const isWinnerOnly = (correct || paper) && (isFusen || paperMode === 'winner')
    const preserveMarks =
      correct &&
      !isFusen &&
      isScore &&
      b.marks?.length > 0 &&
      Number(redPts) === rawRed &&
      Number(whitePts) === rawWhite

    send({
      action: correct ? 'correct' : paper ? 'paper' : 'confirm',
      boutID: b.id,
      winner: finalWinner,
      initials: effectiveOperator,
      reason: reason.trim(),
      previous: b.revision || '',
      scoreKnown: !(correct || paper) || isFusen || !isWinnerOnly,
      ...(isFusen
        ? { redPoints: 0, whitePoints: 0 }
        : isScore
          ? {
              redPoints: Number(redPts),
              whitePoints: Number(whitePts),
            }
          : {}),
      ...(isMarks || preserveMarks
        ? { marks: isMarks ? marks : b.marks }
        : {}),
    })
  }

  const compactLive = !correct && !paper

  return (
    <form
      className={'result-form' + (compactLive ? ' compact-confirm' : '')}
      onSubmit={submit}
    >
      {!compactLive && (
        <div className="row spread">
          <h3>{correct ? 'Correct result' : 'Paper entry'}</h3>
          {onCancel && (
            <button type="button" onClick={onCancel}>
              Cancel
            </button>
          )}
        </div>
      )}
      {compactLive && tiedAtExpiry && (
        <div
          className="tied-quick-bar buttons"
          role="group"
          aria-label="Quick tied-bout decisions"
        >
          <span className="confirm-label">Tied at time:</span>
          {canExtend && onStartEncho && (
            <button type="button" onClick={onStartEncho}>
              Start Encho
            </button>
          )}
          <button
            type="button"
            aria-pressed={outcome === 'red-hantei'}
            onClick={() => {
              setTouchedOutcome(true)
              setOutcome('red-hantei')
            }}
          >
            Red Hantei
          </button>
          <button
            type="button"
            aria-pressed={outcome === 'white-hantei'}
            onClick={() => {
              setTouchedOutcome(true)
              setOutcome('white-hantei')
            }}
          >
            White Hantei
          </button>
          {b.allowDraw && (
            <button
              type="button"
              aria-pressed={outcome === 'draw'}
              onClick={() => {
                setTouchedOutcome(true)
                setOutcome('draw')
              }}
            >
              Draw
            </button>
          )}
        </div>
      )}
      {compactLive ? (
        <div className="confirm-row">
          <select
            aria-label="Official outcome"
            name="winner"
            required
            value={outcome.startsWith('kiken:') ? 'kiken' : outcome}
            onChange={(e) => {
              setTouchedOutcome(true)
              setOutcome(e.target.value)
            }}
          >
            <option value="" disabled>
              Choose outcome
            </option>
            <optgroup label="Match result">
              <option value="red">{b.red} (Red) wins</option>
              <option value="white">{b.white} (White) wins</option>
              <option value="draw">Draw (Hikiwake)</option>
            </optgroup>
            <optgroup label="Referee decision (Hantei)">
              <option value="red-hantei">{b.red} (Red) wins by Hantei</option>
              <option value="white-hantei">
                {b.white} (White) wins by Hantei
              </option>
            </optgroup>
            <optgroup label="Other outcomes (Fusen / Kiken)">
              <option value="red-fusen">
                {b.red} (Red) wins by Fusen (White absent)
              </option>
              <option value="white-fusen">
                {b.white} (White) wins by Fusen (Red absent)
              </option>
              <option value="kiken">Kiken (injury withdrawal)…</option>
            </optgroup>
          </select>
          {requireOperator && (
            <input
              className="inline-operator-input"
              aria-label="Volunteer full name"
              name="initials"
              required
              autoComplete="name"
              placeholder="Volunteer full name"
              value={operatorDraft}
              onChange={(e) => setOperatorDraft(e.target.value)}
            />
          )}
          <button className="primary" disabled={kikenIncomplete}>
            Confirm result
          </button>
          {onCancel && (
            <button type="button" className="ghost-btn" onClick={onCancel}>
              Cancel
            </button>
          )}
          {extraAction && <div className="confirm-extra">{extraAction}</div>}
        </div>
      ) : (
        <label>
          Outcome
          <select
            name="winner"
            required
            value={outcome.startsWith('kiken:') ? 'kiken' : outcome}
            onChange={(e) => {
              setTouchedOutcome(true)
              setOutcome(e.target.value)
            }}
          >
            <option value="" disabled>
              Choose outcome
            </option>
            <optgroup label="Match result">
              <option value="red">{b.red} (Red) wins</option>
              <option value="white">{b.white} (White) wins</option>
              <option value="draw">Draw (Hikiwake)</option>
            </optgroup>
            <optgroup label="Referee decision (Hantei)">
              <option value="red-hantei">{b.red} (Red) wins by Hantei</option>
              <option value="white-hantei">
                {b.white} (White) wins by Hantei
              </option>
            </optgroup>
            <optgroup label="Other outcomes (Fusen / Kiken)">
              <option value="red-fusen">
                {b.red} (Red) wins by Fusen (White absent)
              </option>
              <option value="white-fusen">
                {b.white} (White) wins by Fusen (Red absent)
              </option>
              <option value="kiken">Kiken (injury withdrawal)…</option>
            </optgroup>
          </select>
        </label>
      )}

      {isKiken && (
        <div className="kiken-box">
          <strong>Kiken (injury withdrawal)</strong>
          <div className="columns">
            <label>
              Injured competitor
              <select
                required
                value={kikenSide}
                onChange={(e) => setKikenSide(e.target.value)}
              >
                <option value="" disabled>
                  Choose injured competitor…
                </option>
                <option value="red">{b.red} (Red)</option>
                <option value="white">{b.white} (White)</option>
              </select>
            </label>
            <label>
              Cause
              <select
                required
                value={kikenCause}
                onChange={(e) => setKikenCause(e.target.value)}
              >
                <option value="" disabled>
                  Choose cause…
                </option>
                <option value="self">Self / accident (opponent wins)</option>
                <option value="unclear">Unclear (opponent wins)</option>
                <option value="opponent_foul">
                  Opponent foul (injured competitor wins)
                </option>
              </select>
            </label>
          </div>
          {kikenWinnerSide ? (
            <div className="kiken-summary" role="status">
              <p style={{ margin: 0 }}>
                <strong>
                  Winner: {b[kikenWinnerSide]} (
                  {kikenWinnerSide === 'red' ? 'Red' : 'White'})
                </strong>
                {kikenPreview && (
                  <>
                    {' · '}
                    <strong>
                      Final score:{' '}
                      {kikenPreview.known
                        ? `${kikenPreview.finalRed}–${kikenPreview.finalWhite}`
                        : 'Score unreported'}
                    </strong>
                  </>
                )}
                {' · '}
                <strong>Injury hold:</strong> {b[kikenSide]} (cannot fight again
                until a medic clears them).
              </p>
              {kikenPreview?.bothAtTarget && (
                <p style={{ margin: '0.35rem 0 0' }}>
                  <strong>Check pre-stoppage score:</strong>{' '}
                  {b[kikenPreview.loserSide]} still has {kikenPreview.loserPts}{' '}
                  points —{' '}
                  {compactLive
                    ? 'undo any mark above if they weren’t scored before the injury.'
                    : paperMode === 'marks'
                      ? 'remove marks below if they weren’t scored before the injury.'
                      : 'set their points to 0 below if they weren’t scored before the injury.'}
                </p>
              )}
            </div>
          ) : (
            <p className="muted">
              Choose both who was injured and the cause before confirming.
            </p>
          )}
        </div>
      )}

      {(correct || paper) && !isFusen && (
        <fieldset className="paper-mode-group">
          <legend>
            {isKiken
              ? 'Points scored before stoppage (paper / correction)'
              : 'Detail from paper sheet'}
          </legend>
          <div className="radio-row">
            {[
              ['winner', 'Winner only'],
              ['score', 'Final score'],
              ['marks', 'Full marks'],
            ].map(([val, label]) => (
              <label key={val} className="check radio-pill">
                <input
                  type="radio"
                  name={'paperMode-' + b.id + '-' + String(correct)}
                  value={val}
                  checked={paperMode === val}
                  onChange={() => setPaperMode(val)}
                />
                {label}
              </label>
            ))}
          </div>
        </fieldset>
      )}

      {(correct || paper) && !isFusen && paperMode === 'score' && (
        <div className="columns">
          <label>
            {isKiken ? 'Red points scored before stoppage' : 'Red points'}
            <input
              type="number"
              name="redPoints"
              min="0"
              step="1"
              required
              value={redPts}
              onChange={(e) => setRedPts(e.target.value)}
            />
          </label>
          <label>
            {isKiken ? 'White points scored before stoppage' : 'White points'}
            <input
              type="number"
              name="whitePoints"
              min="0"
              step="1"
              required
              value={whitePts}
              onChange={(e) => setWhitePts(e.target.value)}
            />
          </label>
        </div>
      )}

      {(correct || paper) && !isFusen && paperMode === 'marks' && (
        <div className="marks-editor">
          {marks.map((mark, i) =>
            mark.type === 'encho' ? (
              <div className="row" key={i}>
                <span className="mark-chip encho-chip">Encho period</span>
                <button
                  type="button"
                  onClick={() => setMarks(marks.filter((_, j) => i !== j))}
                >
                  Remove
                </button>
              </div>
            ) : (
              <div className="row" key={i}>
                <select
                  aria-label={'Side for mark ' + (i + 1)}
                  value={mark.side || 'red'}
                  onChange={(e) =>
                    setMarks(
                      marks.map((m, j) =>
                        j === i ? { ...m, side: e.target.value } : m,
                      ),
                    )
                  }
                >
                  {sides.map((s) => (
                    <option key={s} value={s}>
                      {s === 'red' ? 'Red' : 'White'}
                    </option>
                  ))}
                </select>
                <select
                  aria-label={'Type for mark ' + (i + 1)}
                  value={mark.type}
                  onChange={(e) => {
                    const nextType = e.target.value
                    setMarks(
                      marks.map((m, j) =>
                        j === i
                          ? {
                              ...m,
                              type: nextType,
                              torikeshi:
                                nextType === 'hansoku' ? false : m.torikeshi,
                            }
                          : m,
                      ),
                    )
                  }}
                >
                  {strikes.map((t) => (
                    <option key={t} value={t}>
                      {markLabel(t, notation)}
                    </option>
                  ))}
                </select>
                {mark.type !== 'hansoku' && (
                  <label className="check">
                    <input
                      type="checkbox"
                      checked={Boolean(mark.torikeshi)}
                      onChange={(e) =>
                        setMarks(
                          marks.map((m, j) =>
                            j === i
                              ? { ...m, torikeshi: e.target.checked }
                              : m,
                          ),
                        )
                      }
                    />
                    Torikeshi
                  </label>
                )}
                <button
                  type="button"
                  onClick={() => setMarks(marks.filter((_, j) => i !== j))}
                >
                  Remove
                </button>
              </div>
            ),
          )}
          <div className="buttons">
            <button
              type="button"
              onClick={() => setMarks([...marks, { side: 'red', type: 'men' }])}
            >
              + Add mark
            </button>
            <button
              type="button"
              onClick={() => setMarks([...marks, { side: '', type: 'encho' }])}
            >
              + Add Encho
            </button>
          </div>
        </div>
      )}

      {correct && (
        <label>
          Reason for correction (optional)
          <input
            name="reason"
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            placeholder="e.g. Paper sheet shows men, not kote"
          />
        </label>
      )}

      {!compactLive && (requireOperator || correct || operatorDraft) && (
        <label>
          {correct
            ? 'Volunteer / shunin full name'
            : requireOperator
              ? 'Volunteer full name (required)'
              : 'Volunteer full name (optional)'}
          <input
            name="initials"
            required={requireOperator}
            autoComplete="name"
            placeholder="e.g. Alex Sato"
            value={operatorDraft}
            onChange={(e) => setOperatorDraft(e.target.value)}
          />
        </label>
      )}

      {!compactLive && (
        <div className="row spread">
          <div className="buttons">
            <button className="primary" disabled={kikenIncomplete}>
              {correct ? 'Save correction' : 'Confirm result'}
            </button>
          </div>
          {correct && (
            confirmVoid ? (
              <span className="inline-confirm" role="group" aria-label="Confirm erase result">
                <span className="confirm-label">
                  Erase {b.matchCode ? `${b.matchCode}, ` : ''}
                  {b.red} vs {b.white}? Returns bout to waiting list — check any
                  later bout that used this winner.
                </span>
                <button
                  type="button"
                  className="danger"
                  onClick={() => {
                    setConfirmVoid(false)
                    send({
                      action: 'void',
                      boutID: b.id,
                      previous: b.revision || '',
                      initials: effectiveOperator,
                      reason: reason.trim() || 'Erased from desk',
                    })
                  }}
                >
                  Erase result
                </button>
                <button type="button" onClick={() => setConfirmVoid(false)}>
                  Cancel
                </button>
              </span>
            ) : (
              <button
                type="button"
                className="ghost-btn"
                onClick={() => setConfirmVoid(true)}
                title="Clear this confirmed result so the bout can be re-fought or re-entered"
              >
                Erase this result…
              </button>
            )
          )}
        </div>
      )}
    </form>
  )
}

export function Court({
  bout: b,
  send,
  assignment,
  roster = [],
  circleRule: sessionCircleRule = 'match-first',
  timer,
}) {
  const notation = useContext(MarkNotation)
  const { operatorName, attributionPolicy, openOperatorSignIn } =
    useContext(OperatorContext)
  const [paper, setPaper] = useState(false)
  const [decided, setDecided] = useState(false)
  const [expired, setExpired] = useState(false)
  const [manualConfirm, setManualConfirm] = useState(false)
  const [selectedMark, setSelectedMark] = useState(null)
  const [confirmSwap, setConfirmSwap] = useState(false)
  const [keepMarksWithSide, setKeepMarksWithSide] = useState(true)
  const [confirmCancel, setConfirmCancel] = useState(false)
  const [extraMarkOpen, setExtraMarkOpen] = useState(false)

  const [flipped, setFlipped] = useState(() => {
    try {
      return localStorage.getItem('shinpanda.court.flipped') === '1'
    } catch {
      return false
    }
  })
  const [showHints, setShowHints] = useState(() => {
    try {
      return localStorage.getItem('shinpanda.court.hints') === '1'
    } catch {
      return false
    }
  })
  const circleRule = sessionCircleRule || 'match-first'

  useEffect(() => {
    try {
      localStorage.setItem('shinpanda.court.flipped', flipped ? '1' : '0')
    } catch {}
  }, [flipped])

  useEffect(() => {
    try {
      localStorage.setItem('shinpanda.court.hints', showHints ? '1' : '0')
    } catch {}
  }, [showHints])

  // Clear mark popover if that mark disappeared after an undo.
  useEffect(() => {
    if (
      selectedMark &&
      !(b.marks || []).some((m) => m.origin === selectedMark.origin)
    ) {
      setSelectedMark(null)
    }
  }, [b.marks, selectedMark])

  // Esc closes open inline popovers/confirmations without touching active dialogs.
  useEffect(() => {
    if (!selectedMark && !confirmSwap && !confirmCancel && !extraMarkOpen) return
    function onKey(e) {
      if (e.key !== 'Escape' || document.querySelector('[role="dialog"]')) return
      setSelectedMark(null)
      setConfirmSwap(false)
      setConfirmCancel(false)
      setExtraMarkOpen(false)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [selectedMark, confirmSwap, confirmCancel, extraMarkOpen])

  function fullNameWithDojo(id, fallbackName) {
    const p = roster.find((x) => x.id === id)
    if (!p) return fallbackName || ''
    const base = p.name || fallbackName || ''
    return p.dojo ? `${base} (${p.dojo})` : base
  }
  const redFull = fullNameWithDojo(b.redID, b.red)
  const whiteFull = fullNameWithDojo(b.whiteID, b.white)

  const displaySides = flipped ? ['white', 'red'] : ['red', 'white']
  const undoableMarks = (b.marks || []).filter(
    (m) => m.type !== 'encho' && m.origin && !m.torikeshi,
  )
  const lastUndoable = undoableMarks[undoableMarks.length - 1]
  const showConfirmPanel = paper || decided || expired || manualConfirm
  const canExtendEncho =
    (b.encho || 0) < (b.enchoLimit ?? -1) || (b.enchoLimit ?? -1) < 0
  const tiedAtExpiry =
    expired && !paper && !decided && b.redPoints === b.whitePoints
  const scoreline = projectScoreline(b.marks || [], circleRule)

  function ensureOperator(isCorrectionOrOverride) {
    if (
      shouldRequireOperator(attributionPolicy, isCorrectionOrOverride) &&
      !(operatorName || '').trim()
    ) {
      openOperatorSignIn()
      return false
    }
    return true
  }

  function doUndo(targetOrigin, reason) {
    if (!ensureOperator(reason !== 'mistake')) return
    setSelectedMark(null)
    send({
      action: 'undo',
      boutID: b.id,
      previous: b.revision,
      target: targetOrigin,
      reason,
      initials: operatorName || '',
    })
  }

  function doEditTarget(targetOrigin, newTarget) {
    if (!ensureOperator(true)) return
    setSelectedMark(null)
    send({
      action: 'edit-mark',
      boutID: b.id,
      previous: b.revision,
      target: targetOrigin,
      newTarget,
      initials: operatorName || '',
    })
  }

  function doSwap(keepColour = false) {
    if (!ensureOperator(true)) return
    setConfirmSwap(false)
    send({
      action: 'swap',
      boutID: b.id,
      previous: b.revision || '',
      keepMarksWithSide: keepColour,
      initials: operatorName || '',
    })
  }

  function doCancelStart() {
    if (!ensureOperator((b.marks || []).length > 0)) return
    setConfirmCancel(false)
    send({
      action: 'cancel-start',
      boutID: b.id,
      initials: operatorName || '',
      reason: 'Cancelled from court desk',
    })
  }

  const boutCode = b.matchCode || assignment?.matchCode || ''
  const boutSubtitle = assignment
    ? formatBoutContext(assignment, { includeCode: false })
    : ''
  const hasMarks = (b.marks || []).length > 0

  return (
    <article className="court-card">
      {b.interruptedTakeover && (
        <div className="warn-box" role="status" style={{ marginBottom: '0.75rem' }}>
          <strong>
            Moved here mid-bout from{' '}
            {b.interruptedFromCourt || 'another court'}
          </strong>{' '}
          — existing marks and score were preserved. Confirm the score and
          remaining clock time with the timekeeper before resuming.
        </div>
      )}
      <div className="row spread court-header">
        <div>
          <h2>
            On court{' '}
            {boutCode && <span className="code-badge">{boutCode}</span>}
          </h2>
          {boutSubtitle && <small>{boutSubtitle}</small>}
        </div>
        <div className="buttons court-toolbar">
          <div className="toolbar-group" role="group" aria-label="Desk display">
            <button
              type="button"
              aria-pressed={flipped}
              onClick={(e) => {
                if (e.detail > 0) e.currentTarget.blur()
                setFlipped((f) => !f)
              }}
              title="Desk screen only: switch left/right sides to match the floor without changing official Red/White records"
            >
              ⇄ Flip screen
            </button>
            <button
              type="button"
              aria-pressed={showHints}
              onClick={(e) => {
                if (e.detail > 0) e.currentTarget.blur()
                setShowHints((h) => !h)
              }}
              title="Show or hide English target hints (Head, Wrist, Torso, Throat)"
            >
              Hints
            </button>
          </div>
          <span className="toolbar-sep" aria-hidden="true" />
          <div className="toolbar-group" role="group" aria-label="Bout record">
            {!b.isTeam && (
              <button
                type="button"
                onClick={(e) => {
                  if (e.detail > 0) e.currentTarget.blur()
                  setConfirmCancel(false)
                  setKeepMarksWithSide(true)
                  setConfirmSwap(true)
                }}
                title="Change official Red/White ribbon assignments if competitors were listed on the wrong sides"
              >
                Swap Red/White
              </button>
            )}
            <button
              type="button"
              onClick={(e) => {
                if (e.detail > 0) e.currentTarget.blur()
                setPaper(!paper)
              }}
            >
              {paper ? 'Score live' : 'Record from paper'}
            </button>
            <button
              type="button"
              className="ghost-btn"
              onClick={(e) => {
                if (e.detail > 0) e.currentTarget.blur()
                setConfirmSwap(false)
                setConfirmCancel(true)
              }}
              title="Started the wrong bout? Return it to the waiting list cleanly"
            >
              Started wrong bout
            </button>
          </div>
        </div>
      </div>

      {confirmCancel && (
        <div className="swap-confirm-card compact-confirm-card" role="region" aria-label="Confirm cancel bout start">
          <div className="row spread">
            <div>
              <strong>
                {assignment
                  ? 'Put this bout back in the waiting list?'
                  : 'Remove this bout? It won’t be counted.'}
              </strong>
              {hasMarks && (
                <small className="muted">
                  {' '}
                  · Clears {(b.marks || []).length}{' '}
                  {(b.marks || []).length === 1 ? 'mark' : 'marks'} recorded so
                  far.
                </small>
              )}
            </div>
            <div className="buttons">
              <button type="button" className="danger" onClick={doCancelStart}>
                {assignment ? 'Return to waiting list' : 'Remove bout'}
              </button>
              <button type="button" onClick={() => setConfirmCancel(false)}>
                Keep scoring
              </button>
            </div>
          </div>
        </div>
      )}

      {flipped && (
        <p className="desk-notice">
          Desk screen flipped: White is shown on the left to match the floor.
          Official Red/White match records are unchanged.
        </p>
      )}

      {!paper && (
        <Timer
          bout={b}
          timer={timer}
          onDecision={setDecided}
          onExpired={setExpired}
          onStartEncho={() =>
            send({
              action: 'encho',
              boutID: b.id,
              previous: b.revision || '',
              initials: operatorName || '',
            })
          }
          notation={notation}
        />
      )}

      {confirmSwap && (
        <div className="swap-confirm-card compact-swap" role="region" aria-label="Confirm tasuki swap">
          <div className="row spread">
            <strong>
              Swap official ribbons? {whiteFull} → Red · {redFull} → White
            </strong>
            <div className="buttons">
              <button
                type="button"
                className="primary"
                onClick={() => doSwap(hasMarks ? keepMarksWithSide : false)}
              >
                Confirm swap
              </button>
              <button type="button" onClick={() => setConfirmSwap(false)}>
                Cancel
              </button>
            </div>
          </div>
          {hasMarks && (
            <div className="swap-preview-grid" role="radiogroup" aria-label="Who keeps the recorded points">
              <label className={'swap-option-card' + (keepMarksWithSide ? ' selected' : '')}>
                <input
                  type="radio"
                  name="swapMarksMode"
                  checked={keepMarksWithSide}
                  onChange={() => setKeepMarksWithSide(true)}
                />
                <div>
                  <strong>Keep points on same colour</strong>
                  <small>
                    Red ({b.white}): <b>{b.redPoints}</b> · White ({b.red}):{' '}
                    <b>{b.whitePoints}</b> — use if names were backwards
                  </small>
                </div>
              </label>
              <label className={'swap-option-card' + (!keepMarksWithSide ? ' selected' : '')}>
                <input
                  type="radio"
                  name="swapMarksMode"
                  checked={!keepMarksWithSide}
                  onChange={() => setKeepMarksWithSide(false)}
                />
                <div>
                  <strong>Move points with each person</strong>
                  <small>
                    Red ({b.white}): <b>{b.whitePoints}</b> · White ({b.red}):{' '}
                    <b>{b.redPoints}</b> — each keeps their own marks
                  </small>
                </div>
              </label>
            </div>
          )}
        </div>
      )}

      <div className="columns court-sides">
        {displaySides.map((s) => {
          const isRed = s === 'red'
          const sideLine = scoreline[s]
          let shownEnchoDivider = false
          return (
            <section
              key={s}
              className={'side ' + (isRed ? 'red-panel' : 'white-panel')}
            >
              <div className="side-top">
                <span className={'tasuki-badge ' + s}>
                  {isRed ? 'Red · Aka' : 'White · Shiro'}
                </span>
                <div className="score-box">
                  <div
                    className="ajkf-strip"
                    aria-label={`${isRed ? 'Red' : 'White'} scoresheet marks`}
                  >
                    {sideLine.points.map((pt, idx) => {
                      const needEncho = pt.encho && !shownEnchoDivider
                      if (needEncho) shownEnchoDivider = true
                      return (
                        <React.Fragment key={pt.origin || idx}>
                          {needEncho && (
                            <span
                              className="ajkf-encho"
                              title="Encho (overtime)"
                            >
                              {markSymbol('encho', notation)}
                            </span>
                          )}
                          <span
                            className={
                              'ajkf-glyph' +
                              (pt.first ? ' first' : '') +
                              (pt.type === 'penalty' ? ' penalty' : '')
                            }
                            title={
                              pt.type === 'penalty'
                                ? 'Ippon awarded from 2 opponent hansoku'
                                : pt.first
                                  ? `First ippon (${targetTitles[pt.type] || pt.type})`
                                  : targetTitles[pt.type] || pt.type
                            }
                          >
                            {markSymbol(pt.type, notation)}
                          </span>
                        </React.Fragment>
                      )
                    })}
                    {sideLine.outstandingHansoku && (
                      <span
                        className="hansoku-tally"
                        title="1 outstanding hansoku penalty"
                      >
                        △
                      </span>
                    )}
                  </div>
                  <strong className="score-num">
                    {b[s + 'Points'] || 0}
                  </strong>
                </div>
              </div>
              <h3 className="competitor-name">{b[s]}</h3>
              {!paper && !decided && (
                <>
                  <div className="strike-grid">
                    {ipponTargets.map((type) => (
                      <button
                        key={type}
                        type="button"
                        className="strike-btn"
                        aria-label={s + ' ' + type}
                        onClick={(e) => {
                          if (e.detail > 0) e.currentTarget.blur()
                          send({
                            action: 'mark',
                            boutID: b.id,
                            side: s,
                            type,
                            previous: b.revision || '',
                            expectedCompetitorID: b[s + 'ID'] || '',
                            initials: operatorName || '',
                          })
                        }}
                      >
                        <span className="strike-main">
                          {markLabel(type, notation)}
                        </span>
                        {showHints && (
                          <small className="strike-hint">
                            {targetHints[type]}
                          </small>
                        )}
                      </button>
                    ))}
                  </div>
                  <button
                    type="button"
                    className="hansoku-btn"
                    aria-label={s + ' hansoku'}
                    onClick={(e) => {
                      if (e.detail > 0) e.currentTarget.blur()
                      send({
                        action: 'mark',
                        boutID: b.id,
                        side: s,
                        type: 'hansoku',
                        previous: b.revision || '',
                        expectedCompetitorID: b[s + 'ID'] || '',
                        initials: operatorName || '',
                      })
                    }}
                  >
                    <span>
                      △ Hansoku (foul on {isRed ? 'Red' : 'White'})
                    </span>
                    <small>2 fouls = +1 opponent ippon</small>
                  </button>
                </>
              )}
            </section>
          )
        })}
      </div>

      {/* Recorded mark chips + 1-click Undo */}
      <div className="mark-strip">
        <div className="row spread">
          <div className="mark-chips" aria-label="Recorded marks">
            {(b.marks || []).length === 0 ? (
              <small className="muted">No marks recorded yet.</small>
            ) : (
              <>
                {(b.marks || []).map((m, i) =>
                  m.type === 'encho' ? (
                    <span key={m.origin || i} className="mark-chip encho-chip">
                      Encho
                    </span>
                  ) : (
                    <button
                      key={m.origin || i}
                      type="button"
                      className={
                        'mark-chip ' +
                        m.side +
                        (m.torikeshi ? ' torikeshi' : '') +
                        (selectedMark?.origin === m.origin ? ' selected' : '')
                      }
                      onClick={(e) => {
                        if (e.detail > 0) e.currentTarget.blur()
                        setSelectedMark((cur) =>
                          cur?.origin === m.origin ? null : m,
                        )
                      }}
                      title="Click to change target, mark torikeshi, or remove"
                    >
                      {i + 1}. {recordedMark(m, notation)}
                    </button>
                  ),
                )}
                {!paper && !selectedMark && (
                  <small className="muted mark-hint">
                    Tap a mark to edit or cancel
                  </small>
                )}
              </>
            )}
          </div>
          {!paper && lastUndoable && (
            <button
              type="button"
              className="undo-btn"
              onClick={(e) => {
                if (e.detail > 0) e.currentTarget.blur()
                doUndo(lastUndoable.origin, 'mistake')
              }}
              title="Undo the last recorded mark"
            >
              ↶ Undo
            </button>
          )}
        </div>

        {selectedMark && (
          <div className="mark-popover" role="region" aria-label="Edit selected mark">
            <div className="row spread">
              <strong>Edit: {recordedMark(selectedMark, notation)}</strong>
              <button type="button" onClick={() => setSelectedMark(null)}>
                Close
              </button>
            </div>
            {selectedMark.type !== 'hansoku' && !selectedMark.torikeshi && (
              <div className="row">
                <small>Change target:</small>
                <div className="buttons">
                  {ipponTargets
                    .filter((t) => t !== selectedMark.type)
                    .map((t) => (
                      <button
                        key={t}
                        type="button"
                        onClick={() => doEditTarget(selectedMark.origin, t)}
                      >
                        {markLabel(t, notation)}
                      </button>
                    ))}
                </div>
              </div>
            )}
            <div className="buttons">
              {selectedMark.type !== 'hansoku' && !selectedMark.torikeshi && (
                <button
                  type="button"
                  onClick={() => doUndo(selectedMark.origin, 'torikeshi')}
                >
                  Mark Torikeshi (referee cancelled)
                </button>
              )}
              {selectedMark.type === 'hansoku' && (
                <button
                  type="button"
                  onClick={() =>
                    doUndo(selectedMark.origin, 'withdrawn_hansoku')
                  }
                >
                  Withdraw hansoku
                </button>
              )}
              <button
                type="button"
                className="danger"
                onClick={() => doUndo(selectedMark.origin, 'mistake')}
              >
                Remove (mistaken entry)
              </button>
            </div>
            {shouldRequireOperator(attributionPolicy, true) && !operatorName && (
              <small className="muted">
                Sign in with your name in the top bar before recording formal
                torikeshi or hansoku withdrawals.
              </small>
            )}
          </div>
        )}
      </div>

      {!showConfirmPanel ? (
        <div className="finish-bar">
          <button
            type="button"
            className="secondary-btn"
            onClick={() => setManualConfirm(true)}
            title={`Opens automatically at ${b.ipponToWin || 2} ippon or when time expires`}
          >
            Finish bout…
          </button>
        </div>
      ) : (
        <>
          <ResultForm
            key={`${b.id}:${paper ? 'paper' : 'live'}:${b.red}:${b.white}`}
            bout={b}
            send={send}
            paper={paper}
            tiedAtExpiry={tiedAtExpiry}
            canExtend={canExtendEncho}
            onStartEncho={() =>
              send({
                action: 'encho',
                boutID: b.id,
                previous: b.revision || '',
                initials: operatorName || '',
              })
            }
            onCancel={
              !paper && !decided && !expired
                ? () => setManualConfirm(false)
                : undefined
            }
            extraAction={
              decided && !paper ? (
                <button
                  type="button"
                  className="ghost-btn"
                  aria-expanded={extraMarkOpen}
                  onClick={() => setExtraMarkOpen((o) => !o)}
                  title="Record an additional referee-awarded mark"
                >
                  {extraMarkOpen ? 'Hide extra mark' : '+ Extra mark'}
                </button>
              ) : undefined
            }
          />
          {decided && !paper && extraMarkOpen && (
            <form
              className="extra-mark-form row"
              onSubmit={(e) => {
                e.preventDefault()
                const data = fields(e.currentTarget)
                send({
                  action: 'mark',
                  boutID: b.id,
                  ...data,
                  previous: b.revision || '',
                  expectedCompetitorID: b[data.side + 'ID'] || '',
                  initials: data.initials || operatorName || '',
                })
                setExtraMarkOpen(false)
              }}
            >
              <select aria-label="Competitor" name="side">
                {sides.map((side) => (
                  <option key={side} value={side}>
                    {b[side]} ({side})
                  </option>
                ))}
              </select>
              <select aria-label="Mark" name="type">
                {strikes.map((t) => (
                  <option key={t} value={t}>
                    {markLabel(t, notation)}
                  </option>
                ))}
              </select>
              <button type="submit">Add mark</button>
            </form>
          )}
        </>
      )}
    </article>
  )
}

export function Previous({
  bouts,
  send,
  opened,
  hideEmpty = false,
  showPaperFilter = false,
  canEditBout,
  showCourtBadge = false,
}) {
  const notation = useContext(MarkNotation)
  const { operatorName } = useContext(OperatorContext)
  const [paperFilter, setPaperFilter] = useState('all')
  if (hideEmpty && bouts.length === 0) return null

  const filtered = showPaperFilter
    ? bouts.filter((b) => {
        if (paperFilter === 'unchecked') return !b.paperVerified
        if (paperFilter === 'missing-score')
          return !b.scoreKnown && b.outcomeKind !== 'fusen'
        if (paperFilter === 'flagged') return (b.flags || []).length > 0
        return true
      })
    : bouts

  const uncheckedCount = bouts.filter((b) => !b.paperVerified).length
  const missingScoreCount = bouts.filter(
    (b) => !b.scoreKnown && b.outcomeKind !== 'fusen',
  ).length
  const flaggedCount = bouts.filter((b) => (b.flags || []).length > 0).length

  return (
    <section>
      <div className="row spread">
        <h2>Completed bouts</h2>
        {showPaperFilter && bouts.length > 0 && (
          <div className="buttons" role="group" aria-label="Filter completed bouts">
            {[
              ['all', `All (${bouts.length})`],
              ['unchecked', `Not checked yet (${uncheckedCount})`],
              ['missing-score', `Winner only, no score (${missingScoreCount})`],
              ...(flaggedCount > 0 ? [['flagged', `Needs a look (${flaggedCount})`]] : []),
            ].map(([val, label]) => (
              <button
                key={val}
                type="button"
                className={paperFilter === val ? 'primary' : undefined}
                onClick={() => setPaperFilter(val)}
              >
                {label}
              </button>
            ))}
          </div>
        )}
      </div>
      {filtered.length === 0 && (
        <p className="muted">
          {bouts.length === 0
            ? 'No completed bouts yet.'
            : 'No completed bouts match this filter.'}
        </p>
      )}
      {filtered.map((b) => {
        const editable = typeof canEditBout === 'function' ? canEditBout(b) : true
        return (
        <details key={b.id} open={opened === b.id || undefined}>
          <summary>
            {b.matchCode && <span className="code-badge">{b.matchCode}</span>}{' '}
            {showCourtBadge && b.courtName && (
              <span className="court-badge">{b.courtName}</span>
            )}{' '}
            <strong>
              {b.red} / {b.white}
            </strong>{' '}
            · {winnerLabel(b)} · {scoreText(b)}
            {b.paperVerified && (
              <span
                className="paper-ok-pill"
                title={
                  b.paperVerifiedBy
                    ? `Matches paper · checked by ${b.paperVerifiedBy}`
                    : 'Matches paper'
                }
              >
                ✓ Matches paper
              </span>
            )}
            {b.initials && (
              <span className="initials-pill" title={`Confirmed by ${b.initials}`}>
                {formatInitials(b.initials)}
              </span>
            )}
          </summary>
          <div className="row spread">
            <div>
              {b.initials && (
                <p>
                  Confirmed by <strong>{b.initials}</strong>
                  {b.latestInitials && b.latestInitials !== b.initials && (
                    <>
                      {' '}
                      · Latest edit by <strong>{b.latestInitials}</strong>
                    </>
                  )}
                </p>
              )}
            </div>
            <div>
              {b.paperVerified ? (
                <small className="muted">
                  ✓ Matches paper
                  {b.paperVerifiedBy ? ` · checked by ${b.paperVerifiedBy}` : ''}
                </small>
              ) : editable ? (
                <button
                  type="button"
                  onClick={() =>
                    send({
                      action: 'verify-paper',
                      boutID: b.id,
                      resultEvent: b.revision || '',
                      initials: operatorName || '',
                    })
                  }
                >
                  Mark as matching paper
                </button>
              ) : (
                <small className="muted">
                  Recorded on {b.courtName || 'another court'}
                </small>
              )}
            </div>
          </div>
          {(b.flags || []).map((flag) => (
            <p key={flag} role="status" className="flag-notice">
              {flag}
            </p>
          ))}
          {(b.marks || []).length > 0 && (
            <p>
              {(b.marks || []).map((m) => recordedMark(m, notation)).join(' · ')}
            </p>
          )}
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
                          h.winner &&
                            winnerLabel({
                              red: b.red,
                              white: b.white,
                              winner: h.winner,
                              outcomeKind: h.outcomeKind,
                              kikenCause: h.kikenCause,
                              affectedSide: h.affectedSide,
                            }),
                          h.winner &&
                            typeof h.scoreKnown === 'boolean' &&
                            scoreText(h),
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
          {editable ? (
            <details>
              <summary>Correct result</summary>
              <ResultForm key={b.revision} correct bout={b} send={send} />
            </details>
          ) : (
            <p className="muted">
              Corrections for {b.courtName || 'other courts'} are handled on that
              court or at Head Table.
            </p>
          )}
        </details>
        )
      })}
    </section>
  )
}
