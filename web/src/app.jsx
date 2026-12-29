import React, { useEffect, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import Competitors from './Preparation'
import { Divisions, SessionSettings } from './DivisionSettings'
import Tiebreak from './Tiebreak'
import CloseFeed from './CloseFeed'
import {
  Pair,
  Court,
  ResultForm,
  Previous,
  MarkNotation,
  OperatorContext,
  winnerLabel,
} from './Court'
import Glossary from './Glossary'
import LaptopStatusModal from './LaptopStatusModal'
import SyncPanel, { JoinTaikaiCard, SyncStatusFooter } from './SyncPanel'
import FloorBoard from './FloorBoard'
import { useBoutTimer } from './Timer'
import { formatBoutContext } from './bout-label.mjs'
import { formatClock, formatInitials } from './operator.mjs'

const endpoint = '/api/sessions'
const TAB_ID =
  typeof crypto !== 'undefined' && crypto.randomUUID
    ? crypto.randomUUID()
    : String(Math.random())
const fields = (form) => Object.fromEntries(new FormData(form))

function dateLabel(date) {
  // Session dates identify the organizer’s local calendar day.
  const timestamp = Date.parse(
    /^\d{4}-\d{2}-\d{2}$/.test(date) ? date + 'T12:00:00' : date,
  )
  return Number.isFinite(timestamp)
    ? new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' }).format(
        timestamp,
      )
    : date
}

async function request(url, body) {
  const response = await fetch(
    url,
    body
      ? {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        }
      : {},
  )
  if (!response.ok) {
    const message = await response.text()
    let detail = message
    try {
      detail = JSON.parse(message).error || message
    } catch {}
    throw new Error(detail)
  }
  return response.json()
}

function Welcome({ sessions, open, create, openPractice, openStatus, onRemoved, onJoined }) {
  const [warnings, setWarnings] = useState([])
  const [planPreset, setPlanPreset] = useState('club')
  const [planName, setPlanName] = useState('Club practice')
  const [confirmRemove, setConfirmRemove] = useState('')
  const [removing, setRemoving] = useState(false)
  const planNameTouched = useRef(false)

  async function removeSession(id) {
    setRemoving(true)
    try {
      const res = await fetch('/api/sessions/' + encodeURIComponent(id), {
        method: 'DELETE',
      })
      if (!res.ok) throw new Error('Could not remove session from laptop.')
      setConfirmRemove('')
      if (onRemoved) onRemoved()
    } catch {
      setConfirmRemove('')
    } finally {
      setRemoving(false)
    }
  }

  function selectPreset(next) {
    setPlanPreset(next)
    if (!planNameTouched.current) {
      setPlanName(next === 'taikai' ? 'Club Taikai' : 'Club practice')
    }
  }

  useEffect(() => {
    let active = true
    let timer
    async function check() {
      try {
        const status = await request('/api/laptop-check')
        if (!active) return
        setWarnings(status.warnings || [])
        if (status.pending) timer = setTimeout(check, 1000)
      } catch {
        if (active) setWarnings(['The laptop check could not be read.'])
      }
    }
    check()
    return () => {
      active = false
      clearTimeout(timer)
    }
  }, [])

  const realSessions = sessions.filter((s) => !s.practice)
  const existingPractice = sessions.find((s) => s.practice)

  return (
    <>
      <h1>Shinpanda</h1>
      <p className="lead">
        Offline kendo scoring and tournament desk. Saved locally.
      </p>

      {warnings.length > 0 && (
        <aside role="status" className="warn-box">
          <h2>Laptop check</h2>
          {warnings.map((w) => (
            <p key={w}>{w}</p>
          ))}
          <button type="button" onClick={openStatus}>
            Review status
          </button>
        </aside>
      )}

      {realSessions.length > 0 && (
        <section className="welcome-continue">
          <h2>Continue</h2>
          {realSessions.map((s, i) => (
            <article key={s.id} className="session-card">
              <div className="row spread">
                <div>
                  <h3>{s.name}</h3>
                  {s.unavailable ? (
                    <p role="status">Unavailable · {s.unavailable}</p>
                  ) : (
                    <p className="muted">
                      {dateLabel(s.date)} · {s.court || 'Court A'} ·{' '}
                      {s.completed}/{s.total} bouts
                      {s.mode === 'whiteboard' && ' · Quick bouts'}
                      {s.mode === 'taikai' && ' · Taikai'}
                    </p>
                  )}
                </div>
                <div className="buttons">
                  <button
                    disabled={Boolean(s.unavailable)}
                    className={i === 0 ? 'primary' : ''}
                    onClick={() => open(s.id)}
                  >
                    Continue
                  </button>
                  {confirmRemove === s.id ? (
                    <>
                      <button
                        type="button"
                        className="danger"
                        disabled={removing}
                        onClick={() => removeSession(s.id)}
                      >
                        Confirm remove
                      </button>
                      <button
                        type="button"
                        onClick={() => setConfirmRemove('')}
                      >
                        Cancel
                      </button>
                    </>
                  ) : (
                    <button
                      type="button"
                      onClick={() => setConfirmRemove(s.id)}
                      title="Delete this tournament from this laptop (e.g. after returning a borrowed laptop)"
                    >
                      Remove
                    </button>
                  )}
                </div>
              </div>
            </article>
          ))}
        </section>
      )}

      <section className="welcome-doors" aria-label="Start a new session">
        <h2>Start new</h2>
        <div className="columns door-grid">
          <article className="door-card">
            <div>
              <span className="door-kicker">Zero setup</span>
              <h3>Quick bouts</h3>
              <p className="muted">
                Score Red vs White right away with two names.
              </p>
            </div>
            <form
              className="door-form"
              onSubmit={(e) => {
                e.preventDefault()
                const data = fields(e.currentTarget)
                create({
                  name: data.name,
                  mode: 'whiteboard',
                  attributionPolicy: 'none',
                })
              }}
            >
              <label>
                Session name
                <input
                  name="name"
                  required
                  defaultValue="Quick practice"
                />
              </label>
              <button className="primary">Start</button>
            </form>
          </article>

          <article className="door-card">
            <div>
              <span className="door-kicker">Structured</span>
              <h3>Plan a taikai</h3>
              <p className="muted">
                Divisions, rosters, draws, and exportable results.
              </p>
            </div>
            <form
              className="door-form"
              onSubmit={(e) => {
                e.preventDefault()
                const data = fields(e.currentTarget)
                create({
                  name: data.name,
                  mode: planPreset,
                  attributionPolicy: planPreset === 'taikai' ? 'all' : 'none',
                })
              }}
            >
              <label>
                Event name
                <input
                  name="name"
                  required
                  value={planName}
                  onChange={(e) => {
                    planNameTouched.current = true
                    setPlanName(e.target.value)
                  }}
                />
              </label>
              <fieldset className="preset-radios">
                <legend>Preset</legend>
                <label className="check">
                  <input
                    type="radio"
                    name="preset"
                    value="club"
                    checked={planPreset === 'club'}
                    onChange={() => selectPreset('club')}
                  />
                  Club day (sign-in optional)
                </label>
                <label className="check">
                  <input
                    type="radio"
                    name="preset"
                    value="taikai"
                    checked={planPreset === 'taikai'}
                    onChange={() => selectPreset('taikai')}
                  />
                  Full taikai (sign-in required)
                </label>
              </fieldset>
              <button className="primary">Create event</button>
            </form>
          </article>
        </div>
      </section>

      <JoinTaikaiCard onJoined={onJoined} />

      <article className="practice-card">
        <div className="row spread">
          <div>
            <span className="door-kicker">Sandbox</span>
            <h3>Practice Mode</h3>
            <p className="muted">
              8 sample competitors, draws, and a quick walkthrough. Reset
              anytime.
            </p>
          </div>
          <div className="buttons">
            <button
              type="button"
              className="primary"
              onClick={() => openPractice(false)}
            >
              {existingPractice ? 'Resume practice' : 'Try practice'}
            </button>
            {existingPractice && (
              <button type="button" onClick={() => openPractice(true)}>
                Reset
              </button>
            )}
          </div>
        </div>
      </article>
    </>
  )
}

