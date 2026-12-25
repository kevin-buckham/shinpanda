import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { compactCompetitorName, formatBoutContext } from './bout-label.mjs'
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
      safeMargin: raw.safeMargin === true,
    }
  } catch {
    return {
      layout: 'score',
      style: 'modern',
      leftSide: 'red',
      safeMargin: false,
    }
  }
}

// Only read an actual desk-written clock from localStorage — never synthesize
// fake remaining time from bout duration on a remote or unclocked display.
function readLiveDeskClock(boutID) {
  if (!boutID) return null
  try {
    const raw = localStorage.getItem('shinpanda.clock.' + boutID)
    if (!raw) return null
    const saved = JSON.parse(raw)
    if (
      saved &&
      Number.isFinite(saved.remaining) &&
      Number.isFinite(saved.end)
    ) {
      return saved
    }
  } catch {}
  return null
}

function outcomeSummary(b) {
  if (!b || !b.winner) return ''
  if (b.winner === 'draw') return 'Draw (Hikiwake)'
  const rawName = b[b.winner] || b.winner
  const name = compactCompetitorName(rawName, b.group).name
  const score = b.scoreKnown ? ` · ${b.redPoints}–${b.whitePoints}` : ''
  if (b.outcomeKind === 'hantei') return `${name} wins (Hantei)${score}`
  if (b.outcomeKind === 'fusen') return `${name} wins (Fusen)${score}`
  if (b.outcomeKind === 'kiken') return `${name} wins (Kiken)${score}`
  return `${name} wins${score}`
}

const wallFmt = new Intl.DateTimeFormat(undefined, {
  hour: 'numeric',
  minute: '2-digit',
})

