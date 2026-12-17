import React, { useEffect, useRef, useState } from 'react'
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

// Store only the optional timekeeper clock. The signed scorecard lives on the server.
export default function Timer({
  bout,
  onDecision,
  onExpired,
  onStartEncho,
  notation = 'latin',
}) {
  const storageKey = 'shinpanda.clock.' + bout.id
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
  const [setupOpen, setSetupOpen] = useState(false)
  const [confirmReset, setConfirmReset] = useState(false)
  const [durationDraft, setDurationDraft] = useState('')
  const [durationErr, setDurationErr] = useState('')

  const initial = {
    duration: bout.durationSeconds || 180,
    remaining: bout.durationSeconds || 180,
    end: 0,
    period: bout.encho || 0,
  }
  const [clock, setClock] = useState(() => {
    try {
      const saved = JSON.parse(localStorage.getItem(storageKey))
      if (
        saved &&
        Number.isFinite(saved.remaining) &&
        Number.isFinite(saved.end)
      )
        return { ...saved, period: Math.max(saved.period || 0, bout.encho || 0) }
    } catch {}
    return initial
  })
  const [now, setNow] = useState(Date.now)
  const beepedRef = useRef(false)

  const remaining = clock.end
    ? Math.max(0, Math.ceil((clock.end - now) / 1000))
    : clock.remaining

  useEffect(() => {
    try {
      localStorage.setItem(storageKey, JSON.stringify(clock))
    } catch {}
    try {
      const ch = new BroadcastChannel('shinpanda.live')
      ch.postMessage({ type: 'clock', boutID: bout.id, clock })
      ch.close()
    } catch {}
  }, [clock, storageKey, bout.id])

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

  useEffect(() => {
    if (!clock.end) return
    beepedRef.current = false
    function tick() {
      const t = Date.now()
      setNow(t)
      if (t >= clock.end) {
        setClock((c) => ({ ...c, end: 0, remaining: 0 }))
        if (soundOn && !beepedRef.current) {
          beepedRef.current = true
          playExpiryBeep()
        }
      }
    }
    tick()
    const id = setInterval(tick, 150)
    return () => clearInterval(id)
  }, [clock.end, soundOn])

  const prevEnchoRef = useRef(bout.encho || 0)
  useEffect(() => {
    const nextEncho = bout.encho || 0
    if (nextEncho > prevEnchoRef.current) {
      const duration = bout.enchoSeconds || 180
      setConfirmReset(false)
      setClock((c) =>
        c.period >= nextEncho
          ? c
          : {
              end: 0,
              period: nextEncho,
              duration,
              remaining: duration,
            },
      )
    }
    prevEnchoRef.current = nextEncho
  }, [bout.encho, bout.enchoSeconds])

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

  const period = Math.max(clock.period, bout.encho || 0)
  const decided =
    period > 0
      ? bout.redPoints !== bout.whitePoints
      : Math.max(bout.redPoints, bout.whitePoints) >= (bout.ipponToWin || 2)

  useEffect(() => {
    onDecision(decided)
    if (decided && clock.end) {
      setClock((c) => ({
        ...c,
        end: 0,
        remaining: Math.max(0, Math.ceil((c.end - Date.now()) / 1000)),
      }))
    }
  }, [decided, clock.end, onDecision])

  useEffect(() => {
    if (onExpired) onExpired(remaining === 0)
  }, [remaining, onExpired])

  const toggleRef = useRef(null)
  function toggle() {
    if (remaining === 0 || decided) return
    const t = Date.now()
    setNow(t)
    setConfirmReset(false)
    setClock((c) => ({
      ...c,
      end: c.end ? 0 : t + remaining * 1000,
      remaining: c.end ? Math.max(0, Math.ceil((c.end - t) / 1000)) : remaining,
    }))
  }
  toggleRef.current = toggle

  // Spacebar shortcut for fast yame/hajime control when not typing in a form field or dialog.
  useEffect(() => {
    if (hidden) return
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
  }, [hidden])

  function applyDuration(seconds) {
    const t = Date.now()
    const left = Math.max(0, remaining + seconds - clock.duration)
    setClock((c) => ({
      ...c,
      duration: seconds,
      remaining: left,
      end: c.end && left ? t + left * 1000 : 0,
    }))
    setDurationDraft(formatClock(seconds))
    setDurationErr('')
  }

  async function startEnchoPeriod() {
    const duration = bout.enchoSeconds || 180
    setConfirmReset(false)
    if (onStartEncho) {
      const ok = await onStartEncho()
      if (ok === false) return
    }
    setClock((c) => ({
      end: 0,
      period: Math.max(c.period, bout.encho || 0) + 1,
      duration,
      remaining: duration,
    }))
  }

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
            <button type="button" onClick={startEnchoPeriod}>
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
          (!clock.end ? 'stopped' : 'running') +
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
              : clock.end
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
                  setClock((c) => ({ ...c, end: 0, remaining: c.duration }))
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
                className={clock.end ? 'clock-btn stop' : 'clock-btn primary'}
                disabled={remaining === 0 || decided}
                onClick={toggle}
              >
                {clock.end ? 'Stop (Space)' : 'Start (Space)'}
              </button>
              {canExtend && (
                <button
                  type="button"
                  disabled={Boolean(clock.end)}
                  title={
                    clock.end
                      ? 'Stop the clock first to prepare Encho'
                      : 'Prepare an Encho (overtime) period'
                  }
                  onClick={startEnchoPeriod}
                >
                  Encho
                </button>
              )}
              <button type="button" onClick={() => setConfirmReset(true)}>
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
                title="Hide clock when using a separate physical stopwatch"
              >
                Hide
              </button>
            </>
          )}
        </div>
      </div>

      {setupOpen && (
        <div className="timer-setup">
          <div className="row spread">
            <strong>Timer setup</strong>
            <button type="button" onClick={() => setSetupOpen(false)}>
              Done
            </button>
          </div>
          <div className="buttons">
            {[
              ['2:00', 120],
              ['3:00', 180],
              ['4:00', 240],
            ].map(([label, secs]) => (
              <button
                key={label}
                type="button"
                aria-pressed={clock.duration === secs}
                onClick={() => applyDuration(secs)}
              >
                {label}
              </button>
            ))}
          </div>
          <form
            className="row"
            onSubmit={(e) => {
              e.preventDefault()
              const parsed = parseDurationInput(durationDraft)
              if (parsed === null) {
                setDurationErr('Enter mm:ss (e.g. 3:00) or seconds (1–7200).')
                return
              }
              applyDuration(parsed)
            }}
          >
            <label>
              Custom length (mm:ss)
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
            Play quiet beep when time expires (off by default for multi-court
            halls)
          </label>
        </div>
      )}
    </section>
  )
}