function PracticeGuide({ onReset }) {
  const [done, setDone] = useState(() => {
    try {
      return JSON.parse(localStorage.getItem('shinpanda.practice.steps')) || {}
    } catch {
      return {}
    }
  })
  const steps = [
    ['call', 'Call a bout from Up next on Court.'],
    ['score', 'Start clock (Space), tap a strike, try Undo or click a mark chip.'],
    ['confirm', 'Record a 2nd ippon and click Confirm result.'],
    ['correct', 'Open Results and try Correct result on a completed bout.'],
    ['export', 'Try Excel (.xlsx), CSV, or Print / PDF from Results.'],
  ]
  const completedSteps = steps.filter(([id]) => done[id]).length
  function toggle(id) {
    const next = { ...done, [id]: !done[id] }
    setDone(next)
    try {
      localStorage.setItem('shinpanda.practice.steps', JSON.stringify(next))
    } catch {}
  }
  return (
    <aside className="practice-banner" role="region" aria-label="Practice mode banner">
      <div className="row spread">
        <div>
          <strong>Practice Mode</strong>
          <small> · Safe sandbox, separate from real sessions.</small>
        </div>
        <button
          type="button"
          onClick={() => {
            setDone({})
            try {
              localStorage.removeItem('shinpanda.practice.steps')
            } catch {}
            onReset()
          }}
        >
          Reset
        </button>
      </div>
      <details>
        <summary>
          Walkthrough checklist ({completedSteps}/{steps.length})
        </summary>
        <ul className="practice-checklist">
          {steps.map(([id, text]) => (
            <li key={id}>
              <label className="check">
                <input
                  type="checkbox"
                  checked={Boolean(done[id])}
                  onChange={() => toggle(id)}
                />
                <span className={done[id] ? 'done-step' : ''}>{text}</span>
              </label>
            </li>
          ))}
        </ul>
      </details>
    </aside>
  )
}

function PairNames({ red, white, winner }) {
  return (
    <span className="pair-names">
      <span className={'pair-side-name' + (winner === 'red' ? ' is-winner' : '')}>
        <span className="tasuki-dot red" aria-label="Red" />
        {red || 'Awaiting competitor'}
      </span>
      <span className="pair-sep" aria-hidden="true">
        vs
      </span>
      <span
        className={'pair-side-name' + (winner === 'white' ? ' is-winner' : '')}
      >
        <span className="tasuki-dot white" aria-label="White" />
        {white || 'Awaiting competitor'}
      </span>
    </span>
  )
}

function Order({
  session,
  call,
  inspect,
  draw,
  groupFilter,
  onFilter,
  onPlan,
}) {
  const queue = session.queue || []
  const courts = session.courts || []
  const multiCourt = courts.length > 1 || session.isMain === false
  const courtNameByID = new Map(courts.map((c) => [c.courtID, c.name]))
  const myCourtIDs = new Set(
    courts.filter((c) => c.isMine).map((c) => c.courtID),
  )
  if (session.courtID) myCourtIDs.add(session.courtID)
  const ownsRow = (q) => {
    if (!multiCourt) return true
    if (myCourtIDs.size === 0) return false
    return !q.courtID || myCourtIDs.has(q.courtID)
  }
  const boutByID = new Map((session.bouts || []).map((b) => [b.id, b]))
  const firstReadyByRound = new Map()
  for (const q of queue) {
    const key = `${q.courtID || ''}:${q.stageID}:${q.round}`
    if (q.ready && !firstReadyByRound.has(key)) {
      firstReadyByRound.set(key, q.id)
    }
  }
  function card(q) {
    const roundKey = `${q.courtID || ''}:${q.stageID}:${q.round}`
    const isLaterInRound =
      q.ready &&
      firstReadyByRound.has(roundKey) &&
      firstReadyByRound.get(roundKey) !== q.id
    const finished = q.done ? boutByID.get(q.id) : null
    const mine = ownsRow(q)
    const rowCourtName = courtNameByID.get(q.courtID) || ''
    return (
      <article key={q.id} className={q.ready || q.done ? '' : 'waiting'}>
        <small>
          {q.matchCode && <span className="code-badge">{q.matchCode}</span>}{' '}
          {multiCourt && rowCourtName && (
            <span className="court-badge">{rowCourtName}</span>
          )}{' '}
          {formatBoutContext(q, { includeCode: false })}
        </small>
        <h3>
          <PairNames
            red={q.red || q.redFeed}
            white={q.white || q.whiteFeed}
            winner={finished?.winner}
          />
        </h3>
        {q.conflict && <strong>Pairing needs review</strong>}
        {q.done ? (
          <div className="row spread">
            {finished && (
              <span className="bout-outcome-line">
                <strong>{winnerLabel(finished)}</strong>
                {finished.scoreKnown && (
                  <span className="muted">
                    {' '}
                    · {finished.redPoints}–{finished.whitePoints}
                  </span>
                )}
              </span>
            )}
            <button onClick={() => inspect(q.id)}>View scorecard</button>
          </div>
        ) : !mine ? (
          <p className="muted">
            {q.started
              ? `On ${rowCourtName || 'another court'}`
              : `Assigned to ${rowCourtName || 'another court'}`}
          </p>
        ) : q.ready ? (
          <div className="buttons">
            {!session.activeBout && (
              <button className="primary" onClick={() => call(q, false, false)}>
                Score live
              </button>
            )}
            <button onClick={() => call(q, true, false)}>
              Record from paper
            </button>
            {!session.activeBout && !draw && isLaterInRound && (
              <button
                type="button"
                className="ghost-btn"
                onClick={() => call(q, false, true)}
                title="Start this bout and rotate earlier bouts in this round to the end"
              >
                Rotate &amp; score
              </button>
            )}
          </div>
        ) : (
          <div>
            <p>{q.started ? 'On court' : 'Waiting'}</p>
            {!q.started && q.redID && q.whiteID && (
              <div className="buttons">
                {!session.activeBout && !q.conflict && (
                  <button onClick={() => call(q, false, false)}>
                    Score live
                  </button>
                )}
                <button onClick={() => call(q, true, false)}>
                  Record from paper
                </button>
              </div>
            )}
          </div>
        )}
      </article>
    )
  }
  const divisions = [...new Set(queue.map((q) => q.group))]
  const visible =
    draw && groupFilter ? divisions.filter((g) => g === groupFilter) : divisions
  return (
    <section>
      <div className="row spread">
        <h2>{draw ? 'Draw' : 'Reporting order'}</h2>
        <div className="buttons">
          {queue.length > 0 && (
            <a
              className="btn-link"
              href={`/api/sessions/${encodeURIComponent(session.id)}/sheets`}
              target="_blank"
              rel="noreferrer"
            >
              Print blank court sheets
            </a>
          )}
          {draw && divisions.length > 0 && (
            <label>
              Division
              <select
                value={groupFilter}
                onChange={(e) => onFilter(e.target.value)}
              >
                <option value="">All divisions</option>
                {divisions.map((g) => (
                  <option key={g}>{g}</option>
                ))}
              </select>
            </label>
          )}
        </div>
      </div>
      {!visible.length && (
        <div>
          <p className="muted">
            {groupFilter && draw
              ? `No bouts in ${groupFilter} yet.`
              : 'No bouts scheduled yet.'}
          </p>
          <button onClick={onPlan}>Open Divisions</button>
        </div>
      )}
      {visible.map((group) => (
        <section key={group}>
          <h3>{group}</h3>
          {draw
            ? [
                ...new Set(
                  queue.filter((q) => q.group === group).map((q) => q.stageID),
                ),
              ].map((stageID) => {
                const rows = queue.filter(
                  (q) => q.group === group && q.stageID === stageID,
                )
                return (
                  <section key={stageID}>
                    <h4>{rows[0].stage}</h4>
                    <div className="ladder">
                      {[...new Set(rows.map((q) => q.round))]
                        .sort((a, b) => a - b)
                        .map((round) => (
                          <section key={round}>
                            <h5>
                              {round === 0 ? 'Play-in' : `Round ${round}`}
                            </h5>
                            {rows.filter((q) => q.round === round).map(card)}
                          </section>
                        ))}
                    </div>
                  </section>
                )
              })
            : queue.filter((q) => q.group === group).map(card)}
        </section>
      ))}
    </section>
  )
}