function AJKFLedger({ bout, scoreline, notation, leftSide }) {
  const rightSide = leftSide === 'red' ? 'white' : 'red'
  if (bout && !bout.scoreKnown) {
    return (
      <div className="tv-ledger unreported" aria-label="Result without detailed score">
        <span className="tv-unreported-label">
          {bout.outcomeKind === 'fusen'
            ? 'Fusen'
            : bout.outcomeKind === 'kiken'
              ? 'Kiken'
              : bout.outcomeKind === 'hantei'
                ? 'Hantei'
                : 'Result recorded'}
        </span>
      </div>
    )
  }

  const slotCount = Math.max(
    3,
    scoreline.red.points.length,
    scoreline.white.points.length,
  )
  const slots = Array.from({ length: slotCount }, (_, i) => i)

  const renderSlots = (side) => {
    const line = scoreline[side]
    const pts = line.points
    const ordered = side === rightSide ? [...slots].reverse() : slots
    return (
      <div className={'tv-record ' + side}>
        <div
          className="tv-points"
          style={{ gridTemplateColumns: `repeat(${slotCount}, 1.32em)` }}
        >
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
  detail,
  points,
  scoreKnown,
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
        {scoreKnown && (
          <div className="tv-marks-inline">
            {sideLine.points.map((pt, i) => {
              const needEncho = pt.encho && !shownEncho
              if (needEncho) shownEncho = true
              return (
                <React.Fragment key={i}>
                  {needEncho && (
                    <span className="tv-encho-sep">
                      {markSymbol('encho', notation)}
                    </span>
                  )}
                  <span
                    className={'tv-mark-glyph' + (pt.first ? ' first' : '')}
                  >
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
        )}
      </div>
      <div className="tv-modern-body">
        <div className="tv-competitor-wrap">
          <h2 className="tv-competitor">{name}</h2>
          {detail && <span className="tv-competitor-detail">{detail}</span>}
        </div>
        {scoreKnown && <strong className="tv-big-score">{points}</strong>}
      </div>
    </section>
  )
}

function CalibrationCard({ court, leftSide, onExit }) {
  const leftRed = leftSide === 'red'
  return (
    <section
      className="tv-calibration"
      aria-label="Court display calibration and privacy check"
    >
      <span className="cal-corner tl" aria-hidden="true">+</span>
      <span className="cal-corner tr" aria-hidden="true">+</span>
      <span className="cal-corner bl" aria-hidden="true">+</span>
      <span className="cal-corner br" aria-hidden="true">+</span>
      <div className="cal-body">
        <span className="cal-kicker">SAMPLE DISPLAY · TEST ONLY</span>
        <h1 className="cal-court">{court || 'COURT A'}</h1>
        <div className="cal-sample-row">
          <div className={'cal-box ' + (leftRed ? 'aka' : 'shiro')}>
            <span>{leftRed ? 'RED · AKA' : 'WHITE · SHIRO'}</span>
            <strong>{leftRed ? '田中 · TANAKA' : 'KIM · キム'}</strong>
            <em>{leftRed ? '◯M  K  △' : '◯コ  ド'}</em>
          </div>
          <div className={'cal-box ' + (leftRed ? 'shiro' : 'aka')}>
            <span>{leftRed ? 'WHITE · SHIRO' : 'RED · AKA'}</span>
            <strong>{leftRed ? 'KIM · キム' : '田中 · TANAKA'}</strong>
            <em>{leftRed ? '◯コ  ド' : '◯M  K  △'}</em>
          </div>
        </div>
        <div className="cal-checks">
          <p>
            <strong>Check 1:</strong> Can you see all four <code>+</code> corner
            markers? (If edges are clipped, switch Margin to 5% safe.)
          </p>
          <p>
            <strong>Check 2:</strong> Is the scoring desk still private on your
            laptop screen? (If mirrored: Windows <code>Win + P</code> → Extend ·
            macOS Displays → Extended · Linux <code>Super + P</code> → Join.)
          </p>
          <p>
            <strong>Check 3:</strong> Do Red and White match the physical court
            from here?
          </p>
        </div>
        <button type="button" className="cal-done" onClick={onExit}>
          Return to live display
        </button>
      </div>
    </section>
  )
}

function PrivacyScreen({ court, sessionName }) {
  return (
    <section className="tv-privacy" aria-label="Privacy standby screen">
      <img src="/referee.png" alt="" className="tv-privacy-crest" />
      <h1>{court || 'Court A'}</h1>
      <p>{sessionName || 'Shinpanda'} · Standby</p>
    </section>
  )
}

function DisplayApp() {
  const initialQuery = useMemo(() => new URLSearchParams(location.search), [])
  const requestedCourt = useMemo(
    () => initialQuery.get('court') || '',
    [initialQuery],
  )
  const [sessions, setSessions] = useState([])
  const [sessionID, setSessionID] = useState(
    () => initialQuery.get('session') || '',
  )
  const [view, setView] = useState(null)
  const [fetchError, setFetchError] = useState('')
  const [lastOkAt, setLastOkAt] = useState(0)
  const [lastOkMono, setLastOkMono] = useState(0)
  const startedMonoRef = useRef(
    typeof performance !== 'undefined' ? performance.now() : 0,
  )
  const [monoNow, setMonoNow] = useState(() =>
    typeof performance !== 'undefined' ? performance.now() : 0,
  )
  const [prefs, setPrefs] = useState(() => {
    const saved = loadPrefs()
    const qLayout = initialQuery.get('layout')
    const qStyle = initialQuery.get('style')
    const qLeft = initialQuery.get('left')
    return {
      layout: qLayout === 'call' || qLayout === 'score' ? qLayout : saved.layout,
      style: qStyle === 'ajkf' || qStyle === 'modern' ? qStyle : saved.style,
      leftSide: qLeft === 'white' || qLeft === 'red' ? qLeft : saved.leftSide,
      safeMargin: saved.safeMargin,
    }
  })
  // Never persist public countdown clock across sessions (D38).
  const [showClock, setShowClock] = useState(
    () => initialQuery.get('clock') === '1',
  )
  // Persist privacy mode in sessionStorage so reloading the TV never flashes live scores.
  const [screenMode, setScreenModeState] = useState(() => {
    try {
      const saved = sessionStorage.getItem('shinpanda.tv.screenMode')
      if (saved === 'privacy' || saved === 'calibration') return saved
    } catch {}
    return 'live'
  })
  const setScreenMode = useCallback((modeOrUpdater) => {
    setScreenModeState((prev) => {
      const next =
        typeof modeOrUpdater === 'function' ? modeOrUpdater(prev) : modeOrUpdater
      try {
        if (next === 'privacy' || next === 'calibration') {
          sessionStorage.setItem('shinpanda.tv.screenMode', next)
        } else {
          sessionStorage.removeItem('shinpanda.tv.screenMode')
        }
      } catch {}
      return next
    })
  }, [])
  const [circleRule, setCircleRule] = useState(() => {
    try {
      const saved = localStorage.getItem(CIRCLE_KEY)
      if (saved === 'side' || saved === 'per-side') return 'per-side'
      return 'match-first'
    } catch {
      return 'match-first'
    }
  })
  const [controlsHidden, setControlsHidden] = useState(false)
  const [fsNotice, setFsNotice] = useState('')
  const [wakeStatus, setWakeStatus] = useState('')
  const [clearedBoutID, setClearedBoutID] = useState('')
  const [wallTime, setWallTime] = useState(() => wallFmt.format(new Date()))
  const [clockState, setClockState] = useState(null)
  const [now, setNow] = useState(Date.now)

  const sessionIDRef = useRef(sessionID)
  sessionIDRef.current = sessionID
  const reqSeqRef = useRef(0)
  const inFlightRef = useRef(false)
  const pendingFetchRef = useRef(false)

  // Persist visual preferences (excluding showClock).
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

  // Restore session-scoped clearedBoutID so reloading doesn't resurrect cleared results.
  useEffect(() => {
    if (!sessionID) return
    try {
      setClearedBoutID(
        sessionStorage.getItem('shinpanda.tv.cleared.' + sessionID) || '',
      )
    } catch {
      setClearedBoutID('')
    }
  }, [sessionID])

  const updateCleared = useCallback(
    (id) => {
      setClearedBoutID(id)
      if (!sessionIDRef.current) return
      try {
        if (id) {
          sessionStorage.setItem(
            'shinpanda.tv.cleared.' + sessionIDRef.current,
            id,
          )
        } else {
          sessionStorage.removeItem(
            'shinpanda.tv.cleared.' + sessionIDRef.current,
          )
        }
      } catch {}
    },
    [],
  )

  // Screen Wake Lock while presenting.
  useEffect(() => {
    let lock = null
    let cancelled = false
    async function acquire() {
      if (!('wakeLock' in navigator)) {
        setWakeStatus('unavailable')
        return
      }
      try {
        lock = await navigator.wakeLock.request('screen')
        if (cancelled) {
          lock.release?.().catch(() => {})
          return
        }
        setWakeStatus('active')
        lock.addEventListener?.('release', () => {
          if (!cancelled) setWakeStatus('released')
        })
      } catch {
        if (!cancelled) setWakeStatus('unavailable')
      }
    }
    acquire()
    const onVis = () => {
      if (!document.hidden) acquire()
    }
    document.addEventListener('visibilitychange', onVis)
    return () => {
      cancelled = true
      document.removeEventListener('visibilitychange', onVis)
      lock?.release?.().catch(() => {})
    }
  }, [])

  // 1-second heartbeat ticker for monotonic freshness detection and wall clock.
  useEffect(() => {
    const id = setInterval(() => {
      const t = Date.now()
      setNow(t)
      if (typeof performance !== 'undefined') setMonoNow(performance.now())
      setWallTime(wallFmt.format(new Date(t)))
    }, 1000)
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

  // Non-starving display refresh: keep at most one request in flight and coalesce
  // additional triggers instead of aborting slow responses every 1.5s.
  const fetchDisplay = useCallback(
    async (id) => {
      if (!id) return
      if (inFlightRef.current) {
        pendingFetchRef.current = true
        return
      }
      inFlightRef.current = true
      pendingFetchRef.current = false
      const seq = ++reqSeqRef.current
      const courtQS = requestedCourt
        ? '?court=' + encodeURIComponent(requestedCourt)
        : ''
      try {
        const res = await fetch(
          '/api/display/' + encodeURIComponent(id) + courtQS,
        )
        if (!res.ok) throw new Error('Display feed unavailable.')
        const detail = await res.json()
        if (seq !== reqSeqRef.current || id !== sessionIDRef.current) return
        setView(detail)
        setLastOkAt(Date.now())
        if (typeof performance !== 'undefined') {
          const m = performance.now()
          setLastOkMono(m)
          setMonoNow(m)
        }
        setFetchError('')
        if (detail.circleRule) setCircleRule(detail.circleRule)
        // Enforce D38: formal tournaments never allow a public countdown clock.
        if (detail.formal) setShowClock(false)
      } catch (e) {
        if (seq === reqSeqRef.current) setFetchError(e.message)
      } finally {
        inFlightRef.current = false
        if (pendingFetchRef.current && sessionIDRef.current) {
          pendingFetchRef.current = false
          fetchDisplay(sessionIDRef.current)
        }
      }
    },
    [requestedCourt],
  )

  useEffect(() => {
    if (!initialQuery.get('session')) {
      fetchList().catch((e) => setFetchError(e.message))
    }
  }, [fetchList, initialQuery])

  useEffect(() => {
    if (!sessionID) return
    fetchDisplay(sessionID)
    const id = setInterval(() => {
      if (!document.hidden) fetchDisplay(sessionID)
    }, 1500)
    const onVis = () => {
      if (!document.hidden) fetchDisplay(sessionID)
    }
    document.addEventListener('visibilitychange', onVis)
    return () => {
      clearInterval(id)
      document.removeEventListener('visibilitychange', onVis)
    }
  }, [sessionID, fetchDisplay])

  const active = view?.active || null
  const activeID = active?.id || ''
  const lastCompleted = view?.lastCompleted || null
  const lastCompletedIDRef = useRef('')
  lastCompletedIDRef.current = lastCompleted?.id || ''

  // Sync desk clock only from actual localStorage clock state (never synthesized).
  useEffect(() => {
    setClockState(readLiveDeskClock(activeID))
  }, [activeID, active?.encho])

  // Real-time BroadcastChannel & storage sync with the Court desk tab,
  // including live state acknowledgements so the desk knows the TV actually received commands.
  const screenModeRef = useRef(screenMode)
  screenModeRef.current = screenMode
  const layoutRef = useRef(prefs.layout)
  layoutRef.current = prefs.layout
  const controlsHiddenRef = useRef(controlsHidden)
  controlsHiddenRef.current = controlsHidden
  const courtNameRef = useRef(view?.court || 'Court A')
  courtNameRef.current = view?.court || 'Court A'

  const sendAck = useCallback((ch, overrides = {}) => {
    if (!ch) return
    try {
      ch.postMessage({
        type: 'tv-ack',
        sessionID: sessionIDRef.current,
        court: courtNameRef.current,
        screenMode: overrides.screenMode ?? screenModeRef.current,
        layout: overrides.layout ?? layoutRef.current,
        controlsHidden: overrides.controlsHidden ?? controlsHiddenRef.current,
        ts: Date.now(),
      })
    } catch {}
  }, [])

  useEffect(() => {
    let ch
    try {
      ch = new BroadcastChannel('shinpanda.live')
      sendAck(ch)
      ch.onmessage = (e) => {
        const msg = e.data || {}
        if (msg.type === 'tv-ping') {
          if (!msg.sessionID || msg.sessionID === sessionIDRef.current) {
            sendAck(ch)
          }
        } else if (msg.type === 'session') {
          if (!sessionIDRef.current || msg.sessionID === sessionIDRef.current) {
            fetchDisplay(msg.sessionID || sessionIDRef.current)
          }
        } else if (msg.type === 'clock' && msg.boutID === activeID) {
          setClockState(msg.clock)
          setNow(Date.now())
        } else if (
          msg.type === 'tv-control' &&
          (!msg.sessionID || msg.sessionID === sessionIDRef.current)
        ) {
          if (msg.command === 'layout') {
            const nextLayout = msg.value === 'call' ? 'call' : 'score'
            const nextMode =
              screenModeRef.current === 'privacy' ? 'privacy' : 'live'
            setPrefs((p) => ({ ...p, layout: nextLayout }))
            setScreenMode(nextMode)
            sendAck(ch, { layout: nextLayout, screenMode: nextMode })
          } else if (msg.command === 'mode') {
            const nextMode =
              msg.value === 'calibration' || msg.value === 'privacy'
                ? msg.value
                : 'live'
            setScreenMode(nextMode)
            sendAck(ch, { screenMode: nextMode })
          } else if (msg.command === 'hide-bar') {
            const nextHidden =
              typeof msg.value === 'boolean'
                ? msg.value
                : !controlsHiddenRef.current
            setControlsHidden(nextHidden)
            sendAck(ch, { controlsHidden: nextHidden })
          } else if (msg.command === 'clear-result') {
            const targetID = lastCompletedIDRef.current || msg.boutID || ''
            if (targetID) updateCleared(targetID)
            sendAck(ch)
          } else if (msg.command === 'show-result') {
            setScreenMode('live')
            updateCleared('')
            sendAck(ch, { screenMode: 'live' })
          }
        }
      }
    } catch {}
    function onStorage(e) {
      if (e.key === CIRCLE_KEY) {
        setCircleRule(
          e.newValue === 'side' || e.newValue === 'per-side'
            ? 'per-side'
            : 'match-first',
        )
      } else if (
        activeID &&
        e.key === 'shinpanda.clock.' + activeID &&
        e.newValue
      ) {
        try {
          setClockState(JSON.parse(e.newValue))
          setNow(Date.now())
        } catch {}
      }
    }
    function onUnload() {
      try {
        ch?.postMessage({
          type: 'tv-bye',
          sessionID: sessionIDRef.current,
        })
      } catch {}
    }
    window.addEventListener('storage', onStorage)
    window.addEventListener('beforeunload', onUnload)
    return () => {
      if (ch) ch.close()
      window.removeEventListener('storage', onStorage)
      window.removeEventListener('beforeunload', onUnload)
    }
  }, [activeID, fetchDisplay, updateCleared, sendAck, setScreenMode])

  // Broadcast updated TV state whenever mode, layout, bar visibility, or session changes locally.
  useEffect(() => {
    let ch
    try {
      ch = new BroadcastChannel('shinpanda.live')
      sendAck(ch)
    } catch {}
    return () => ch?.close()
  }, [screenMode, prefs.layout, controlsHidden, sessionID, view?.court, sendAck])

  // Smooth countdown tick only when desk clock is actively running and shown.
  const canShowClock = Boolean(showClock && !view?.formal && clockState)
  useEffect(() => {
    if (!canShowClock || !clockState?.end) return
    const tick = () => setNow(Date.now())
    tick()
    const id = setInterval(tick, 150)
    return () => clearInterval(id)
  }, [canShowClock, clockState?.end])

  const toggleFullscreen = useCallback(async () => {
    setFsNotice('')
    try {
      if (!document.fullscreenElement) {
        await document.documentElement.requestFullscreen?.()
      } else {
        await document.exitFullscreen?.()
      }
    } catch {
      setFsNotice('Fullscreen blocked — click "Fullscreen (F)" again or press F.')
    }
  }, [])

  // Track fullscreen exits and presenter keyboard shortcuts (ignoring key repeat).
  useEffect(() => {
    const wasFsRef = { current: Boolean(document.fullscreenElement) }
    function onFsChange() {
      const isNowFs = Boolean(document.fullscreenElement)
      if (wasFsRef.current && !isNowFs) {
        setControlsHidden(false)
        setFsNotice('Fullscreen ended — click Fullscreen or press F.')
      } else if (isNowFs) {
        setFsNotice('')
        // Auto-hide the setup toolbar when presenting fullscreen so spectators never see it.
        setControlsHidden(true)
      }
      wasFsRef.current = isNowFs
    }
    function onKey(e) {
      if (e.repeat || e.metaKey || e.ctrlKey || e.altKey) return
      const tag = e.target?.tagName
      if (tag === 'INPUT' || tag === 'SELECT' || tag === 'TEXTAREA') return
      if (e.key === 'p' || e.key === 'P') {
        setControlsHidden((h) => !h)
      } else if (e.key === 'f' || e.key === 'F') {
        toggleFullscreen()
      } else if (e.key === 'Escape' && screenMode === 'calibration') {
        setScreenMode('live')
      }
    }
    document.addEventListener('fullscreenchange', onFsChange)
    window.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('fullscreenchange', onFsChange)
      window.removeEventListener('keydown', onKey)
    }
  }, [toggleFullscreen, screenMode])

  const notation = view?.markNotation || 'latin'
  const isCleared = Boolean(lastCompleted && lastCompleted.id === clearedBoutID)
  const displayBout = active || (!isCleared ? lastCompleted : null)
  const showingFinal = Boolean(!active && displayBout)
  const reportingOrder = view?.reportingOrder || []
  const reportNowRow = reportingOrder.find((r) => r.state === 'report_now') || null
  // In Big Score mode: keep the deck sleek so live names and scores are never obscured.
  // While a bout is live/completed, show only ready pairings (max 2 compact rows).
  // When idle (no active bout), the hero panel already highlights REPORT NOW, so list the next rows below it.
  const visibleOrder =
    prefs.layout === 'call'
      ? reportingOrder.slice(0, 4)
      : displayBout
        ? reportingOrder.filter((r) => r.state !== 'awaiting').slice(0, 2)
        : reportingOrder
            .filter((r) => !reportNowRow || r.id !== reportNowRow.id)
            .slice(0, 3)

  // Monotonic freshness status: detects outages even if system clock jumps or first load never succeeded.
  const refMono = lastOkMono || startedMonoRef.current
  const staleSec = Math.max(0, Math.floor((monoNow - refMono) / 1000))
  const feedOutage = Boolean(
    (lastOkMono && staleSec >= 20) || (!lastOkMono && fetchError && staleSec >= 6),
  )
  const feedDelayed = Boolean(lastOkMono && staleSec >= 6 && staleSec < 20)

  const remaining =
    !feedOutage && clockState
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
  const showDeck =
    !feedOutage && (prefs.layout === 'call' || visibleOrder.length > 0)

  const metaHeading = displayBout
    ? formatBoutContext(displayBout) || view?.sessionName || 'Shinpanda'
    : view?.sessionName || 'Shinpanda'

  function renderActiveBlock() {
    if (!displayBout) {
      const leftRaw = reportNowRow
        ? leftSide === 'red'
          ? reportNowRow.red
          : reportNowRow.white
        : ''
      const rightRaw = reportNowRow
        ? rightSide === 'red'
          ? reportNowRow.red
          : reportNowRow.white
        : ''
      const leftInfo = compactCompetitorName(leftRaw, reportNowRow?.group)
      const rightInfo = compactCompetitorName(rightRaw, reportNowRow?.group)
      const callContext = reportNowRow ? formatBoutContext(reportNowRow) : ''
      const formatCallName = (info) =>
        info.name
          ? info.detail
            ? `${info.name} (${info.detail})`
            : info.name
          : 'TBD'
      return (
        <section className="tv-idle" aria-label="Between bouts">
          <div className="tv-idle-inner">
            <span className="tv-idle-kicker">
              {feedOutage
                ? 'CHECK WITH COURT DESK'
                : reportNowRow
                  ? `REPORT NOW · ${view?.court || 'Court A'}${callContext ? ' · ' + callContext : ''}`
                  : 'Standby'}
            </span>
            {!feedOutage && reportNowRow ? (
              <div className="tv-idle-pair">
                <span
                  className={
                    'tv-idle-side ' + (leftSide === 'red' ? 'aka' : 'shiro')
                  }
                >
                  <span className={'tv-tasuki-pill ' + leftSide}>
                    {leftSide === 'red' ? 'RED' : 'WHITE'}
                  </span>
                  <strong>{formatCallName(leftInfo)}</strong>
                </span>
                <span className="tv-idle-vs">vs</span>
                <span
                  className={
                    'tv-idle-side ' + (rightSide === 'red' ? 'aka' : 'shiro')
                  }
                >
                  <span className={'tv-tasuki-pill ' + rightSide}>
                    {rightSide === 'red' ? 'RED' : 'WHITE'}
                  </span>
                  <strong>{formatCallName(rightInfo)}</strong>
                </span>
              </div>
            ) : (
              <p className="tv-idle-sub">
                {feedOutage
                  ? 'Display updates paused — confirm next pairing at the court desk.'
                  : 'Waiting for next bout to be called…'}
              </p>
            )}
          </div>
        </section>
      )
    }

    if (prefs.style === 'ajkf') {
      const leftInfo = compactCompetitorName(displayBout[leftSide], displayBout.group)
      const rightInfo = compactCompetitorName(displayBout[rightSide], displayBout.group)
      return (
        <section
          className={'tv-ajkf-board' + (showingFinal ? ' is-final' : '')}
          aria-label={showingFinal ? 'Completed bout' : 'Live scoreboard'}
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
            <h2 className="tv-ajkf-name">{leftInfo.name}</h2>
            {leftInfo.detail && (
              <span className="tv-competitor-detail">{leftInfo.detail}</span>
            )}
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
            <h2 className="tv-ajkf-name">{rightInfo.name}</h2>
            {rightInfo.detail && (
              <span className="tv-competitor-detail">{rightInfo.detail}</span>
            )}
          </div>
        </section>
      )
    }

    return (
      <section
        className={'tv-modern-board' + (showingFinal ? ' is-final' : '')}
        aria-label={showingFinal ? 'Completed bout' : 'Live scoreboard'}
      >
        {[leftSide, rightSide].map((side) => {
          const info = compactCompetitorName(displayBout[side], displayBout.group)
          return (
            <ModernSideCard
              key={side}
              side={side}
              name={info.name}
              detail={info.detail}
              points={displayBout[side + 'Points'] || 0}
              scoreKnown={displayBout.scoreKnown !== false}
              sideLine={scoreline[side]}
              notation={notation}
              isWinner={displayBout.winner === side}
              showingFinal={showingFinal}
            />
          )
        })}
      </section>
    )
  }

  function renderDeckBlock() {
    const leftLabel = leftSide === 'red' ? 'RED · AKA' : 'WHITE · SHIRO'
    const rightLabel = rightSide === 'red' ? 'RED · AKA' : 'WHITE · SHIRO'
    const leftChip = leftSide === 'red' ? 'aka' : 'shiro'
    const rightChip = rightSide === 'red' ? 'aka' : 'shiro'
    const compactDeck = prefs.layout === 'score' && Boolean(displayBout)
    return (
      <section
        className={'tv-deck' + (compactDeck ? ' compact-deck' : '')}
        aria-label="On deck reporting order"
      >
        <div className="tv-deck-head">
          <h2>{prefs.layout === 'call' ? 'Reporting order' : 'On deck'}</h2>
          {lastCompleted && active && !isCleared && (
            <span className="tv-prev-pill">
              Last: {outcomeSummary(lastCompleted)}
            </span>
          )}
        </div>
        {visibleOrder.length === 0 ? (
          <p className="tv-deck-empty">No upcoming bouts queued.</p>
        ) : (
          <table className="tv-deck-table">
            <thead>
              <tr>
                <th className="col-match">Status</th>
                <th>
                  <span className={'tv-side-chip ' + leftChip}>{leftLabel}</span>
                </th>
                <th>
                  <span className={'tv-side-chip ' + rightChip}>
                    {rightLabel}
                  </span>
                </th>
              </tr>
            </thead>
            <tbody>
              {visibleOrder.map((q) => {
                const isReportNow = q.state === 'report_now'
                const isAwaiting = q.state === 'awaiting'
                const badge = isReportNow
                  ? 'REPORT NOW'
                  : isAwaiting
                    ? 'AWAITING'
                    : 'ON DECK'
                const rowMeta = formatBoutContext(q)
                const leftInfo = compactCompetitorName(
                  leftSide === 'red' ? q.red : q.white,
                  q.group,
                )
                const rightInfo = compactCompetitorName(
                  rightSide === 'red' ? q.red : q.white,
                  q.group,
                )
                return (
                  <tr
                    key={q.id}
                    className={
                      isReportNow
                        ? 'next-up'
                        : isAwaiting
                          ? 'awaiting-row'
                          : ''
                    }
                  >
                    <td className="col-match">
                      <span className={'tv-status-badge ' + q.state}>
                        {badge}
                      </span>
                      {rowMeta && <small className="tv-row-meta">{rowMeta}</small>}
                    </td>
                    <td className="tv-deck-name">
                      {leftInfo.name
                        ? leftInfo.detail
                          ? `${leftInfo.name} (${leftInfo.detail})`
                          : leftInfo.name
                        : 'Awaiting confirmation'}
                    </td>
                    <td className="tv-deck-name">
                      {rightInfo.name
                        ? rightInfo.detail
                          ? `${rightInfo.name} (${rightInfo.detail})`
                          : rightInfo.name
                        : 'Awaiting confirmation'}
                    </td>
                  </tr>
                )
              })}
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
        (prefs.safeMargin ? ' safe-margin' : '') +
        (controlsHidden ? ' controls-hidden' : '')
      }
    >
      {!controlsHidden ? (
        <header className="tv-toolbar" aria-label="Display controls">
          <a
            href={
              sessionID ? `/#session=${encodeURIComponent(sessionID)}` : '/'
            }
          >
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
                  setView(null)
                  setLastOkAt(0)
                  setLastOkMono(0)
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
              onChange={(e) => {
                if (screenMode !== 'privacy') setScreenMode('live')
                setPrefs((p) => ({ ...p, layout: e.target.value }))
              }}
            >
              <option value="score">Big score</option>
              <option value="call">Big call list</option>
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
              <option value="modern">Modern</option>
              <option value="ajkf">Scoresheet</option>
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
          {!view?.formal && (
            <label title="Off by default. Turns off again when this window closes.">
              Clock
              <select
                value={showClock ? 'show' : 'hide'}
                onChange={(e) => setShowClock(e.target.value === 'show')}
              >
                <option value="hide">Hidden</option>
                <option value="show">Show</option>
              </select>
            </label>
          )}
          <label title="Add 5% overscan safe border for projectors">
            Margin
            <select
              value={prefs.safeMargin ? 'safe' : 'normal'}
              onChange={(e) =>
                setPrefs((p) => ({
                  ...p,
                  safeMargin: e.target.value === 'safe',
                }))
              }
            >
              <option value="normal">Normal</option>
              <option value="safe">5% safe</option>
            </select>
          </label>
          <button
            type="button"
            aria-pressed={screenMode === 'calibration'}
            onClick={() =>
              setScreenMode((m) =>
                m === 'calibration' ? 'live' : 'calibration',
              )
            }
          >
            Test screen
          </button>
          <button
            type="button"
            aria-pressed={screenMode === 'privacy'}
            title="Hide scores and reporting list behind a court standby screen"
            onClick={() =>
              setScreenMode((m) => (m === 'privacy' ? 'live' : 'privacy'))
            }
          >
            Standby screen
          </button>
          {!active && lastCompleted && (
            <button
              type="button"
              onClick={() =>
                updateCleared(isCleared ? '' : lastCompleted.id)
              }
            >
              {isCleared ? 'Show last result' : 'Clear result'}
            </button>
          )}
          <button type="button" onClick={toggleFullscreen}>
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

      {screenMode === 'calibration' ? (
        <main className="tv-stage">
          <CalibrationCard
            court={view?.court}
            leftSide={leftSide}
            onExit={() => setScreenMode('live')}
          />
        </main>
      ) : screenMode === 'privacy' ? (
        <main className="tv-stage">
          <PrivacyScreen
            court={view?.court}
            sessionName={view?.sessionName}
          />
        </main>
      ) : (
        <main className="tv-stage">
          {fsNotice && !controlsHidden && (
            <div className="tv-notice" role="status">
              <span>{fsNotice}</span>
              <button type="button" onClick={toggleFullscreen}>
                Enter fullscreen
              </button>
            </div>
          )}
          {view?.courtNotFound && (
            <div className="tv-error" role="alert">
              <strong>COURT NOT FOUND</strong> — Check the TV link or reopen TV
              display from the desk.
            </div>
          )}
          {feedOutage ? (
            <div className="tv-error" role="alert">
              <strong>CHECK WITH COURT DESK</strong> — Display feed has not
              updated for {staleSec}s.
            </div>
          ) : (
            (feedDelayed || fetchError) && (
              <div className="tv-warn-strip" role="status">
                <strong>UPDATES DELAYED</strong>
                {lastOkAt > 0 && (
                  <span>
                    {' '}
                    · Last verified {wallFmt.format(new Date(lastOkAt))}
                  </span>
                )}
              </div>
            )
          )}

          <div className="tv-mast">
            <div className="tv-court-id">
              <img src="/referee.png" alt="" className="tv-crest" />
              <span>{view?.court || 'Court A'}</span>
            </div>
            <div className="tv-meta">{metaHeading}</div>
            <div className="tv-clocks">
              {active && canShowClock && remaining !== null ? (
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
                  <span className="tv-final-pill">BOUT COMPLETE</span>
                  <strong>{outcomeSummary(displayBout)}</strong>
                </div>
              ) : null}
              <span
                className="tv-wall-time"
                title={
                  wakeStatus === 'unavailable'
                    ? 'Screen Wake Lock unavailable — ensure laptop sleep is disabled'
                    : undefined
                }
              >
                {wallTime}
              </span>
            </div>
          </div>

          <div
            className={'tv-content' + (!showDeck ? ' single-stage' : '')}
          >
            {prefs.layout === 'call' ? (
              <>
                {showDeck && renderDeckBlock()}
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
      )}
    </div>
  )
}

createRoot(document.getElementById('root')).render(<DisplayApp />)
