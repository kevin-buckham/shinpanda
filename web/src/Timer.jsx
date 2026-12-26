import React, { useCallback, useEffect, useRef, useState } from 'react'
import { formatClock, parseDurationInput } from './operator.mjs'

function playExpiryBeep() {
  try {
    const AudioCtx = window.AudioContext || window.webkitAudioContext
    if (!AudioCtx) return
    const ctx = new AudioCtx()
    const osc = ctx.createOscillator()
    const gain = ctx.createGain()
    osc.type = 'sine'
    osc.frequency.value = 880
    gain.gain.value = 0.12
    osc.connect(gain)
    gain.connect(ctx.destination)
    osc.start()
    osc.stop(ctx.currentTime + 0.35)
    osc.onended = () => ctx.close().catch(() => {})
  } catch {}
}

function clockKeyFor(bout) {
  if (!bout) return ''
  return (
    'shinpanda.clock.' +
    bout.id +
    (bout.startEvent ? '.' + bout.startEvent : '') +
    (bout.interruptedTakeover
      ? '.takeover.' + (bout.ownerGeneration || bout.interruptedFromCourt || '1')
      : '')
  )
}

function loadSavedClock(bout) {
  if (!bout) return null
  const storageKey = clockKeyFor(bout)
  const dur = bout.durationSeconds || 180
  const fallback = {
    boutID: bout.id,
    startEvent: bout.startEvent || '',
    duration: dur,
    remainingMs: dur * 1000,
    remaining: dur,
    end: 0,
    period: bout.encho || 0,
    uncertain: false,
  }
  try {
    const saved = JSON.parse(localStorage.getItem(storageKey))
    if (saved && Number.isFinite(saved.end)) {
      const remMs = Number.isFinite(saved.remainingMs)
        ? saved.remainingMs
        : Number.isFinite(saved.remaining)
          ? saved.remaining * 1000
          : dur * 1000
      return {
        boutID: bout.id,
        startEvent: bout.startEvent || '',
        duration: Number.isFinite(saved.duration) ? saved.duration : dur,
        remainingMs: Math.max(0, remMs),
        remaining: Math.max(0, Math.ceil(remMs / 1000)),
        end: saved.end,
        period: Math.max(saved.period || 0, bout.encho || 0),
        uncertain: false,
      }
    }
  } catch {}
  // If this bout was transferred mid-bout from another court (or already has
  // encho recorded on the server) and no local clock exists on this laptop,
  // start paused and flag remaining time so the volunteer confirms with the timekeeper.
  if (bout.interruptedTakeover || (bout.encho || 0) > 0) {
    const periodDur = (bout.encho || 0) > 0 ? (bout.enchoSeconds || 180) : dur
    return {
      boutID: bout.id,
      startEvent: bout.startEvent || '',
      duration: periodDur,
      remainingMs: periodDur * 1000,
      remaining: periodDur,
      end: 0,
      period: bout.encho || 0,
      uncertain: true,
    }
  }
  return fallback
}