function DaySummary({ session }) {
  const [audience, setAudience] = useState('public')
  const [templates, setTemplates] = useState([])
  const [templateID, setTemplateID] = useState('standard')
  useEffect(() => {
    fetch('/api/export-templates')
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (d?.templates) setTemplates(d.templates)
      })
      .catch(() => {})
  }, [])
  const pools = session.poolStandings || []
  const placements = session.placements || []
  const activities = session.activities || []
  const completed = (session.bouts || []).filter((b) => b.winner)
  const verifiedCount = completed.filter((b) => b.paperVerified).length
  const openReviews = (session.emptyPlaces || []).length
  const base = `/api/sessions/${encodeURIComponent(session.id)}`
  const qs =
    `?audience=${audience}` +
    (templateID && templateID !== 'standard'
      ? `&template=${encodeURIComponent(templateID)}`
      : '')
  const printQS = `?audience=${audience}`

  return (
    <section className="day-summary">
      <div className="row spread">
        <div>
          <h2>Results &amp; exports</h2>
          <p className="muted">
            {session.completed}/{session.total} bouts
            {completed.length > 0 &&
              ` · ${verifiedCount}/${completed.length} checked against paper`}
            {openReviews > 0 &&
              ` · ${openReviews} consolation ${openReviews === 1 ? 'review' : 'reviews'} open`}
            {' · '}
            {(session.roster || []).length} competitors · {activities.length}{' '}
            {activities.length === 1 ? 'activity' : 'activities'}
          </p>
        </div>
        <div className="buttons" role="group" aria-label="Who is this export for?">
          <small className="confirm-label">Who is this for?</small>
          <button
            type="button"
            className={audience === 'public' ? 'primary' : undefined}
            onClick={() => setAudience('public')}
            title="Public results: hides volunteer names, injury causes, and flags (competitor names as entered are included)"
          >
            Anyone (safe to share)
          </button>
          <button
            type="button"
            className={audience === 'archive' ? 'primary' : undefined}
            onClick={() => setAudience('archive')}
            title="Private organizer record including volunteer names, paper checks, flags, and roster"
          >
            Organizers only (private)
          </button>
        </div>
      </div>
      <div className="buttons export-bar">
        {templates.length > 0 && (
          <label className="inline-select">
            <small className="confirm-label">Template</small>{' '}
            <select
              value={templateID}
              onChange={(e) => setTemplateID(e.target.value)}
            >
              {templates.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.name}
                </option>
              ))}
            </select>
          </label>
        )}
        <a className="btn-link primary" href={`${base}/export.xlsx${qs}`}>
          Excel (.xlsx)
        </a>
        <a className="btn-link" href={`${base}/export.csv${qs}`}>
          CSV
        </a>
        <a
          className="btn-link"
          href={`${base}/print${printQS}`}
          target="_blank"
          rel="noreferrer"
        >
          Print / PDF
        </a>
        {(session.queue || []).length > 0 && (
          <a
            className="btn-link"
            href={`${base}/sheets`}
            target="_blank"
            rel="noreferrer"
          >
            Print blank court sheets
          </a>
        )}
      </div>
      <p className="muted">
        <small>
          {audience === 'public'
            ? 'Omits volunteer names, injury causes, and private flags. Competitor names appear as entered.'
            : 'Private organizer record: includes volunteer names, paper check status, flags, and full roster.'}
        </small>
      </p>

      {placements.length > 0 && (
        <div className="summary-block">
          <h3>Placements</h3>
          <table className="summary-table">
            <thead>
              <tr>
                <th>Division</th>
                <th>Place</th>
                <th>Competitor</th>
                <th>Status</th>
              </tr>
            </thead>
            <tbody>
              {placements.map((p, i) => (
                <tr key={i}>
                  <td>{p.group}</td>
                  <td>{p.label}</td>
                  <td>
                    <strong>{p.name || '—'}</strong>
                  </td>
                  <td>
                    {p.pending || (p.name ? 'Confirmed' : 'Awaiting result')}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {pools.length > 0 && (
        <div className="summary-block">
          <h3>Pool standings</h3>
          <table className="summary-table">
            <thead>
              <tr>
                <th>Division</th>
                <th>Pool</th>
                <th>Rank</th>
                <th>Competitor</th>
                <th>P</th>
                <th>W</th>
                <th>D</th>
                <th>L</th>
                <th>Pts</th>
                <th>Ippon +</th>
                <th>Ippon −</th>
                <th>Status</th>
              </tr>
            </thead>
            <tbody>
              {pools.map((r, i) => (
                <tr key={i}>
                  <td>{r.group}</td>
                  <td>{r.pool || r.group}</td>
                  <td>{r.rank}</td>
                  <td>
                    <strong>{r.name}</strong>
                  </td>
                  <td>{r.played}</td>
                  <td>{r.wins}</td>
                  <td>{r.draws}</td>
                  <td>{r.losses}</td>
                  <td>{r.points}</td>
                  <td>{r.ipponFor}</td>
                  <td>{r.ipponAgainst}</td>
                  <td>{r.status || 'Final'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}

function OperatorSwitcher({ open, name, onSave, onClose }) {
  const [draft, setDraft] = useState(name || '')
  useEffect(() => {
    if (open) setDraft(name || '')
  }, [open, name])
  useEffect(() => {
    if (!open) return
    function onKey(e) {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])
  if (!open) return null
  return (
    <div className="modal-backdrop" role="presentation" onClick={onClose}>
      <aside
        className="modal-panel compact-modal"
        role="dialog"
        aria-modal="true"
        aria-label="Volunteer sign-in"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="row spread">
          <h2>Volunteer sign-in</h2>
          <button type="button" onClick={onClose}>
            Close
          </button>
        </div>
        <p className="muted">
          Full name is saved in the log; initials ({formatInitials(draft) || 'KB'})
          show on court.
        </p>
        <form
          onSubmit={(e) => {
            e.preventDefault()
            onSave(draft.trim())
            onClose()
          }}
        >
          <label>
            Full name
            <input
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              placeholder="e.g. Alex Sato"
              autoFocus
            />
          </label>
          <div className="buttons">
            <button className="primary">Save</button>
            {name && (
              <button
                type="button"
                onClick={() => {
                  onSave('')
                  onClose()
                }}
              >
                Sign out
              </button>
            )}
          </div>
        </form>
      </aside>
    </div>
  )
}

function QuitDialog({ open, activeBout, onCancel }) {
  useEffect(() => {
    if (!open) return
    function onKey(e) {
      if (e.key === 'Escape') onCancel()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onCancel])
  if (!open) return null
  return (
    <div className="modal-backdrop" role="presentation" onClick={onCancel}>
      <aside
        className="modal-panel compact-modal"
        role="dialog"
        aria-modal="true"
        aria-label="Quit Shinpanda"
        onClick={(e) => e.stopPropagation()}
      >
        <h2>Quit Shinpanda?</h2>
        {activeBout ? (
          <p role="alert">
            Bout in progress ({activeBout.red} vs {activeBout.white}). Saved
            marks are safe on disk, but quitting stops the local server.
          </p>
        ) : (
          <p className="muted">
            Stops the local server. All sessions stay saved on this laptop.
          </p>
        )}
        <div className="buttons">
          <form method="post" action="/quit?force=1">
            <button className="danger">Quit</button>
          </form>
          <button type="button" onClick={onCancel}>
            Stay open
          </button>
        </div>
      </aside>
    </div>
  )
}

function App() {
  const [sessions, setSessions] = useState(null)
  const [session, setSession] = useState(null)
  const [view, setView] = useState('Court')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [paper, setPaper] = useState(null)
  const [review, setReview] = useState('')
  const [selectedActiveID, setSelectedActiveID] = useState('')
  const [courtFocusMap, setCourtFocusMap] = useState({})
  const [selectedFocusCourtID, setSelectedFocusCourtID] = useState('')
  const [group, setGroup] = useState('Juniors')
  const [drawGroup, setDrawGroup] = useState('')
  const [quickBout, setQuickBout] = useState(false)
  const [glossaryOpen, setGlossaryOpen] = useState(false)
  const [statusOpen, setStatusOpen] = useState(false)
  const [quitOpen, setQuitOpen] = useState(false)
  const [operatorOpen, setOperatorOpen] = useState(false)
  const [tvRemoteOpen, setTvRemoteOpen] = useState(false)
  const [tvStatusNote, setTvStatusNote] = useState('')
  const [operatorName, setOperatorName] = useState(() => {
    try {
      return localStorage.getItem('shinpanda.operator') || ''
    } catch {
      return ''
    }
  })
  const [theme, setTheme] = useState(() => {
    try {
      const attr = document.documentElement.dataset.theme
      if (attr === 'dark' || attr === 'light') return attr
      const saved = localStorage.getItem('shinpanda.theme')
      if (saved === 'dark' || saved === 'light') return saved
      return window.matchMedia?.('(prefers-color-scheme: dark)').matches
        ? 'dark'
        : 'light'
    } catch {
      return 'light'
    }
  })

  useEffect(() => {
    document.documentElement.dataset.theme = theme
    document.documentElement.style.colorScheme = theme
    try {
      localStorage.setItem('shinpanda.theme', theme)
    } catch {}
  }, [theme])

  useEffect(() => {
    function onStorage(e) {
      if (
        e.key === 'shinpanda.theme' &&
        (e.newValue === 'dark' || e.newValue === 'light')
      ) {
        setTheme(e.newValue)
      }
    }
    window.addEventListener('storage', onStorage)
    return () => window.removeEventListener('storage', onStorage)
  }, [])

  const lock = useRef(false)
  const retry = useRef(null)
  const sessionIDRef = useRef('')
  const revisionRef = useRef(0)
  const tvAckTimerRef = useRef(null)
  sessionIDRef.current = session?.id || ''
  revisionRef.current = session?.revision || 0
  const [tvState, setTvState] = useState({
    status: 'unknown', // 'unknown' | 'connected' | 'pending' | 'no-response'
    court: '',
    screenMode: 'live',
    layout: 'score',
    controlsHidden: false,
  })

  // Keep multiple desk tabs synchronized and track real TV acknowledgements.
  useEffect(() => {
    let ch
    try {
      ch = new BroadcastChannel('shinpanda.live')
      ch.onmessage = (e) => {
        const msg = e.data || {}
        if (
          msg.type === 'session' &&
          msg.sender !== TAB_ID &&
          msg.sessionID &&
          msg.sessionID === sessionIDRef.current &&
          (!msg.revision || msg.revision > revisionRef.current) &&
          !lock.current
        ) {
          request(endpoint + '/' + encodeURIComponent(msg.sessionID))
            .then((detail) => {
              if (
                detail.id === sessionIDRef.current &&
                (detail.revision || 0) >= revisionRef.current
              ) {
                setSession(detail)
              }
            })
            .catch(() => {})
        } else if (
          msg.type === 'tv-ack' &&
          (!msg.sessionID ||
            !sessionIDRef.current ||
            msg.sessionID === sessionIDRef.current)
        ) {
          clearTimeout(tvAckTimerRef.current)
          setTvState({
            status: 'connected',
            court: msg.court || '',
            screenMode: msg.screenMode || 'live',
            layout: msg.layout || 'score',
            controlsHidden: Boolean(msg.controlsHidden),
          })
          setTvStatusNote('')
        } else if (
          msg.type === 'tv-bye' &&
          (!msg.sessionID || msg.sessionID === sessionIDRef.current)
        ) {
          setTvState((cur) => ({ ...cur, status: 'no-response' }))
        }
      }
    } catch {}
    return () => {
      clearTimeout(tvAckTimerRef.current)
      if (ch) ch.close()
    }
  }, [])

  // Reset stale TV state when switching sessions and ping with timeout when TV controls open.
  useEffect(() => {
    clearTimeout(tvAckTimerRef.current)
    setTvState({
      status: 'unknown',
      court: '',
      screenMode: 'live',
      layout: 'score',
      controlsHidden: false,
    })
  }, [session?.id])

  useEffect(() => {
    if (!session?.id || !tvRemoteOpen) return
    let ch
    try {
      ch = new BroadcastChannel('shinpanda.live')
    } catch {
      return
    }
    function ping(showPending) {
      clearTimeout(tvAckTimerRef.current)
      if (showPending) {
        setTvState((cur) => ({ ...cur, status: 'pending' }))
      }
      try {
        ch.postMessage({ type: 'tv-ping', sessionID: session.id })
      } catch {}
      tvAckTimerRef.current = setTimeout(() => {
        setTvState((cur) =>
          cur.status === 'pending' || cur.status === 'connected'
            ? { ...cur, status: 'no-response' }
            : cur,
        )
      }, 1500)
    }
    ping(true)
    const heartbeat = setInterval(() => ping(false), 5000)
    return () => {
      clearInterval(heartbeat)
      clearTimeout(tvAckTimerRef.current)
      ch.close()
    }
  }, [session?.id, tvRemoteOpen])

  function updateOperator(name) {
    setOperatorName(name)
    try {
      localStorage.setItem('shinpanda.operator', name)
    } catch {}
  }

  async function list() {
    const v = await request(endpoint)
    setSessions(v.sessions || [])
  }

  useEffect(() => {
    const id = new URLSearchParams(location.hash.slice(1)).get('session')
    list().catch((e) => setError(e.message))
    if (id) open(id)
  }, [])

  function enter(s) {
    history.replaceState(null, '', '#' + new URLSearchParams({ session: s.id }))
    setSession(s)
    setPaper(null)
    setReview('')
    setSelectedActiveID('')
    setGroup(s.divisions?.[0]?.group || 'Juniors')
    setDrawGroup('')
    const nonMain = s.isMain === false
    setQuickBout(!nonMain && s.mode === 'whiteboard' && !(s.bouts || []).length)
    if (
      nonMain ||
      s.mode === 'whiteboard' ||
      s.practice ||
      (s.bouts || []).length ||
      (s.queue || []).length
    ) {
      setView('Court')
    } else {
      setView('Divisions')
    }
    window.scrollTo(0, 0)
  }

  function navigate(next) {
    setView(next)
    setReview('')
    setPaper(null)
    setQuickBout(false)
    if (next === 'Draw') setDrawGroup('')
    window.scrollTo(0, 0)
  }

  function openGroup(next, selected) {
    navigate(next)
    if (next === 'Draw') setDrawGroup(selected)
    else if (session.divisions?.some((d) => d.group === selected))
      setGroup(selected)
  }

  const refreshSeqRef = useRef(0)

  async function open(id) {
    try {
      enter(await request(endpoint + '/' + encodeURIComponent(id)))
      setError('')
    } catch (e) {
      setError(e.message)
    }
  }

  async function refreshSession(id) {
    const seq = ++refreshSeqRef.current
    try {
      const detail = await request(endpoint + '/' + encodeURIComponent(id))
      if (seq !== refreshSeqRef.current || detail.id !== sessionIDRef.current)
        return
      setSession((cur) => {
        if (cur && cur.id === detail.id && (detail.revision || 0) < (cur.revision || 0)) {
          return cur
        }
        return detail
      })
    } catch {}
  }

  // Automatic monotonic background refresh so Court B sees moved bouts and
  // Head Table sees Court B results live without reloading the page.
  const activeSessionID = session?.id || ''
  useEffect(() => {
    if (!activeSessionID) return
    let active = true
    const poll = () => {
      if (!active || document.hidden || lock.current) return
      refreshSession(activeSessionID)
    }
    const timer = setInterval(poll, 3000)
    const onVis = () => {
      if (!document.hidden && !lock.current) refreshSession(activeSessionID)
    }
    document.addEventListener('visibilitychange', onVis)
    return () => {
      active = false
      clearInterval(timer)
      document.removeEventListener('visibilitychange', onVis)
    }
  }, [activeSessionID])

  async function save(url, body) {
    if (lock.current) throw new Error('Another save is in progress')
    lock.current = true
    setBusy(true)
    setError('')
    const key = JSON.stringify([url, body])
    if (retry.current?.key !== key)
      retry.current = { key, id: crypto.randomUUID() }
    try {
      const detail = await request(url, {
        ...body,
        requestID: retry.current.id,
      })
      retry.current = null
      setSession(detail)
      try {
        const ch = new BroadcastChannel('shinpanda.live')
        ch.postMessage({
          type: 'session',
          sender: TAB_ID,
          sessionID: detail.id,
          revision: detail.revision || 0,
        })
        ch.close()
      } catch {}
      return detail
    } catch (e) {
      const msg =
        e.message && e.message.toLowerCase().includes('fetch')
          ? 'Not saved — Shinpanda stopped responding. Write the result on paper, then refresh or reopen Shinpanda.'
          : e.message
      setError(msg)
      // Refresh session quietly on any failed save so stale tabs immediately see current state.
      if (sessionIDRef.current && url.includes(sessionIDRef.current)) {
        request(endpoint + '/' + encodeURIComponent(sessionIDRef.current))
          .then((detail) => {
            if (detail.id === sessionIDRef.current) setSession(detail)
          })
          .catch(() => {})
      }
      throw e
    } finally {
      lock.current = false
      setBusy(false)
    }
  }

  const act = (body) =>
    save(endpoint + '/' + encodeURIComponent(session.id), body)

  const send = (body) =>
    act(body)
      .then(() => {
        if (body.action === 'start') navigate('Court')
        return true
      })
      .catch(() => false)

  const isMainStation = session?.isMain !== false
  const isMultiCourt = (session?.courts || []).length > 1 || !isMainStation
  const myCourtID = session?.courtID || ''
  const myCourtIDs = new Set(
    (session?.courts || []).filter((c) => c.isMine).map((c) => c.courtID),
  )
  if (myCourtID) myCourtIDs.add(myCourtID)
  const ownsQueueRow = (q) => {
    if (!isMultiCourt) return true
    if (myCourtIDs.size === 0) return false
    return !q.courtID || myCourtIDs.has(q.courtID)
  }
  const ownsBout = (b) => {
    if (!isMultiCourt) return true
    if (myCourtIDs.size === 0) return false
    return !b.courtID || myCourtIDs.has(b.courtID)
  }

  const bouts = session?.bouts || []
  const localActiveBouts = bouts.filter((b) => !b.winner && ownsBout(b))
  const active =
    localActiveBouts.find((b) => b.id === selectedActiveID) ||
    bouts.find((b) => b.id === session?.activeBout) ||
    localActiveBouts[0] ||
    null
  const completedBouts = bouts.filter((b) => b.winner)
  const myCompletedBouts = completedBouts.filter(ownsBout)
  const completedCount = completedBouts.length
  const lastCompleted = myCompletedBouts[myCompletedBouts.length - 1] || null
  const lastLiveCompleted =
    [...myCompletedBouts].reverse().find((b) => Boolean(b.startEvent)) || null
  const hasDraw = (session?.activities || []).length > 0
  const isSimpleWhiteboard = session?.mode === 'whiteboard' && !hasDraw

  const startQuickBout =
    active || !isMainStation
      ? undefined
      : () => {
          navigate('Court')
          setQuickBout(true)
        }

  const activeBoutTimer = useBoutTimer(active || null, {
    keyboardEnabled: view === 'Court' && !paper,
    onStartEncho: active
      ? () =>
          send({
            action: 'encho',
            boutID: active.id,
            previous: active.revision || '',
            initials: operatorName || '',
          })
      : undefined,
  })

  const myOwnedCourts = (() => {
    const owned = (session?.courts || []).filter((c) => c.isMine)
    if (owned.length > 0) return owned
    if (session?.courtID) {
      return [{ courtID: session.courtID, name: session.court || 'Court' }]
    }
    return []
  })()
  const myOwnedCourtKey =
    (session?.id || '') + '|' + myOwnedCourts.map((c) => c.courtID).join(',')

  useEffect(() => {
    if (!session?.id || myOwnedCourts.length === 0) {
      setCourtFocusMap({})
      return
    }
    const next = {}
    for (const c of myOwnedCourts) {
      try {
        const saved = localStorage.getItem(
          `shinpanda.courtFocus.${session.id}.${c.courtID}`,
        )
        if (saved) next[c.courtID] = saved
      } catch {}
    }
    setCourtFocusMap(next)
  }, [myOwnedCourtKey])

  const effectiveFocusCourtID = (() => {
    if (
      selectedFocusCourtID &&
      myOwnedCourts.some((c) => c.courtID === selectedFocusCourtID)
    ) {
      return selectedFocusCourtID
    }
    if (
      active?.courtID &&
      myOwnedCourts.some((c) => c.courtID === active.courtID)
    ) {
      return active.courtID
    }
    if (
      session?.courtID &&
      myOwnedCourts.some((c) => c.courtID === session.courtID)
    ) {
      return session.courtID
    }
    return myOwnedCourts[0]?.courtID || ''
  })()
  const effectiveFocusCourtName =
    myOwnedCourts.find((c) => c.courtID === effectiveFocusCourtID)?.name ||
    session?.court ||
    ''

  function setCourtFocusDivision(divID, divName, courtIDOverride) {
    const cid = courtIDOverride || effectiveFocusCourtID || session?.courtID || ''
    if (cid) {
      setCourtFocusMap((cur) => {
        const next = { ...cur }
        if (divName) next[cid] = divName
        else delete next[cid]
        return next
      })
      if (session?.id) {
        try {
          const key = `shinpanda.courtFocus.${session.id}.${cid}`
          if (divName) localStorage.setItem(key, divName)
          else localStorage.removeItem(key)
        } catch {}
      }
    }
    try {
      const ch = new BroadcastChannel('shinpanda.live')
      ch.postMessage({
        type: 'court-focus',
        sessionID: session?.id || '',
        courtID: cid,
        divisionName: divName || '',
      })
      ch.close()
    } catch {}
    // In single-court mode on Head Table, also persist to server settings.
    if (isMainStation && !isMultiCourt) {
      send({ action: 'active-division', activeDivision: divID || '' })
    }
  }

  const activeDivName =
    (session?.activities || []).length >= 2
      ? isMultiCourt
        ? courtFocusMap[effectiveFocusCourtID] || ''
        : courtFocusMap[effectiveFocusCourtID] ||
          session?.activeDivisionName ||
          ''
      : ''
  const readyQueue = (session?.queue || []).filter((q) => {
    if (!q.ready || q.done || q.id === active?.id || !ownsQueueRow(q)) {
      return false
    }
    // When one laptop owns multiple courts, scope Up next to the selected court
    // so selecting Court B + Juniors never shows Court A's Adults bouts.
    if (isMultiCourt && myOwnedCourts.length > 1 && effectiveFocusCourtID) {
      return (q.courtID || effectiveFocusCourtID) === effectiveFocusCourtID
    }
    return true
  })
  const { focusedQueue, divisionFallback } = (() => {
    if ((session?.activities || []).length < 2 || !activeDivName) {
      return { focusedQueue: readyQueue, divisionFallback: false }
    }
    const fq = readyQueue.filter((q) => q.group === activeDivName)
    return {
      focusedQueue: fq.length > 0 ? fq : readyQueue,
      divisionFallback: Boolean(fq.length === 0 && readyQueue.length > 0),
    }
  })()
  const upcoming = (focusedQueue.length > 0 ? focusedQueue : readyQueue).slice(
    0,
    3,
  )

  async function call(q, fromPaper, rotate = false) {
    if (fromPaper) {
      setPaper(q)
      setView('Court')
      return
    }
    try {
      await act({
        action: 'call',
        boutID: q.id,
        redID: q.redID,
        whiteID: q.whiteID,
        rotate,
      })
      setView('Court')
    } catch {}
  }

  async function confirmPaper(body) {
    try {
      await act({
        ...body,
        boutID: paper.id,
        redID: paper.redID,
        whiteID: paper.whiteID,
      })
      setPaper(null)
    } catch {}
  }

  function sendTVControl(command, extra = {}) {
    try {
      const ch = new BroadcastChannel('shinpanda.live')
      clearTimeout(tvAckTimerRef.current)
      setTvState((cur) => ({ ...cur, status: 'pending' }))
      setTvStatusNote('Command sent — awaiting TV confirmation…')
      ch.postMessage({
        type: 'tv-control',
        sessionID: session?.id || '',
        targetCourtID: session?.courtID || '',
        command,
        ...extra,
      })
      ch.close()
      tvAckTimerRef.current = setTimeout(() => {
        setTvState((cur) =>
          cur.status === 'pending' ? { ...cur, status: 'no-response' } : cur,
        )
        setTvStatusNote('')
      }, 1200)
    } catch {}
  }

  function tvConnectionSummary() {
    if (tvState.status === 'connected') {
      const modeLabel =
        tvState.screenMode === 'privacy'
          ? 'Standby screen'
          : tvState.screenMode === 'calibration'
            ? 'Test screen'
            : tvState.layout === 'call'
              ? 'Live · Big call list'
              : 'Live · Big score'
      return `${tvState.court || session?.court || 'TV'} connected · ${modeLabel}${tvState.controlsHidden ? ' · Bar hidden' : ''}`
    }
    if (tvState.status === 'pending') {
      return tvStatusNote || 'Command sent — awaiting TV confirmation…'
    }
    if (tvState.status === 'no-response') {
      return 'No TV response — open TV display or check the TV tab'
    }
    return 'Extend display: Win+P (Win) · Displays (Mac) · Super+P (Linux)'
  }

  async function openTVWindow() {
    if (!session) return
    const url = `/display?session=${encodeURIComponent(session.id)}`
    let features = 'popup=yes,width=1280,height=720,resizable=yes'
    // Optional progressive enhancement on Chrome/Edge: place on the external screen when unambiguous.
    try {
      if (typeof window.getScreenDetails === 'function') {
        const details = await window.getScreenDetails()
        const others = (details.screens || []).filter(
          (s) => s !== details.currentScreen,
        )
        if (others.length === 1) {
          const t = others[0]
          features = `popup=yes,left=${Math.round(t.availLeft)},top=${Math.round(t.availTop)},width=${Math.round(t.availWidth)},height=${Math.round(t.availHeight)},resizable=yes`
        }
      }
    } catch {
      // Fall back quietly to an ordinary detached popup window.
    }
    const win = window.open(url, 'shinpanda-tv', features)
    if (win) {
      win.focus?.()
    } else {
      window.open(url, '_blank', 'noopener')
    }
  }

  function handleOpenPractice(reset) {
    save('/api/practice', { reset })
      .then(enter)
      .catch(() => {})
  }

  // Progressive disclosure of session tabs: Whiteboard starts uncluttered until a draw exists,
  // and pure Court stations focus on Court, Reporting order, Draw, and Results.
  const visibleTabs = isSimpleWhiteboard
    ? [
        'Court',
        'Competitors',
        'Divisions',
        ...(completedCount > 0 ? ['Results'] : []),
      ]
    : !isMainStation && session?.stationRole === 'court'
      ? [
          'Court',
          ...(hasDraw ? ['Reporting order', 'Draw'] : []),
          ...(hasDraw || completedCount > 0 ? ['Results'] : []),
          'Competitors',
        ]
      : [
          'Divisions',
          'Competitors',
          'Court',
          ...(hasDraw ? ['Reporting order', 'Draw'] : []),
          ...(hasDraw || completedCount > 0 ? ['Results'] : []),
        ]

  const attrPolicy = session?.attributionPolicy || 'none'
  const liveFocus = Boolean(session && view === 'Court' && active && !paper)

  return (
    <div className={liveFocus ? 'app-shell court-live-focus' : 'app-shell'}>
      <header>
        <div className="brand-lockup">
          <img src="/referee.png" alt="" />
          <b>Shinpanda</b>
        </div>
        <nav aria-label="Application">
          {session && (
            <button
              type="button"
              className="operator-pill"
              onClick={() => setOperatorOpen(true)}
              title={
                operatorName
                  ? `Signed in as ${operatorName}. Click to switch volunteer.`
                  : 'Set your name for the bout audit log'
              }
            >
              {operatorName
                ? `${formatInitials(operatorName)} · Switch`
                : attrPolicy === 'all'
                  ? 'Sign in (required)'
                  : 'Sign in'}
            </button>
          )}
          <button type="button" onClick={() => setGlossaryOpen(true)}>
            Glossary
          </button>
          <button type="button" onClick={() => setStatusOpen(true)}>
            Status
          </button>
          <button type="button" onClick={() => setQuitOpen(true)}>
            Quit
          </button>
          <button
            type="button"
            className="theme-toggle"
            aria-pressed={theme === 'dark'}
            aria-label={
              theme === 'dark' ? 'Switch to light view' : 'Switch to dark view'
            }
            title={
              theme === 'dark' ? 'Switch to light view' : 'Switch to dark view'
            }
            onClick={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}
          >
            {theme === 'dark' ? '☀ Light' : '☾ Dark'}
          </button>
        </nav>
      </header>

      <main>
        {error && <p role="alert">{error}</p>}
        {session && active && (view !== 'Court' || Boolean(paper)) && (
          <div
            className="active-bout-minibar row spread"
            role="region"
            aria-label="Active bout in progress"
          >
            <div>
              <strong>On court:</strong>{' '}
              {active.matchCode && (
                <span className="code-badge">{active.matchCode}</span>
              )}{' '}
              {active.red} ({active.redPoints}) vs {active.white} (
              {active.whitePoints})
              {!activeBoutTimer.hidden && (
                <span className="minibar-clock">
                  {' '}
                  · {formatClock(activeBoutTimer.remaining)}{' '}
                  {activeBoutTimer.remaining === 0
                    ? 'TIME!'
                    : activeBoutTimer.running
                      ? 'Running'
                      : 'Stopped'}
                </span>
              )}
            </div>
            <div className="buttons">
              {!activeBoutTimer.hidden && (
                <button
                  type="button"
                  className={activeBoutTimer.running ? 'danger' : 'primary'}
                  disabled={
                    activeBoutTimer.remaining === 0 || activeBoutTimer.decided
                  }
                  onClick={activeBoutTimer.toggle}
                >
                  {activeBoutTimer.running ? 'Stop clock' : 'Start clock'}
                </button>
              )}
              <button
                type="button"
                className="primary"
                onClick={() => {
                  setPaper(null)
                  navigate('Court')
                }}
              >
                Return to court
              </button>
            </div>
          </div>
        )}
        <fieldset disabled={busy} aria-busy={busy}>
          {!session ? (
            sessions === null ? (
              <p>Opening local sessions…</p>
            ) : (
              <Welcome
                sessions={sessions}
                open={open}
                openStatus={() => setStatusOpen(true)}
                openPractice={handleOpenPractice}
                onRemoved={() => list().catch(() => {})}
                onJoined={(id) => {
                  list().catch(() => {})
                  if (id) open(id)
                }}
                create={(body) =>
                  save(endpoint, body)
                    .then(enter)
                    .catch(() => {})
                }
              />
            )
          ) : (
            <OperatorContext.Provider
              value={{
                operatorName,
                attributionPolicy: attrPolicy,
                openOperatorSignIn: () => setOperatorOpen(true),
              }}
            >
              <MarkNotation.Provider value={session.markNotation || 'latin'}>
                {session.practice && (
                  <PracticeGuide onReset={() => handleOpenPractice(true)} />
                )}
                <div className="session-tools">
                  <button
                    className="back"
                    onClick={() =>
                      list()
                        .then(() => {
                          history.replaceState(null, '', location.pathname)
                          setSession(null)
                          setError('')
                        })
                        .catch((e) => setError(e.message))
                    }
                  >
                    ‹ All sessions
                  </button>
                  <div className="buttons">
                    {isSimpleWhiteboard && (
                      <button
                        type="button"
                        onClick={() => navigate('Divisions')}
                      >
                        Organize into a draw
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={openTVWindow}
                      title="Open live external scoreboard / TV display in a detached window"
                    >
                      TV display
                    </button>
                    <button
                      type="button"
                      aria-expanded={tvRemoteOpen}
                      aria-pressed={tvRemoteOpen}
                      onClick={() => setTvRemoteOpen((o) => !o)}
                      title="Control the external TV from the scoring desk"
                    >
                      TV controls
                    </button>
                    {(isMainStation || session?.stationRole === 'standby') && (
                      <button
                        className="session-settings"
                        aria-current={
                          view === 'Floor Board' ? 'page' : undefined
                        }
                        onClick={() => navigate('Floor Board')}
                      >
                        Floor Board
                      </button>
                    )}
                    <button
                      className="session-settings"
                      aria-current={
                        view === 'Sync & Stations' ? 'page' : undefined
                      }
                      onClick={() => navigate('Sync & Stations')}
                    >
                      Sync &amp; Stations
                    </button>
                    {isMainStation && (
                      <button
                        className="session-settings"
                        aria-current={
                          view === 'Session settings' ? 'page' : undefined
                        }
                        onClick={() => navigate('Session settings')}
                      >
                        Session settings
                      </button>
                    )}
                  </div>
                </div>
                <p className="eyebrow">
                  {session.court ||
                    (isMainStation ? 'Head Table' : 'Unassigned station')}{' '}
                  · {dateLabel(session.date)}
                  {session.practice && ' · Practice Mode'}
                </p>
                {tvRemoteOpen && (
                  <div
                    className="tv-remote-bar row spread"
                    role="region"
                    aria-label="External TV controls"
                  >
                    <div className="buttons">
                      <span className="confirm-label">TV:</span>
                      <button
                        type="button"
                        onClick={() =>
                          sendTVControl('layout', { value: 'score' })
                        }
                      >
                        Big score
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          sendTVControl('layout', { value: 'call' })
                        }
                      >
                        Big call list
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          sendTVControl('layout', { value: 'hall' })
                        }
                      >
                        Hall
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          sendTVControl('layout', { value: 'bracket' })
                        }
                      >
                        Brackets
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          sendTVControl('layout', { value: 'results' })
                        }
                      >
                        Results
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          sendTVControl('mode', { value: 'calibration' })
                        }
                      >
                        Test screen
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          sendTVControl('mode', { value: 'privacy' })
                        }
                      >
                        Standby screen
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          sendTVControl('mode', { value: 'live' })
                        }
                      >
                        Resume live
                      </button>
                      <button
                        type="button"
                        onClick={() => sendTVControl('hide-bar')}
                      >
                        {tvState.controlsHidden ? 'Show TV bar' : 'Hide TV bar'}
                      </button>
                      {!active && lastLiveCompleted && (
                        <button
                          type="button"
                          onClick={() =>
                            sendTVControl('clear-result', {
                              boutID: lastLiveCompleted.id,
                            })
                          }
                        >
                          Clear result
                        </button>
                      )}
                    </div>
                    <small
                      className={'tv-ack-status state-' + tvState.status}
                      role="status"
                    >
                      {tvConnectionSummary()}
                    </small>
                  </div>
                )}
                <h1 className="session-title">{session.name}</h1>
                <nav className="tabs" aria-label="Session">
                  {visibleTabs.map((v) => {
                    const openReviews = (session.emptyPlaces || []).length
                    const badge =
                      v === 'Results'
                        ? openReviews > 0
                          ? `${completedCount} · ${openReviews} review`
                          : completedCount > 0
                            ? String(completedCount)
                            : ''
                        : ''
                    return (
                      <button
                        key={v}
                        aria-current={view === v ? 'page' : undefined}
                        onClick={() => navigate(v)}
                      >
                        {v}
                        {badge && <span className="tab-count">{badge}</span>}
                      </button>
                    )
                  })}
                </nav>
                {view === 'Competitors' && (
                  <Competitors
                    session={session}
                    act={act}
                    group={group}
                    onGroupChange={setGroup}
                    onViewDraw={(g) => openGroup('Draw', g)}
                    onPlanDivision={(g) => openGroup('Divisions', g)}
                    onStartBout={startQuickBout}
                  />
                )}
                {view === 'Divisions' && (
                  <Divisions
                    session={session}
                    act={act}
                    group={group}
                    onGroupChange={setGroup}
                    onAddCompetitors={(g) => openGroup('Competitors', g)}
                    onStartBout={startQuickBout}
                    onViewDraw={(g) => openGroup('Draw', g)}
                  />
                )}
                {view === 'Floor Board' && (
                  <FloorBoard
                    session={session}
                    operatorName={operatorName}
                    onInspectBout={(matchID) => {
                      setReview(matchID)
                      setView('Results')
                    }}
                    onOpenSync={() => navigate('Sync & Stations')}
                    onVerifyPaper={(bout, exactRevision) =>
                      act({
                        action: 'verify-paper',
                        boutID: bout.id,
                        resultEvent: exactRevision || bout.revision,
                        initials: operatorName || '',
                      })
                    }
                    onSessionRefresh={() => {
                      refreshSession(session.id)
                      list().catch(() => {})
                    }}
                  />
                )}
                {view === 'Sync & Stations' && (
                  <SyncPanel
                    session={session}
                    sessions={sessions || []}
                    operatorName={operatorName}
                    onInspectBout={(matchID) => {
                      const done = (session.bouts || []).some(
                        (b) => b.id === matchID && b.winner,
                      )
                      if (done) {
                        setReview(matchID)
                        setView('Results')
                      } else {
                        navigate('Reporting order')
                      }
                    }}
                    onSessionRefresh={() => {
                      refreshSession(session.id)
                      list().catch(() => {})
                    }}
                  />
                )}
                {view === 'Session settings' && (
                  <SessionSettings session={session} act={act} />
                )}
                {view === 'Court' && !active && (
                  <CloseFeed
                    session={session}
                    act={act}
                    compact
                    onOpenReview={() => navigate('Results')}
                  />
                )}
                {['Draw', 'Results'].includes(view) && (
                  <CloseFeed session={session} act={act} />
                )}
                {view === 'Court' && (
                  <>
                    {(() => {
                      const notices = (session.moveNotices || []).filter(
                        (m) =>
                          !myCourtID ||
                          m.fromCourtID === myCourtID ||
                          m.toCourtID === myCourtID,
                      )
                      if (notices.length === 0) return null
                      const grouped = []
                      const byRoute = new Map()
                      for (const m of notices.slice(0, 8)) {
                        const key = `${m.fromCourtName}→${m.toCourtName}`
                        if (!byRoute.has(key)) {
                          const entry = {
                            from: m.fromCourtName,
                            to: m.toCourtName,
                            codes: [],
                          }
                          byRoute.set(key, entry)
                          grouped.push(entry)
                        }
                        byRoute.get(key).codes.push(m.matchCode || 'Bout')
                      }
                      return (
                        <div className="notice-box" role="status">
                          <small>
                            <strong>Recent court moves:</strong>{' '}
                            {grouped
                              .map(
                                (g) =>
                                  `${g.codes.join(', ')} moved ${g.from} → ${g.to}`,
                              )
                              .join(' · ')}
                          </small>
                        </div>
                      )
                    })()}
                    {paper ? (
                      <article className="paper-entry-card">
                        <span className="paper-mode-pill">
                          ENTERING PAPER RESULT
                          {paper.matchCode ? ` · ${paper.matchCode}` : ''}
                        </span>
                        <h2>
                          Paper result
                          {paper.matchCode ? ` for ${paper.matchCode}` : ''}
                        </h2>
                        <h3>
                          {paper.red} / {paper.white}
                        </h3>
                        {(() => {
                          const roster = session.roster || []
                          const warnings = []
                          for (const sideID of [paper.redID, paper.whiteID]) {
                            const p = roster.find((x) => x.id === sideID)
                            if (p?.injuryHold) {
                              warnings.push(
                                `${p.name} is on injury hold — record this paper result anyway if it was fought.`,
                              )
                            } else if (p?.status === 'waiting') {
                              warnings.push(
                                `${p.name} is marked temporarily away — record this paper result anyway if they fought.`,
                              )
                            } else if (p?.status === 'withdrawn') {
                              warnings.push(
                                `${p.name} is marked withdrawn — record this paper result anyway if it was fought.`,
                              )
                            }
                          }
                          return warnings.map((w) => (
                            <p key={w} role="status" className="flag-notice">
                              {w}
                            </p>
                          ))
                        })()}
                        <ResultForm
                          bout={paper}
                          send={confirmPaper}
                          paper
                          onCancel={() => setPaper(null)}
                        />
                      </article>
                    ) : active ? (
                      <>
                        {localActiveBouts.length > 1 && (
                          <div
                            className="running-now-bar row"
                            role="region"
                            aria-label="Active bouts on this laptop"
                            style={{ marginBottom: '0.65rem' }}
                          >
                            <small className="confirm-label">
                              Active bouts on this laptop:
                            </small>
                            <div className="buttons">
                              {localActiveBouts.map((ab) => (
                                <button
                                  key={ab.id}
                                  type="button"
                                  className={
                                    ab.id === active.id ? 'primary' : undefined
                                  }
                                  onClick={() => setSelectedActiveID(ab.id)}
                                >
                                  {ab.courtName || 'Court'} ·{' '}
                                  {ab.matchCode || `${ab.red} vs ${ab.white}`}
                                </button>
                              ))}
                            </div>
                          </div>
                        )}
                        <Court
                          key={active.id}
                          bout={active}
                          assignment={session.queue?.find(
                            (q) => q.id === active.id,
                          )}
                          roster={session.roster || []}
                          circleRule={session.circleRule || 'match-first'}
                          timer={activeBoutTimer}
                          send={send}
                        />
                      </>
                    ) : !isMainStation && !myCourtID ? (
                      <article className="session-card">
                        <h2>Waiting for court assignment</h2>
                        <p className="muted">
                          This laptop is connected to <strong>{session.name}</strong>. Ask Head
                          Table to assign it to a court (e.g. Court B) in{' '}
                          <strong>Sync &amp; Stations</strong>.
                        </p>
                        <div className="buttons">
                          <button type="button" onClick={() => navigate('Sync & Stations')}>
                            Open Sync &amp; Stations
                          </button>
                          {hasDraw && (
                            <button type="button" onClick={() => navigate('Reporting order')}>
                              View reporting order
                            </button>
                          )}
                        </div>
                      </article>
                    ) : !isMainStation && !upcoming.length ? (
                      <article className="session-card">
                        <h2>{session.court || 'Court'} · Ready</h2>
                        <p className="muted">
                          No bouts are assigned to <strong>{session.court || 'this court'}</strong>{' '}
                          yet. New bouts will appear here automatically as soon as Head Table moves
                          them over.
                        </p>
                        <div className="buttons">
                          <button type="button" onClick={openTVWindow}>
                            Open Court TV
                          </button>
                          {hasDraw && (
                            <button type="button" onClick={() => navigate('Reporting order')}>
                              View reporting order
                            </button>
                          )}
                        </div>
                      </article>
                    ) : quickBout || !upcoming.length ? (
                      <Pair
                        send={send}
                        roster={session.roster || []}
                        lastBout={lastCompleted}
                      />
                    ) : null}
                    {(() => {
                      const acts = session.activities || []
                      const anyFocusActive =
                        Boolean(activeDivName) ||
                        Object.values(courtFocusMap).some(Boolean)
                      if (
                        myOwnedCourts.length <= 1 &&
                        acts.length < 2 &&
                        !anyFocusActive
                      ) {
                        return null
                      }
                      // Scope divisions to the selected owned court when this laptop
                      // owns multiple courts, or to all owned rows when single-court.
                      const matchesSelectedCourt = (q) => {
                        if (!isMultiCourt) return true
                        if (myOwnedCourts.length > 1 && effectiveFocusCourtID) {
                          return (q.courtID || effectiveFocusCourtID) === effectiveFocusCourtID
                        }
                        return ownsQueueRow(q)
                      }
                      const courtDivs = isMultiCourt
                        ? acts.filter((a) =>
                            (session.queue || []).some(
                              (q) =>
                                !q.done &&
                                matchesSelectedCourt(q) &&
                                q.group === a.group,
                            ),
                          )
                        : acts
                      if (
                        myOwnedCourts.length <= 1 &&
                        courtDivs.length < 2 &&
                        !anyFocusActive
                      ) {
                        return null
                      }
                      return (
                        <div
                          className="running-now-bar row"
                          role="region"
                          aria-label="Division currently running on this court"
                          title="Filters Up next on this court and its local Court TV"
                        >
                          <small className="confirm-label">
                            Running now
                            {myOwnedCourts.length <= 1 && effectiveFocusCourtName
                              ? ` (${effectiveFocusCourtName})`
                              : ''}
                            :
                          </small>
                          {myOwnedCourts.length > 1 && (
                            <select
                              aria-label="Court for division focus"
                              value={effectiveFocusCourtID}
                              onChange={(e) =>
                                setSelectedFocusCourtID(e.target.value)
                              }
                            >
                              {myOwnedCourts.map((c) => (
                                <option key={c.courtID} value={c.courtID}>
                                  {c.name}
                                  {courtFocusMap[c.courtID]
                                    ? ` · ${courtFocusMap[c.courtID]}`
                                    : ''}
                                </option>
                              ))}
                            </select>
                          )}
                          {(courtDivs.length >= 2 || Boolean(activeDivName)) && (
                            <div className="buttons">
                              <button
                                type="button"
                                className={!activeDivName ? 'primary' : undefined}
                                onClick={() =>
                                  setCourtFocusDivision(
                                    '',
                                    '',
                                    effectiveFocusCourtID,
                                  )
                                }
                              >
                                All divisions
                              </button>
                              {courtDivs.map((a) => (
                                <button
                                  key={a.id}
                                  type="button"
                                  className={
                                    activeDivName === a.group
                                      ? 'primary'
                                      : undefined
                                  }
                                  onClick={() =>
                                    setCourtFocusDivision(
                                      a.id,
                                      a.group,
                                      effectiveFocusCourtID,
                                    )
                                  }
                                >
                                  {a.group}
                                </button>
                              ))}
                            </div>
                          )}
                        </div>
                      )
                    })()}
                    {upcoming.length > 0 && (
                      <section>
                        <h2>
                          Up next
                          {myOwnedCourts.length > 1 && effectiveFocusCourtName
                            ? ` · ${effectiveFocusCourtName}`
                            : ''}
                          {activeDivName && !divisionFallback
                            ? ` · ${activeDivName}`
                            : ''}
                        </h2>
                        {divisionFallback && (
                          <p className="muted">
                            No {activeDivName} bouts ready. Showing all
                            divisions.
                          </p>
                        )}
                        {upcoming.map((q) => (
                          <article key={q.id}>
                            <small>
                              {q.matchCode && (
                                <span className="code-badge">
                                  {q.matchCode}
                                </span>
                              )}{' '}
                              {formatBoutContext(q, { includeCode: false })}
                            </small>
                            <h3>
                              <PairNames
                                red={q.red || q.redFeed}
                                white={q.white || q.whiteFeed}
                              />
                            </h3>
                            {q.ready && !paper && (
                              <div className="buttons">
                                {!active && (
                                  <button
                                    className="primary"
                                    onClick={() => call(q, false, false)}
                                  >
                                    Score live
                                  </button>
                                )}
                                <button onClick={() => call(q, true, false)}>
                                  Record from paper
                                </button>
                              </div>
                            )}
                          </article>
                        ))}
                      </section>
                    )}
                    {isMainStation && !active && !paper && !quickBout && upcoming.length > 0 && (
                      <details>
                        <summary>Start an unscheduled bout</summary>
                        <Pair
                          send={send}
                          roster={session.roster || []}
                          showTitle={false}
                        />
                      </details>
                    )}
                    <Previous
                      hideEmpty
                      bouts={myCompletedBouts.slice(-3).reverse()}
                      send={send}
                      canEditBout={(b) => isMainStation || ownsBout(b)}
                    />
                  </>
                )}
                {(view === 'Reporting order' || view === 'Draw') && (
                  <Order
                    draw={view === 'Draw'}
                    session={session}
                    groupFilter={drawGroup}
                    onFilter={setDrawGroup}
                    onPlan={() =>
                      openGroup(
                        'Divisions',
                        (view === 'Draw' && drawGroup) || group,
                      )
                    }
                    call={call}
                    inspect={(id) => {
                      setReview(id)
                      setView('Results')
                    }}
                  />
                )}
                {view === 'Results' && (
                  <>
                    <DaySummary session={session} />
                    <Previous
                      opened={review}
                      showPaperFilter={!review}
                      showCourtBadge={isMultiCourt}
                      canEditBout={(b) => isMainStation || ownsBout(b)}
                      bouts={bouts
                        .filter(
                          (b) => b.winner && (!review || b.id === review),
                        )
                        .reverse()}
                      send={send}
                    />
                    {review && (
                      <button onClick={() => setReview('')}>
                        All completed bouts
                      </button>
                    )}
                    <Tiebreak session={session} act={act} />
                  </>
                )}
                <SyncStatusFooter
                  sessionID={session.id}
                  onOpenSync={() => navigate('Sync & Stations')}
                />
              </MarkNotation.Provider>
            </OperatorContext.Provider>
          )}
        </fieldset>
      </main>

      <Glossary open={glossaryOpen} onClose={() => setGlossaryOpen(false)} />
      <LaptopStatusModal
        open={statusOpen}
        onClose={() => setStatusOpen(false)}
        activeSessionID={session?.id || ''}
        activeSessionName={session?.name || ''}
        onRestored={(restoredID) => {
          list().catch(() => {})
          if (restoredID) open(restoredID)
        }}
      />
      <OperatorSwitcher
        open={operatorOpen}
        name={operatorName}
        onSave={updateOperator}
        onClose={() => setOperatorOpen(false)}
      />
      <QuitDialog
        open={quitOpen}
        activeBout={active}
        onCancel={() => setQuitOpen(false)}
      />
    </div>
  )
}

createRoot(document.getElementById('root')).render(<App />)
