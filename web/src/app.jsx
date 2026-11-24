import React, { useEffect, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import Competitors from './Preparation'
import { Divisions, SessionSettings } from './DivisionSettings'
import Tiebreak from './Tiebreak'
import CloseFeed from './CloseFeed'
import { Pair, Court, ResultForm, Previous, MarkNotation } from './Court'

const endpoint = '/api/sessions'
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

function Welcome({ sessions, open, create }) {
  const [warnings, setWarnings] = useState([])
  useEffect(() => {
    let active = true,
      timer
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
  return (
    <>
      <h1>Club sessions</h1>
      {warnings.length > 0 && (
        <aside role="status">
          <h2>Laptop check</h2>
          {warnings.map((w) => (
            <p key={w}>{w}</p>
          ))}
          <a href="/status">Review laptop status</a>
        </aside>
      )}
      {sessions.map((s, i) => (
        <article key={s.id}>
          <h2>{s.name}</h2>
          {s.unavailable ? (
            <p role="status">Session unavailable · {s.unavailable}</p>
          ) : (
            <p>
              {dateLabel(s.date)} · {s.court || 'Court A'} · {s.completed} of{' '}
              {s.total} bouts complete
            </p>
          )}
          <button
            disabled={Boolean(s.unavailable)}
            className={i === 0 ? 'primary' : ''}
            onClick={() => open(s.id)}
          >
            Continue {s.name}
          </button>
        </article>
      ))}
      <form
        onSubmit={(e) => {
          e.preventDefault()
          create(fields(e.currentTarget))
        }}
      >
        <h2>Start a club session</h2>
        <label>
          Session name
          <input name="name" required defaultValue="Club practice" />
        </label>
        <button className="primary">Start a club session</button>
      </form>
      <details>
        <summary>Join a tournament · Preview</summary>
        <p>
          A future release will connect this laptop to a running tournament.
        </p>
      </details>
      <details>
        <summary>Open from file or USB · Preview</summary>
        <p>
          A setup file starts a new event. A saved tournament resumes the
          existing event.
        </p>
      </details>
    </>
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
  function card(q) {
    return (
      <article key={q.id} className={q.ready || q.done ? '' : 'waiting'}>
        <small>{[q.group, q.stage, q.label].filter(Boolean).join(' · ')}</small>
        <h3>
          {q.red || q.redFeed || 'Awaiting competitor'} /{' '}
          {q.white || q.whiteFeed || 'Awaiting competitor'}
        </h3>
        {q.conflict && <strong>Pairing needs review</strong>}
        {q.done ? (
          <button onClick={() => inspect(q.id)}>View scorecard</button>
        ) : q.ready ? (
          <div className="buttons">
            {!session.activeBout && (
              <button onClick={() => call(q, false)}>Score live</button>
            )}
            <button onClick={() => call(q, true)}>Enter result</button>
          </div>
        ) : (
          <div>
            <p>{q.started ? 'On court' : 'Awaiting call'}</p>
            {!q.started && !q.conflict && q.redID && q.whiteID && (
              <button onClick={() => call(q, true)}>
                Enter referee result
              </button>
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
      {!visible.length && (
        <div>
          <p>
            {groupFilter && draw
              ? `No bouts in the ${groupFilter} draw yet.`
              : 'No bouts scheduled yet.'}
          </p>
          <button onClick={onPlan}>Plan matches in Divisions</button>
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
                            <h5>Round {round}</h5>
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

function App() {
  const [sessions, setSessions] = useState(null),
    [session, setSession] = useState(null)
  const [view, setView] = useState('Court'),
    [error, setError] = useState(''),
    [busy, setBusy] = useState(false)
  const [paper, setPaper] = useState(null),
    [review, setReview] = useState('')
  const [group, setGroup] = useState('Juniors')
  const [drawGroup, setDrawGroup] = useState('')
  const [quickBout, setQuickBout] = useState(false)
  const lock = useRef(false),
    retry = useRef(null)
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
    setGroup('Juniors')
    setDrawGroup('')
    setQuickBout(false)
    setView((s.bouts || []).length ? 'Court' : 'Divisions')
  }
  function navigate(next) {
    setView(next)
    setReview('')
    setPaper(null)
    setQuickBout(false)
    if (next === 'Draw') setDrawGroup('')
  }
  function openGroup(next, selected) {
    navigate(next)
    if (next === 'Draw') setDrawGroup(selected)
    else if (session.divisions.some((d) => d.group === selected))
      setGroup(selected)
  }
  async function open(id) {
    try {
      enter(await request(endpoint + '/' + encodeURIComponent(id)))
      setError('')
    } catch (e) {
      setError(e.message)
    }
  }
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
      return detail
    } catch (e) {
      setError(e.message)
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
      })
      .catch(() => {})
  const bouts = session?.bouts || [],
    active = bouts.find((b) => b.id === session?.activeBout)
  const startQuickBout = active
    ? undefined
    : () => {
        navigate('Court')
        setQuickBout(true)
      }
  const upcoming = (session?.queue || [])
    .filter((q) => q.ready && !q.done && q.id !== active?.id)
    .slice(0, 3)
  async function call(q, fromPaper) {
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
  return (
    <>
      <header>
        <div>
          <img src="/referee.png" alt="" />
          <b>Shinpanda</b>
        </div>
        <nav>
          <a href="/status">Laptop settings &amp; status</a>
          <form method="post" action="/quit">
            <button>Quit</button>
          </form>
        </nav>
      </header>
      <main>
        {error && <p role="alert">{error}</p>}
        <fieldset disabled={busy} aria-busy={busy}>
          {!session ? (
            sessions === null ? (
              <p>Opening local sessions…</p>
            ) : (
              <Welcome
                sessions={sessions}
                open={open}
                create={(body) =>
                  save(endpoint, body)
                    .then(enter)
                    .catch(() => {})
                }
              />
            )
          ) : (
            <MarkNotation.Provider value={session.markNotation || 'latin'}>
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
                <button
                  className="session-settings"
                  aria-current={
                    view === 'Session settings' ? 'page' : undefined
                  }
                  onClick={() => navigate('Session settings')}
                >
                  Session settings
                </button>
              </div>
              <p className="eyebrow">
                {session.court || 'Court A'} · {dateLabel(session.date)}
              </p>
              <h1>{session.name}</h1>
              <nav className="tabs" aria-label="Session">
                {[
                  'Divisions',
                  'Competitors',
                  'Court',
                  'Reporting order',
                  'Draw',
                  'Results',
                ].map((v) => (
                  <button
                    key={v}
                    aria-current={view === v ? 'page' : undefined}
                    onClick={() => navigate(v)}
                  >
                    {v}
                  </button>
                ))}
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
              {view === 'Session settings' && (
                <SessionSettings session={session} act={act} />
              )}
              {['Court', 'Reporting order', 'Draw', 'Results'].includes(
                view,
              ) && <CloseFeed session={session} act={act} />}
              {view === 'Court' && (
                <>
                  {paper ? (
                    <article>
                      <h2>Paper result</h2>
                      <h3>
                        {paper.red} / {paper.white}
                      </h3>
                      <ResultForm bout={paper} send={confirmPaper} paper />
                      <button onClick={() => setPaper(null)}>
                        Back to court
                      </button>
                    </article>
                  ) : active ? (
                    <Court
                      key={active.id}
                      bout={active}
                      assignment={session.queue?.find(
                        (q) => q.id === active.id,
                      )}
                      send={send}
                    />
                  ) : quickBout || !upcoming.length ? (
                    <Pair send={send} roster={session.roster || []} />
                  ) : null}
                  {upcoming.length > 0 && (
                    <section>
                      <h2>Up next</h2>
                      {upcoming.map((q) => (
                        <article key={q.id}>
                          <small>
                            {q.group} · {q.label}
                          </small>
                          <h3>
                            {q.red || q.redFeed || 'Awaiting competitor'} /{' '}
                            {q.white || q.whiteFeed || 'Awaiting competitor'}
                          </h3>
                          {q.ready && !paper && (
                            <div className="buttons">
                              {!active && (
                                <button onClick={() => call(q, false)}>
                                  Score live
                                </button>
                              )}
                              <button onClick={() => call(q, true)}>
                                Enter result
                              </button>
                            </div>
                          )}
                        </article>
                      ))}
                    </section>
                  )}
                  {!active && !paper && !quickBout && upcoming.length > 0 && (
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
                    bouts={bouts
                      .filter((b) => b.winner)
                      .slice(-3)
                      .reverse()}
                    send={send}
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
                  <Previous
                    opened={review}
                    bouts={bouts
                      .filter((b) => b.winner && (!review || b.id === review))
                      .reverse()}
                    send={send}
                  />
                  {review && (
                    <button onClick={() => setReview('')}>
                      All completed bouts
                    </button>
                  )}
                  <h2>Placements</h2>
                  {(session.placements || []).map((p, i) => (
                    <p key={i}>
                      {p.group} · {p.label} ·{' '}
                      {[p.name, p.pending].filter(Boolean).join(' · ') ||
                        'Awaiting result'}
                    </p>
                  ))}
                  <Tiebreak session={session} act={act} />
                </>
              )}
            </MarkNotation.Provider>
          )}
        </fieldset>
      </main>
    </>
  )
}
createRoot(document.getElementById('root')).render(<App />)