// Persistent bout timer hook owned at the App level so navigating to Competitors,
// Divisions, or Results never unmounts the clock, stops expiry alerts, or loses
// millisecond accuracy on repeated yame/hajime stops.
export function useBoutTimer(
  bout,
  { onStartEncho, keyboardEnabled = true } = {},
) {
  const hiddenKey = 'shinpanda.timer.hidden'
  const soundKey = 'shinpanda.timer.sound'

  const [hidden, setHidden] = useState(() => {
    try {
      return localStorage.getItem(hiddenKey) === '1'
    } catch {
      return false
    }
  })
  const [soundOn, setSoundOn] = useState(() => {
    try {
      return localStorage.getItem(soundKey) === '1'
    } catch {
      return false
    }
  })
  const [clock, setClock] = useState(() => loadSavedClock(bout))
  const [now, setNow] = useState(Date.now)
  const beepedRef = useRef(false)
  const prevBoutKeyRef = useRef(clockKeyFor(bout))
  const prevEnchoRef = useRef(bout?.encho || 0)

  // Reload clock whenever the active bout or its startEvent changes (e.g., after cancel + restart).
  useEffect(() => {
    const nextKey = clockKeyFor(bout)
    if (nextKey !== prevBoutKeyRef.current) {
      prevBoutKeyRef.current = nextKey
      prevEnchoRef.current = bout?.encho || 0
      setClock(loadSavedClock(bout))
      setNow(Date.now())
    }
  }, [bout])

  // Sync encho increment if recorded from another control or tab.
  useEffect(() => {
    if (!bout) return
    const nextEncho = bout.encho || 0
    if (nextEncho > prevEnchoRef.current) {
      const duration = bout.enchoSeconds || 180
      setClock((c) =>
        c && c.period >= nextEncho
          ? c
          : {
              boutID: bout.id,
              end: 0,
              period: nextEncho,
              duration,
              remainingMs: duration * 1000,
              remaining: duration,
              uncertain: false,
            },
      )
    }
    prevEnchoRef.current = nextEncho
  }, [bout])

  // Persist clock to localStorage and broadcast to the external /display TV.
  useEffect(() => {
    if (!bout || !clock || clock.boutID !== bout.id) return
    const storageKey = clockKeyFor(bout)
    const legacyKey = 'shinpanda.clock.' + bout.id
    const payload = {
      ...clock,
      remaining: Math.max(0, Math.ceil((clock.remainingMs ?? clock.remaining * 1000) / 1000)),
    }
    try {
      localStorage.setItem(storageKey, JSON.stringify(payload))
      localStorage.setItem(legacyKey, JSON.stringify(payload))
    } catch {}
    try {
      const ch = new BroadcastChannel('shinpanda.live')
      ch.postMessage({ type: 'clock', boutID: bout.id, clock: payload })
      ch.close()
    } catch {}
  }, [clock, bout])

  useEffect(() => {
    try {
      localStorage.setItem(hiddenKey, hidden ? '1' : '0')
    } catch {}
  }, [hidden])

  useEffect(() => {
    try {
      localStorage.setItem(soundKey, soundOn ? '1' : '0')
    } catch {}
  }, [soundOn])

  const endTime = clock?.end || 0
  useEffect(() => {
    if (!endTime) return
    beepedRef.current = false
    function tick() {
      const t = Date.now()
      setNow(t)
      if (t >= endTime) {
        setClock((c) =>
          c ? { ...c, end: 0, remainingMs: 0, remaining: 0, uncertain: false } : c,
        )
        if (soundOn && !beepedRef.current) {
          beepedRef.current = true
          playExpiryBeep()
        }
      }
    }
    tick()
    const id = setInterval(tick, 100)
    return () => clearInterval(id)
  }, [endTime, soundOn])

  const remainingMs = !clock
    ? 0
    : clock.end
      ? Math.max(0, clock.end - now)
      : Math.max(0, clock.remainingMs ?? (clock.remaining || 0) * 1000)
  const remaining = Math.max(0, Math.ceil(remainingMs / 1000))
  const period = bout ? Math.max(clock?.period || 0, bout.encho || 0) : 0
  const decided = bout
    ? period > 0
      ? bout.redPoints !== bout.whitePoints
      : Math.max(bout.redPoints, bout.whitePoints) >= (bout.ipponToWin || 2)
    : false
  const running = Boolean(clock?.end && remainingMs > 0)
  const expired = Boolean(bout && clock && remainingMs === 0)

  // Automatically stop the clock when a deciding point is recorded.
  useEffect(() => {
    if (decided && clock?.end) {
      const leftMs = Math.max(0, clock.end - Date.now())
      setClock((c) =>
        c
          ? {
              ...c,
              end: 0,
              remainingMs: leftMs,
              remaining: Math.ceil(leftMs / 1000),
              uncertain: false,
            }
          : c,
      )
    }
  }, [decided, clock?.end])

  const toggle = useCallback(() => {
    if (!bout || !clock || remainingMs === 0 || decided) return
    const t = Date.now()
    setNow(t)
    setClock((c) => {
      if (!c) return c
      if (c.end) {
        const leftMs = Math.max(0, c.end - t)
        return {
          ...c,
          end: 0,
          remainingMs: leftMs,
          remaining: Math.ceil(leftMs / 1000),
          uncertain: false,
        }
      }
      const curMs = Math.max(0, c.remainingMs ?? (c.remaining || 0) * 1000)
      return {
        ...c,
        end: t + curMs,
        remainingMs: curMs,
        remaining: Math.ceil(curMs / 1000),
        uncertain: false,
      }
    })
  }, [bout, clock, remainingMs, decided])

  const reset = useCallback(() => {
    setClock((c) =>
      c
        ? {
            ...c,
            end: 0,
            remainingMs: c.duration * 1000,
            remaining: c.duration,
            uncertain: false,
          }
        : c,
    )
  }, [])

  const applyDuration = useCallback((seconds) => {
    const t = Date.now()
    setClock((c) => {
      if (!c) return c
      const curMs = c.end
        ? Math.max(0, c.end - t)
        : Math.max(0, c.remainingMs ?? (c.remaining || 0) * 1000)
      const leftMs = Math.max(0, curMs + (seconds - c.duration) * 1000)
      return {
        ...c,
        duration: seconds,
        remainingMs: leftMs,
        remaining: Math.ceil(leftMs / 1000),
        end: c.end && leftMs > 0 ? t + leftMs : 0,
        uncertain: false,
      }
    })
  }, [])

  const startEncho = useCallback(async () => {
    if (!bout) return
    const duration = bout.enchoSeconds || 180
    if (onStartEncho) {
      const ok = await onStartEncho()
      if (ok === false) return
    }
    setClock((c) => ({
      boutID: bout.id,
      end: 0,
      period: Math.max(c?.period || 0, bout.encho || 0) + 1,
      duration,
      remainingMs: duration * 1000,
      remaining: duration,
      uncertain: false,
    }))
  }, [bout, onStartEncho])

  // Spacebar shortcut applies only on the Court view so scrolling Results never toggles the clock.
  const toggleRef = useRef(toggle)
  toggleRef.current = toggle
  useEffect(() => {
    if (!bout || hidden || !keyboardEnabled) return
    function onKeyDown(e) {
      if (e.code !== 'Space' || e.repeat || e.metaKey || e.ctrlKey || e.altKey)
        return
      if (document.querySelector('[role="dialog"]')) return
      const tag = e.target?.tagName
      if (
        tag === 'INPUT' ||
        tag === 'TEXTAREA' ||
        tag === 'SELECT' ||
        tag === 'BUTTON' ||
        tag === 'A' ||
        tag === 'SUMMARY' ||
        e.target?.isContentEditable ||
        e.target?.closest?.('[role="dialog"]')
      ) {
        return
      }
      e.preventDefault()
      toggleRef.current?.()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [bout, hidden, keyboardEnabled])

  return {
    clock,
    remaining,
    remainingMs,
    period,
    decided,
    running,
    expired,
    hidden,
    setHidden,
    soundOn,
    setSoundOn,
    uncertain: Boolean(clock?.uncertain),
    toggle,
    reset,
    applyDuration,
    startEncho,
  }
}

// Store only the optional timekeeper clock. The signed scorecard lives on the server.
export default function Timer({
  bout,
  timer: externalTimer,
  onDecision,
  onExpired,
  onStartEncho,
  notation = 'latin',
}) {
  const internalTimer = useBoutTimer(externalTimer ? null : bout, {
    onStartEncho,
  })
  const t = externalTimer || internalTimer

  const [setupOpen, setSetupOpen] = useState(false)
  const [confirmReset, setConfirmReset] = useState(false)
  const [durationDraft, setDurationDraft] = useState('')
  const [durationErr, setDurationErr] = useState('')

  useEffect(() => {
    if (onDecision) onDecision(t.decided)
  }, [t.decided, onDecision])

  useEffect(() => {
    if (onExpired) onExpired(t.expired)
  }, [t.expired, onExpired])

  useEffect(() => {
    if (!confirmReset && !setupOpen) return
    function onKey(e) {
      if (e.key !== 'Escape' || document.querySelector('[role="dialog"]')) return
      setConfirmReset(false)
      setSetupOpen(false)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [confirmReset, setupOpen])

  if (!t.clock) return null

  const {
    clock,
    remaining,
    period,
    decided,
    running,
    hidden,
    setHidden,
    soundOn,
    setSoundOn,
    uncertain,
    toggle,
    reset,
    applyDuration,
    startEncho,
  } = t

  const canExtend =
    period < (bout.enchoLimit ?? -1) || (bout.enchoLimit ?? -1) < 0

  if (hidden) {
    return (
      <div className="timer-collapsed row spread">
        <small>
          Clock hidden · {period ? 'Encho ' + period : 'Regulation'}
        </small>
        <div className="buttons">
          {canExtend && (
            <button type="button" onClick={startEncho}>
              Encho
            </button>
          )}
          <button type="button" onClick={() => setHidden(false)}>
            Show clock
          </button>
        </div>
      </div>
    )
  }

  return (
    <section className="timer-bar" aria-label="Bout clock">
      <div
        className={
          'clock-panel inline-clock ' +
          (!running ? 'stopped' : 'running') +
          (remaining === 0 ? ' expired' : '')
        }
      >
        <div className="clock-readout">
          <span className="clock-period">
            {period ? `Encho ${period}` : 'Regulation'}
          </span>
          <p className="clock">{formatClock(remaining)}</p>
          <strong role="status" className="clock-state">
            {remaining === 0
              ? notation === 'kana'
                ? '時間です'
                : 'TIME!'
              : running
                ? 'Running'
                : 'Stopped'}
          </strong>
        </div>
        <div className="buttons clock-controls">
          {confirmReset ? (
            <span
              className="inline-confirm"
              role="group"
              aria-label="Confirm clock reset"
            >
              <span className="confirm-label">
                Reset to {formatClock(clock.duration)}?
              </span>
              <button
                type="button"
                className="danger"
                onClick={() => {
                  reset()
                  setConfirmReset(false)
                }}
              >
                Confirm reset
              </button>
              <button type="button" onClick={() => setConfirmReset(false)}>
                Cancel
              </button>
            </span>
          ) : (
            <>
              <button
                type="button"
                className={running ? 'clock-btn stop' : 'clock-btn primary'}
                disabled={remaining === 0 || decided}
                onClick={(e) => {
                  if (e.detail > 0) e.currentTarget.blur()
                  toggle()
                }}
              >
                {running ? 'Stop (Space)' : 'Start (Space)'}
              </button>
              <button
                type="button"
                disabled={running}
                title={
                  running
                    ? 'Stop the clock first to prepare Encho'
                    : canExtend
                      ? 'Prepare an Encho (overtime) period'
                      : 'Record an extra referee-ordered Encho period'
                }
                onClick={(e) => {
                  if (e.detail > 0) e.currentTarget.blur()
                  setConfirmReset(false)
                  startEncho()
                }}
              >
                {canExtend ? 'Encho' : 'Extra Encho'}
              </button>
              <button
                type="button"
                onClick={(e) => {
                  if (e.detail > 0) e.currentTarget.blur()
                  setConfirmReset(true)
                }}
              >
                Reset
              </button>
              <button
                type="button"
                aria-expanded={setupOpen}
                onClick={() => {
                  setSetupOpen((o) => {
                    if (!o) {
                      setDurationDraft(formatClock(clock.duration))
                      setDurationErr('')
                    }
                    return !o
                  })
                }}
              >
                Setup
              </button>
              <button
                type="button"
                className="ghost-btn"
                onClick={() => setHidden(true)}
                title="Hide the clock if using an external stopwatch"
              >
                Hide
              </button>
            </>
          )}
        </div>
      </div>

      {uncertain && (
        <p role="status" className="desk-notice">
          Clock reset after restart — confirm remaining time with the timekeeper
          before starting.
        </p>
      )}

      {setupOpen && (
        <div className="timer-setup-popover" role="region" aria-label="Timer setup">
          <div className="row spread">
            <strong>Period length</strong>
            <button type="button" onClick={() => setSetupOpen(false)}>
              Done
            </button>
          </div>
          <div className="buttons">
            {[120, 180, 240, 300].map((sec) => (
              <button
                key={sec}
                type="button"
                className={clock.duration === sec ? 'primary' : undefined}
                onClick={() => {
                  applyDuration(sec)
                  setDurationDraft(formatClock(sec))
                  setDurationErr('')
                }}
              >
                {formatClock(sec)}
              </button>
            ))}
          </div>
          <form
            className="row"
            onSubmit={(e) => {
              e.preventDefault()
              const parsed = parseDurationInput(durationDraft)
              if (!parsed) {
                setDurationErr('Enter m:ss or seconds (e.g. 3:00 or 90).')
                return
              }
              applyDuration(parsed)
              setDurationDraft(formatClock(parsed))
              setDurationErr('')
            }}
          >
            <label>
              Custom (m:ss)
              <input
                value={durationDraft}
                onChange={(e) => setDurationDraft(e.target.value)}
                placeholder="3:00"
              />
            </label>
            <button type="submit">Apply</button>
          </form>
          {durationErr && <p role="alert">{durationErr}</p>}
          <label className="check">
            <input
              type="checkbox"
              checked={soundOn}
              onChange={(e) => setSoundOn(e.target.checked)}
            />
            Quiet tone when time expires
          </label>
        </div>
      )}
    </section>
  )
}
