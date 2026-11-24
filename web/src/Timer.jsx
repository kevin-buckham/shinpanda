import React, { useEffect, useState } from 'react'

// Store only the optional timekeeper clock. The signed scorecard lives on the server.
export default function Timer({ bout, onDecision, notation = 'latin' }) {
  const storageKey = 'shinpanda.clock.' + bout.id
  const initial = {
    duration: bout.durationSeconds || 120,
    remaining: bout.durationSeconds || 120,
    end: 0,
    period: 0,
  }
  const [clock, setClock] = useState(() => {
    try {
      const saved = JSON.parse(sessionStorage.getItem(storageKey))
      if (
        saved &&
        Number.isFinite(saved.remaining) &&
        Number.isFinite(saved.end)
      )
        return saved
    } catch {}
    return initial
  })
  const [now, setNow] = useState(Date.now)
  const remaining = clock.end
    ? Math.max(0, Math.ceil((clock.end - now) / 1000))
    : clock.remaining
  useEffect(() => {
    try {
      sessionStorage.setItem(storageKey, JSON.stringify(clock))
    } catch {}
  }, [clock, storageKey])
  useEffect(() => {
    if (!clock.end) return
    function tick() {
      const t = Date.now()
      setNow(t)
      if (t >= clock.end) setClock((c) => ({ ...c, end: 0, remaining: 0 }))
    }
    tick()
    const id = setInterval(tick, 150)
    return () => clearInterval(id)
  }, [clock.end])
  const decided =
    clock.period > 0
      ? bout.redPoints !== bout.whitePoints
      : Math.max(bout.redPoints, bout.whitePoints) >= (bout.ipponToWin || 2)
  useEffect(() => {
    onDecision(decided)
    if (decided && clock.end)
      setClock((c) => ({
        ...c,
        end: 0,
        remaining: Math.max(0, Math.ceil((c.end - Date.now()) / 1000)),
      }))
  }, [decided, clock.end, onDecision])
  function toggle() {
    const t = Date.now()
    setNow(t)
    setClock((c) => ({
      ...c,
      end: c.end ? 0 : t + remaining * 1000,
      remaining: c.end ? Math.max(0, Math.ceil((c.end - t) / 1000)) : remaining,
    }))
  }
  function reset() {
    if (confirm('Reset this period to its full duration?'))
      setClock((c) => ({ ...c, end: 0, remaining: c.duration }))
  }
  function next() {
    const duration = bout.enchoSeconds || 180
    setClock((c) => ({
      end: 0,
      period: c.period + 1,
      duration,
      remaining: duration,
    }))
  }
  const canExtend =
    clock.period < (bout.enchoLimit ?? -1) || (bout.enchoLimit ?? -1) < 0
  return (
    <details>
      <summary>
        Bout clock · {clock.period ? 'Encho ' + clock.period : 'Regulation'}
      </summary>
      <div
        className={
          'clock-panel ' +
          (!clock.end ? 'stopped' : '') +
          (remaining === 0 ? ' expired' : '')
        }
      >
        <strong role="status">
          {remaining === 0
            ? notation === 'kana'
              ? '時間です！ (Jikan desu!)'
              : 'TIME!'
            : clock.end
              ? 'Running'
              : 'Stopped'}
        </strong>
        <p className="clock">
          {Math.floor(remaining / 60)}:{String(remaining % 60).padStart(2, '0')}
        </p>
      </div>
      <div className="buttons">
        <button
          type="button"
          disabled={remaining === 0 || decided}
          onClick={toggle}
        >
          {clock.end ? 'Stop' : 'Start'} clock
        </button>
        <button type="button" onClick={reset}>
          Reset clock
        </button>
        {!clock.end && canExtend && (
          <button type="button" onClick={next}>
            Prepare encho
          </button>
        )}
      </div>
      <label>
        Period duration (seconds)
        <input
          type="number"
          min="1"
          max="7200"
          value={clock.duration}
          onChange={(e) => {
            const duration = e.target.valueAsNumber
            if (!Number.isInteger(duration) || duration < 1 || duration > 7200)
              return
            const t = Date.now(),
              left = Math.max(0, remaining + duration - clock.duration)
            setClock((c) => ({
              ...c,
              duration,
              remaining: left,
              end: c.end && left ? t + left * 1000 : 0,
            }))
          }}
        />
      </label>
    </details>
  )
}
