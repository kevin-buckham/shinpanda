import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { formatClock } from './operator.mjs'
import { markSymbol, projectScoreline } from './scoreline.mjs'
import './display.css'

const PREF_KEY = 'shinpanda.display.prefs'
const CIRCLE_KEY = 'shinpanda.circleRule'

function loadPrefs() {
  try {
    const raw = JSON.parse(localStorage.getItem(PREF_KEY) || '{}')
    return {
      layout: raw.layout === 'call' ? 'call' : 'score',
      style: raw.style === 'ajkf' ? 'ajkf' : 'modern',
      leftSide: raw.leftSide === 'white' ? 'white' : 'red',
      showClock: raw.showClock === true,
    }
  } catch {
    return {
      layout: 'score',
      style: 'modern',
      leftSide: 'red',
      showClock: false,
    }
  }
}

function readClock(bout) {
  if (!bout) return null
  try {
    const saved = JSON.parse(localStorage.getItem('shinpanda.clock.' + bout.id))
    if (
      saved &&
      Number.isFinite(saved.remaining) &&
      Number.isFinite(saved.end)
    ) {
      return {
        ...saved,
        period: Math.max(saved.period || 0, bout.encho || 0),
      }
    }
  } catch {}
  return {
    duration: bout.durationSeconds || 180,
    remaining: bout.durationSeconds || 180,
    end: 0,
    period: bout.encho || 0,
  }
}

function outcomeSummary(b) {
  if (!b || !b.winner) return ''
  if (b.winner === 'draw') return 'Draw (Hikiwake)'
  const name = b[b.winner] || b.winner
  const score = b.scoreKnown ? ` · ${b.redPoints}–${b.whitePoints}` : ''
  if (b.outcomeKind === 'hantei') return `${name} wins (Hantei)${score}`
  if (b.outcomeKind === 'fusen') return `${name} wins (Fusen)`
  if (b.outcomeKind === 'kiken') return `${name} wins (Kiken)`
  return `${name} wins${score}`
}

const wallFmt = new Intl.DateTimeFormat(undefined, {
  hour: 'numeric',
  minute: '2-digit',
})

function AJKFLedger({ bout, scoreline, notation, leftSide }) {
  const rightSide = leftSide === 'red' ? 'white' : 'red'
  const slots = [0, 1, 2]
  const renderSlots = (side) => {
    const line = scoreline[side]
    const pts = line.points
    const ordered = side === rightSide ? [...slots].reverse() : slots
    return (
      <div className={'tv-record ' + side}>
        <div className="tv-points">
          {ordered.map((slotIdx) => {
            const pt = pts[slotIdx]
            return (
              <span
                key={slotIdx}
                className={
                  'tv-point' +
                  (pt?.first ? ' first' : '') +
                  (pt?.encho ? ' encho' : '')
                }
              >
                {pt ? <span>{markSymbol(pt.type, notation)}</span> : ''}
              </span>
            )
          })}
        </div>
        <div className="tv-penalties" aria-label="Hansoku">
          {line.outstandingHansoku ? '△' : '\u00A0'}
        </div>
      </div>
    )
  }

  return (
    <div className="tv-ledger" aria-label="Scoresheet ledger">
      {renderSlots(leftSide)}
      <div className="tv-divider" aria-hidden="true">
        {bout?.winner === 'draw'
          ? '×'
          : scoreline.enchoCount > 0
            ? markSymbol('encho', notation)
            : ''}
      </div>
      {renderSlots(rightSide)}
    </div>
  )
}

function ModernSideCard({
  side,
  name,
  points,
  sideLine,
  notation,
  isWinner,
  showingFinal,
}) {
  const isRed = side === 'red'
  let shownEncho = false
  return (
    <section
      className={
        'tv-modern-side ' +
        (isRed ? 'aka' : 'shiro') +
        (isWinner ? ' is-winner' : '')
      }
    >
      <div className="tv-side-head">
        <div className="tv-side-badges">
          <span className={'tv-tasuki-pill ' + side}>
            {isRed ? 'RED · AKA' : 'WHITE · SHIRO'}
          </span>
          {showingFinal && isWinner && (
            <span className="tv-winner-badge">WINNER</span>
          )}
        </div>
        <div className="tv-marks-inline">
          {sideLine.points.map((pt, i) => {
            const needEncho = pt.encho && !shownEncho
            if (needEncho) shownEncho = true
            return (
              <React.Fragment key={pt.origin || i}>
                {needEncho && (
                  <span className="tv-encho-sep">
                    {markSymbol('encho', notation)}
                  </span>
                )}
                <span className={'tv-mark-glyph' + (pt.first ? ' first' : '')}>
                  {markSymbol(pt.type, notation)}
                </span>
              </React.Fragment>
            )
          })}
          {sideLine.outstandingHansoku && (
            <span className="tv-hansoku-flag" title="Outstanding hansoku">
              △
            </span>
          )}
        </div>
      </div>
      <div className="tv-modern-body">
        <h2 className="tv-competitor">{name}</h2>
        <strong className="tv-big-score">{points}</strong>
      </div>
    </section>
  )
}

function DisplayApp() {
  const initialQuery = useMemo(
    () => new URLSearchParams(location.search),
    [],
  )
  const [sessions, setSessions] = useState([])
  const [sessionID, setSessionID] = useState(
    () => initialQuery.get('session') || '',
  )
  const [session, setSession] = useState(null)
  const [error, setError] = useState('')
  const [prefs, setPrefs] = useState(() => {
    const saved = loadPrefs()
    const qLayout = initialQuery.get('layout')
    const qStyle = initialQuery.get('style')
    const qLeft = initialQuery.get('left')
    const qClock = initialQuery.get('clock')
    return {
      layout: qLayout === 'call' || qLayout === 'score' ? qLayout : saved.layout,
      style: qStyle === 'ajkf' || qStyle === 'modern' ? qStyle : saved.style,
      leftSide: qLeft === 'white' || qLeft === 'red' ? qLeft : saved.leftSide,
      showClock:
        qClock === '1' ? true : qClock === '0' ? false : saved.showClock,
    }
  })
  const [circleRule, setCircleRule] = useState(() => {
    try {
      return localStorage.getItem(CIRCLE_KEY) === 'bout' ? 'bout' : 'side'
    } catch {
      return 'side'
    }
  })
  const [controlsHidden, setControlsHidden] = useState(false)
  const [clearedBoutID, setClearedBoutID] = useState('')
  const [wallTime, setWallTime] = useState(() => wallFmt.format(new Date()))
  const [clockState, setClockState] = useState(null)
  const [now, setNow] = useState(Date.now)

  const sessionIDRef = useRef(sessionID)
  sessionIDRef.current = sessionID

  useEffect(() => {
    try {
      localStorage.setItem(PREF_KEY, JSON.stringify(prefs))
    } catch {}
  }, [prefs])

  useEffect(() => {
    try {
      localStorage.setItem(CIRCLE_KEY, circleRule)
    } catch {}
  }, [circleRule])

  // Wall clock updater (every 10s).
  useEffect(() => {
    const id = setInterval(() => setWallTime(wallFmt.format(new Date())), 10000)
    return () => clearInterval(id)
  }, [])

  const fetchList = useCallback(async () => {
    const res = await fetch('/api/sessions')
    if (!res.ok) throw new Error('Could not load sessions.')
    const data = await res.json()
    const list = (data.sessions || []).filter((s) => !s.unavailable)
    setSessions(list)
    if (!sessionIDRef.current && list.length > 0) {
      const preferred =
        list.find((s) => s.activeBout) ||
        list.find((s) => !s.practice) ||
        list[0]
      setSessionID(preferred.id)
    }
    return list
  }, [])

  const fetchSession = useCallback(async (id) => {
    if (!id) return
    try {
      const res = await fetch('/api/sessions/' + encodeURIComponent(id))
      if (!res.ok) throw new Error('Session unavailable.')
      const detail = await res.json()
      setSession(detail)
      setError('')
    } catch (e) {
      setError(e.message)
    }
  }, [])

  useEffect(() => {
    fetchList().catch((e) => setError(e.message))
  }, [fetchList])

  useEffect(() => {
    if (!sessionID) return
    fetchSession(sessionID)
    const id = setInterval(() => {
      if (!document.hidden) fetchSession(sessionID)
    }, 1500)
    const onVis = () => {
      if (!document.hidden) fetchSession(sessionID)
    }
    document.addEventListener('visibilitychange', onVis)
    return () => {
      clearInterval(id)
      document.removeEventListener('visibilitychange', onVis)
    }
  }, [sessionID, fetchSession])

  const bouts = session?.bouts || []
  const active = bouts.find((b) => b.id === session?.activeBout) || null
  const activeID = active?.id || ''

  // Sync clock from localStorage when active bout changes.
  useEffect(() => {
    setClockState(readClock(active))
    setNow(Date.now())
  }, [activeID, active?.encho, active?.durationSeconds])

  // Real-time BroadcastChannel & storage sync with the Court desk tab.
  useEffect(() => {
    let ch
    try {
      ch = new BroadcastChannel('shinpanda.live')
      ch.onmessage = (e) => {
        const msg = e.data || {}
        if (msg.type === 'session') {
          if (!sessionIDRef.current || msg.sessionID === sessionIDRef.current) {
            fetchSession(msg.sessionID || sessionIDRef.current)
          }
          fetchList().catch(() => {})
        } else if (msg.type === 'clock' && msg.boutID === activeID) {
          setClockState(msg.clock)
          setNow(Date.now())
        }
      }
    } catch {}
    function onStorage(e) {
      if (e.key === CIRCLE_KEY) {
        setCircleRule(e.newValue === 'bout' ? 'bout' : 'side')
      } else if (activeID && e.key === 'shinpanda.clock.' + activeID && e.newValue) {
        try {
          setClockState(JSON.parse(e.newValue))
          setNow(Date.now())
        } catch {}
      }
    }
    window.addEventListener('storage', onStorage)
    return () => {
      if (ch) ch.close()
      window.removeEventListener('storage', onStorage)
    }
  }, [activeID, fetchSession, fetchList])

  // Smooth countdown tick when clock is running.
  useEffect(() => {
    if (!clockState?.end) return
    const tick = () => setNow(Date.now())
    tick()
    const id = setInterval(tick, 150)
    return () => clearInterval(id)
  }, [clockState?.end])

  // Presenter keyboard shortcuts: P toggles controls, F toggles fullscreen.
  useEffect(() => {
    function onKey(e) {
      if (e.metaKey || e.ctrlKey || e.altKey) return
      const tag = e.target?.tagName
      if (tag === 'INPUT' || tag === 'SELECT' || tag === 'TEXTAREA') return
      if (e.key === 'p' || e.key === 'P') {
        setControlsHidden((h) => !h)
      } else if (e.key === 'f' || e.key === 'F') {
        if (!document.fullscreenElement) {
          document.documentElement.requestFullscreen?.().catch(() => {})
        } else {
          document.exitFullscreen?.().catch(() => {})
        }
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  const notation = session?.markNotation || 'latin'
  const queue = session?.queue || []
  const completed = bouts.filter((b) => b.winner)
  const lastCompleted = completed[completed.length - 1] || null
  const displayBout =
    active ||
    (lastCompleted && lastCompleted.id !== clearedBoutID ? lastCompleted : null)
  const showingFinal = Boolean(!active && displayBout)
  const assignment = displayBout
    ? queue.find((q) => q.id === displayBout.id)
    : null
  const upcoming = queue
    .filter((q) => !q.done && q.id !== active?.id)
    .slice(0, prefs.layout === 'call' ? 6 : 3)

  const remaining = clockState
    ? clockState.end
      ? Math.max(0, Math.ceil((clockState.end - now) / 1000))
      : clockState.remaining
    : null
  const clockRunning = Boolean(clockState?.end && remaining > 0)
  const clockExpired = remaining === 0
  const period = Math.max(clockState?.period || 0, active?.encho || 0)

  const scoreline = displayBout
    ? projectScoreline(displayBout.marks || [], circleRule)
    : null
  const leftSide = prefs.leftSide
  const rightSide = leftSide === 'red' ? 'white' : 'red'
  const showDeck = prefs.layout === 'call' || upcoming.length > 0

  const metaHeading = assignment
    ? [assignment.group, assignment.stage, assignment.label]
        .filter(Boolean)
        .join(' · ')
    : session?.name || 'Shinpanda'

  function renderActiveBlock() {
    if (!displayBout) {
      const nextReady = upcoming.find((q) => q.ready) || upcoming[0]
      return (
        <section className="tv-idle" aria-label="Between bouts">
          <div className="tv-idle-inner">
            <span className="tv-idle-kicker">
              {nextReady
                ? 'Up next on ' + (session?.court || 'Court A')
                : 'Standby'}
            </span>
            {nextReady ? (
              <div className="tv-idle-pair">
                <span className="tv-idle-side aka">
                  <span className="tv-tasuki-pill red">RED</span>
                  <strong>{nextReady.red || nextReady.redFeed || 'TBD'}</strong>
                </span>
                <span className="tv-idle-vs">vs</span>
                <span className="tv-idle-side shiro">
                  <span className="tv-tasuki-pill white">WHITE</span>
                  <strong>
                    {nextReady.white || nextReady.whiteFeed || 'TBD'}
                  </strong>
                </span>
              </div>
            ) : (
              <p className="tv-idle-sub">Waiting for next bout to be called…</p>
            )}
            {lastCompleted && (
              <p className="tv-last-result">
                Previous: {lastCompleted.red} vs {lastCompleted.white} —{' '}
                <strong>{outcomeSummary(lastCompleted)}</strong>
              </p>
            )}
          </div>
        </section>
      )
    }

    if (prefs.style === 'ajkf') {
      return (
        <section
          className={'tv-ajkf-board' + (showingFinal ? ' is-final' : '')}
          aria-label={showingFinal ? 'Final scoreboard' : 'Live scoreboard'}
        >
          <div
            className={
              'tv-ajkf-fighter left ' +
              leftSide +
              (showingFinal && displayBout.winner === leftSide
                ? ' is-winner'
                : '')
            }
          >
            <div className="tv-side-badges">
              <span className="tv-ajkf-tag">
                {leftSide === 'red' ? 'RED · AKA' : 'WHITE · SHIRO'}
              </span>
              {showingFinal && displayBout.winner === leftSide && (
                <span className="tv-winner-badge">WINNER</span>
              )}
            </div>
            <h2 className="tv-ajkf-name">{displayBout[leftSide]}</h2>
          </div>
          <AJKFLedger
            bout={displayBout}
            scoreline={scoreline}
            notation={notation}
            leftSide={leftSide}
          />
          <div
            className={
              'tv-ajkf-fighter right ' +
              rightSide +
              (showingFinal && displayBout.winner === rightSide
                ? ' is-winner'
                : '')
            }
          >
            <div className="tv-side-badges">
              {showingFinal && displayBout.winner === rightSide && (
                <span className="tv-winner-badge">WINNER</span>
              )}
              <span className="tv-ajkf-tag">
                {rightSide === 'red' ? 'RED · AKA' : 'WHITE · SHIRO'}
              </span>
            </div>
            <h2 className="tv-ajkf-name">{displayBout[rightSide]}</h2>
          </div>
        </section>
      )
    }

    return (
      <section
        className={'tv-modern-board' + (showingFinal ? ' is-final' : '')}
        aria-label={showingFinal ? 'Final scoreboard' : 'Live scoreboard'}
      >
        {[leftSide, rightSide].map((side) => (
          <ModernSideCard
            key={side}
            side={side}
            name={displayBout[side]}
            points={displayBout[side + 'Points'] || 0}
            sideLine={scoreline[side]}
            notation={notation}
            isWinner={displayBout.winner === side}
            showingFinal={showingFinal}
          />
        ))}
      </section>
    )
  }

  function renderDeckBlock() {
    return (
      <section className="tv-deck" aria-label="On deck reporting order">
        <div className="tv-deck-head">
          <h2>{prefs.layout === 'call' ? 'Reporting order' : 'On deck'}</h2>
          {lastCompleted && active && (
            <span className="tv-prev-pill">
              Last: {outcomeSummary(lastCompleted)}
            </span>
          )}
        </div>
        {upcoming.length === 0 ? (
          <p className="tv-deck-empty">No upcoming bouts queued.</p>
        ) : (
          <table className="tv-deck-table">
            <thead>
              <tr>
                <th className="col-match">Bout</th>
                <th>
                  <span className="tv-side-chip aka">RED · AKA</span>
                </th>
                <th>
                  <span className="tv-side-chip shiro">WHITE · SHIRO</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {upcoming.map((q, idx) => (
                <tr key={q.id} className={idx === 0 ? 'next-up' : ''}>
                  <td className="col-match">
                    <strong>{idx === 0 ? 'NEXT' : q.label || `#${idx + 1}`}</strong>
                    {q.group && <small> · {q.group}</small>}
                  </td>
                  <td>{q.red || q.redFeed || 'Awaiting result'}</td>
                  <td>{q.white || q.whiteFeed || 'Awaiting result'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
    )
  }

  return (
    <div
      className={
        'tv-root layout-' +
        prefs.layout +
        ' style-' +
        prefs.style +
        (controlsHidden ? ' controls-hidden' : '')
      }
    >
      {!controlsHidden ? (
        <header className="tv-toolbar" aria-label="Display controls">
          <a href={sessionID ? `/#session=${encodeURIComponent(sessionID)}` : '/'}>
            ‹ Table desk
          </a>
          {sessions.length > 0 && (
            <label>
              Session
              <select
                value={sessionID}
                onChange={(e) => {
                  const id = e.target.value
                  setSessionID(id)
                  const u = new URL(location.href)
                  u.searchParams.set('session', id)
                  history.replaceState(null, '', u)
                }}
              >
                {sessions.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name} ({s.court || 'Court A'})
                  </option>
                ))}
              </select>
            </label>
          )}
          <label>
            Layout
            <select
              value={prefs.layout}
              onChange={(e) =>
                setPrefs((p) => ({ ...p, layout: e.target.value }))
              }
            >
              <option value="score">Score-first</option>
              <option value="call">Call-first (On deck)</option>
            </select>
          </label>
          <label>
            Style
            <select
              value={prefs.style}
              onChange={(e) =>
                setPrefs((p) => ({ ...p, style: e.target.value }))
              }
            >
              <option value="modern">Modern Aizome</option>
              <option value="ajkf">AJKF Classic</option>
            </select>
          </label>
          <label>
            Left
            <select
              value={prefs.leftSide}
              onChange={(e) =>
                setPrefs((p) => ({ ...p, leftSide: e.target.value }))
              }
            >
              <option value="red">Red</option>
              <option value="white">White</option>
            </select>
          </label>
          <label>
            Circle
            <select
              value={circleRule}
              onChange={(e) => setCircleRule(e.target.value)}
            >
              <option value="side">1st / side</option>
              <option value="bout">1st / bout</option>
            </select>
          </label>
          <label title="Hidden by default so spectators cannot call out time remaining">
            Clock
            <select
              value={prefs.showClock ? 'show' : 'hide'}
              onChange={(e) =>
                setPrefs((p) => ({ ...p, showClock: e.target.value === 'show' }))
              }
            >
              <option value="hide">Hidden (default)</option>
              <option value="show">Show timer</option>
            </select>
          </label>
          {!active && lastCompleted && (
            <button
              type="button"
              onClick={() =>
                setClearedBoutID((cur) =>
                  cur === lastCompleted.id ? '' : lastCompleted.id,
                )
              }
              title="Toggle between keeping the last completed bout on screen and Standby"
            >
              {showingFinal ? 'Clear result' : 'Show last result'}
            </button>
          )}
          <button
            type="button"
            onClick={() => {
              if (!document.fullscreenElement) {
                document.documentElement.requestFullscreen?.().catch(() => {})
              } else {
                document.exitFullscreen?.().catch(() => {})
              }
            }}
          >
            Fullscreen (F)
          </button>
          <button type="button" onClick={() => setControlsHidden(true)}>
            Hide bar (P)
          </button>
        </header>
      ) : (
        <button
          type="button"
          className="tv-restore"
          onClick={() => setControlsHidden(false)}
        >
          Show controls (P)
        </button>
      )}

      <main className="tv-stage">
        {error && (
          <p className="tv-error" role="alert">
            {error}
          </p>
        )}
        <div className="tv-mast">
          <div className="tv-court-id">
            <img src="/referee.png" alt="" className="tv-crest" />
            <span>{session?.court || 'Court A'}</span>
          </div>
          <div className="tv-meta">{metaHeading}</div>
          <div className="tv-clocks">
            {active && prefs.showClock && remaining !== null ? (
              <div
                className={
                  'tv-bout-clock ' +
                  (clockExpired
                    ? 'expired'
                    : clockRunning
                      ? 'running'
                      : 'stopped')
                }
              >
                <span className="tv-clock-tag">
                  {period ? `ENCHO ${period}` : 'REG'}
                </span>
                <strong className="tv-clock-digits">
                  {formatClock(remaining)}
                </strong>
                <span className="tv-clock-pill">
                  {clockExpired
                    ? notation === 'kana'
                      ? '時間です'
                      : 'TIME!'
                    : clockRunning
                      ? 'LIVE'
                      : 'STOP'}
                </span>
              </div>
            ) : active && period > 0 ? (
              <div className="tv-encho-banner" role="status">
                <span>ENCHO{period > 1 ? ` ${period}` : ''}</span>
              </div>
            ) : showingFinal ? (
              <div className="tv-final-banner" role="status">
                <span className="tv-final-pill">FINAL</span>
                <strong>{outcomeSummary(displayBout)}</strong>
              </div>
            ) : null}
            <span className="tv-wall-time">{wallTime}</span>
          </div>
        </div>

        <div
          className={'tv-content' + (!showDeck ? ' single-stage' : '')}
        >
          {prefs.layout === 'call' ? (
            <>
              {renderDeckBlock()}
              {renderActiveBlock()}
            </>
          ) : (
            <>
              {renderActiveBlock()}
              {showDeck && renderDeckBlock()}
            </>
          )}
        </div>
      </main>
    </div>
  )
}

createRoot(document.getElementById('root')).render(<DisplayApp />)
