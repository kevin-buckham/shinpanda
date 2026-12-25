import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'

async function fbFetch(url, body) {
  const res = await fetch(
    url,
    body
      ? {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        }
      : {},
  )
  if (!res.ok) {
    const raw = await res.text()
    let msg = raw
    try {
      msg = JSON.parse(raw).error || raw
    } catch {}
    throw new Error(msg || 'Request failed')
  }
  return res.json()
}

const timeFmt = new Intl.DateTimeFormat(undefined, {
  hour: 'numeric',
  minute: '2-digit',
})

function formatFinish(ms) {
  if (!ms) return '—'
  return '~' + timeFmt.format(new Date(ms))
}

function statusPillLabel(status) {
  switch (status) {
    case 'local':
      return 'This laptop'
    case 'online':
      return 'Online'
    case 'delayed':
      return 'Delayed'
    default:
      return 'Offline'
  }
}

export default function FloorBoard({
  session,
  operatorName,
  onInspectBout,
  onOpenSync,
  onVerifyPaper,
  onSessionRefresh,
}) {
  const [subTab, setSubTab] = useState('courts') // courts | paper | awards | displays
  const [fb, setFb] = useState(null)
  const [displays, setDisplays] = useState(null)
  const [syncStations, setSyncStations] = useState([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')

  // Move Bouts panel state
  const [moveOpen, setMoveOpen] = useState(false)
  const [moveFrom, setMoveFrom] = useState('')
  const [moveTo, setMoveTo] = useState('')
  const [moveDivFilter, setMoveDivFilter] = useState('')
  const [moveSelected, setMoveSelected] = useState({})
  const [moveInstructedBy, setMoveInstructedBy] = useState('')
  const [moveNote, setMoveNote] = useState('')
  const [confirmForceID, setConfirmForceID] = useState('')

  // Paper code lookup
  const [codeQuery, setCodeQuery] = useState('')
  const [matchedPaper, setMatchedPaper] = useState(null)

  // Spirit award form state
  const [spiritDivID, setSpiritDivID] = useState('')
  const [spiritCompID, setSpiritCompID] = useState('')
  const [spiritBy, setSpiritBy] = useState('')
  const [spiritNote, setSpiritNote] = useState('')

  // Announcements & Display pairing form state
  const [annText, setAnnText] = useState('')
  const [annCourt, setAnnCourt] = useState('')
  const [pairCode, setPairCode] = useState('')
  const [pairName, setPairName] = useState('')
  const [pairLayout, setPairLayout] = useState('hall')
  const [pairCourt, setPairCourt] = useState('')
  const [pairStyle, setPairStyle] = useState('modern')
  const [pairDivision, setPairDivision] = useState('')

  const base = `/api/sessions/${encodeURIComponent(session.id)}`
  const sessionRevRef = useRef(session.revision)
  sessionRevRef.current = session.revision
  const onSessionRefreshRef = useRef(onSessionRefresh)
  onSessionRefreshRef.current = onSessionRefresh

  const refresh = useCallback(async () => {
    try {
      const [fbData, dispData, syncData] = await Promise.all([
        fbFetch(`${base}/floorboard`),
        fbFetch(`${base}/displays`),
        fbFetch(`${base}/sync`).catch(() => null),
      ])
      setFb(fbData)
      setDisplays(dispData)
      if (fbData?.revision && fbData.revision !== sessionRevRef.current) {
        onSessionRefreshRef.current?.()
      }
      if (syncData?.stations) {
        setSyncStations(
          syncData.stations.filter((s) => s.role === 'display' && !s.revoked),
        )
      }
    } catch (e) {
      setError(e.message)
    }
  }, [base])

  useEffect(() => {
    refresh()
    const id = setInterval(refresh, 4000)
    return () => clearInterval(id)
  }, [refresh])

  const courts = fb?.courts || []

  // Movable pending bouts on the selected source court
  const movableQueue = useMemo(() => {
    if (!moveFrom) return []
    return (session.queue || []).filter(
      (q) =>
        !q.done &&
        !q.started &&
        (q.courtID === moveFrom || (!q.courtID && moveFrom === session.courtID)) &&
        (!moveDivFilter || q.group === moveDivFilter),
    )
  }, [session.queue, session.courtID, moveFrom, moveDivFilter])

  function openMoveFrom(courtID) {
    const other = courts.find((c) => c.courtID !== courtID)
    setMoveFrom(courtID)
    setMoveTo(other ? other.courtID : '')
    setMoveDivFilter('')
    setMoveSelected({})
    setMoveOpen(true)
    setError('')
    setNotice('')
  }

  async function submitMove(e) {
    e.preventDefault()
    const ids = Object.keys(moveSelected).filter((k) => moveSelected[k])
    if (ids.length === 0) {
      setError('Select at least one pending bout to move.')
      return
    }
    if (!moveTo || moveTo === moveFrom) {
      setError('Choose a different destination court.')
      return
    }
    setBusy(true)
    setError('')
    setNotice('')
    try {
      const next = await fbFetch(`${base}/transfers/request`, {
        requestID: crypto.randomUUID(),
        operator: operatorName || '',
        fromCourtID: moveFrom,
        toCourtID: moveTo,
        matchIDs: ids,
        instructedBy: moveInstructedBy.trim(),
        note: moveNote.trim(),
      })
      setFb(next)
      setMoveOpen(false)
      setMoveSelected({})
      setMoveNote('')
      setMoveInstructedBy('')
      setNotice(
        `Move requested for ${ids.length} bout${ids.length === 1 ? '' : 's'}. Online courts auto-acknowledge unstarted bouts automatically.`,
      )
      onSessionRefresh?.()
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  async function forceTransfer(tr) {
    setBusy(true)
    setError('')
    setNotice('')
    try {
      const next = await fbFetch(`${base}/transfers/force`, {
        requestID: crypto.randomUUID(),
        operator: operatorName || '',
        transferID: tr.transferID,
        fromCourtID: tr.fromCourtID,
        toCourtID: tr.toCourtID,
        matchIDs: tr.matchIDs,
        note: 'Forced move from Head Table',
      })
      setFb(next)
      setConfirmForceID('')
      setNotice(`Forced move applied for ${tr.matchCodes.join(', ')}.`)
      onSessionRefresh?.()
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  function handleCodeSearch(e) {
    e.preventDefault()
    const q = codeQuery.trim().toLowerCase()
    if (!q) return
    for (const div of fb?.paperGrid || []) {
      for (const row of div.rows || []) {
        if ((row.matchCode || '').toLowerCase() === q) {
          setMatchedPaper({ ...row, group: div.group })
          setError('')
          return
        }
      }
    }
    setMatchedPaper(null)
    setError(`No completed bout with code "${codeQuery.trim()}" found yet.`)
  }

  async function quickVerify(row) {
    const bout = (session.bouts || []).find((b) => b.id === row.matchID)
    if (!bout) {
      onInspectBout?.(row.matchID)
      return
    }
    setBusy(true)
    setError('')
    try {
      await onVerifyPaper(bout)
      await refresh()
      setNotice(`Marked ${row.matchCode || row.label} as matching paper.`)
      if (matchedPaper?.matchID === row.matchID) {
        setMatchedPaper((cur) => (cur ? { ...cur, paperVerified: true } : null))
      }
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  async function saveSpirit(e) {
    e.preventDefault()
    if (!spiritDivID) return
    setBusy(true)
    setError('')
    setNotice('')
    try {
      const next = await fbFetch(`${base}/spirit-award`, {
        requestID: crypto.randomUUID(),
        operator: operatorName || '',
        divisionID: spiritDivID,
        competitorID: spiritCompID,
        selectedBy: spiritBy.trim(),
        note: spiritNote.trim(),
      })
      setFb(next)
      setSpiritDivID('')
      setSpiritCompID('')
      setSpiritBy('')
      setSpiritNote('')
      setNotice('Spirit award updated.')
      onSessionRefresh?.()
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  async function publishAnnouncement(e) {
    e.preventDefault()
    if (!annText.trim()) return
    setBusy(true)
    setError('')
    setNotice('')
    try {
      const next = await fbFetch(`${base}/announcements`, {
        requestID: crypto.randomUUID(),
        operator: operatorName || '',
        text: annText.trim(),
        targetCourtID: annCourt,
        active: true,
      })
      setFb(next)
      setAnnText('')
      setAnnCourt('')
      setNotice('Announcement published to TVs.')
      onSessionRefresh?.()
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  async function clearAnnouncement(a) {
    setBusy(true)
    setError('')
    try {
      const next = await fbFetch(`${base}/announcements`, {
        requestID: crypto.randomUUID(),
        operator: operatorName || '',
        id: a.id,
        text: a.text,
        targetCourtID: a.targetCourtID || '',
        active: false,
      })
      setFb(next)
      setNotice('Announcement cleared.')
      onSessionRefresh?.()
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  async function toggleLANDisplayServer(action) {
    setBusy(true)
    setError('')
    try {
      const next = await fbFetch(`${base}/displays/server`, { action })
      setDisplays(next)
      setNotice(
        action === 'start'
          ? 'Opt-in TLS LAN TV server started.'
          : 'LAN TV server stopped.',
      )
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  async function approveTVCode(e) {
    e.preventDefault()
    setBusy(true)
    setError('')
    setNotice('')
    try {
      const effectiveCourt =
        pairLayout === 'score' || pairLayout === 'call'
          ? pairCourt || courts[0]?.courtID || ''
          : ''
      const next = await fbFetch(`${base}/displays/pair`, {
        code: pairCode.trim(),
        name: pairName.trim(),
        config: {
          layout: pairLayout,
          courtID: effectiveCourt,
          style: pairStyle,
          division: pairLayout === 'bracket' ? pairDivision : '',
          leftSide: 'red',
          screenMode: 'live',
        },
      })
      setDisplays(next)
      setPairCode('')
      setPairName('')
      setNotice('TV paired and assigned.')
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  async function updatePairedTV(displayID, kind, name, config) {
    setBusy(true)
    setError('')
    try {
      const next = await fbFetch(`${base}/displays/assign`, {
        displayID,
        kind,
        name,
        config,
      })
      setDisplays(next)
      setNotice(`Updated ${name || displayID}.`)
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  async function revokePairedTV(displayID, name) {
    setBusy(true)
    setError('')
    try {
      const next = await fbFetch(`${base}/displays/revoke`, { displayID })
      setDisplays(next)
      setNotice(`Unpaired ${name || displayID}.`)
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  const flags = fb?.flags || {}
  const attentionCount =
    (flags.reviewInbox?.length || 0) +
    (flags.forks?.length || 0) +
    (flags.emptyPlaces?.length || 0) +
    (flags.outOfRulesCodes?.length || 0) +
    (fb?.pendingTransfers?.length || 0)

  return (
    <section className="floor-board" aria-label="Head-Table Floor Board">
      <div className="row spread">
        <div>
          <h2>Floor Board</h2>
          <p className="muted">
            All courts, live transfers, paper verification, awards, and hall TVs.
          </p>
        </div>
        <div className="buttons" role="tablist" aria-label="Floor Board views">
          <button
            type="button"
            role="tab"
            aria-selected={subTab === 'courts'}
            className={subTab === 'courts' ? 'primary' : undefined}
            onClick={() => setSubTab('courts')}
          >
            Courts ({courts.length})
            {attentionCount > 0 ? ` · ${attentionCount}` : ''}
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={subTab === 'paper'}
            className={subTab === 'paper' ? 'primary' : undefined}
            onClick={() => setSubTab('paper')}
          >
            Paper check
            {flags.uncheckedPaperCount > 0
              ? ` (${flags.uncheckedPaperCount})`
              : ''}
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={subTab === 'awards'}
            className={subTab === 'awards' ? 'primary' : undefined}
            onClick={() => setSubTab('awards')}
          >
            Awards
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={subTab === 'displays'}
            className={subTab === 'displays' ? 'primary' : undefined}
            onClick={() => setSubTab('displays')}
          >
            Displays &amp; Notices
          </button>
        </div>
      </div>

      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {notice && (
        <p className="notice-box" role="status">
          {notice}
        </p>
      )}

      {subTab === 'courts' && (
        <>
          {attentionCount > 0 && (
            <aside className="warn-box" role="status">
              <strong>Needs attention:</strong>{' '}
              {flags.reviewInbox?.length > 0 && (
                <span>
                  {flags.reviewInbox.length} review inbox item(s) ·{' '}
                </span>
              )}
              {flags.forks?.length > 0 && (
                <span>{flags.forks.length} sync fork warning(s) · </span>
              )}
              {flags.emptyPlaces?.length > 0 && (
                <span>
                  {flags.emptyPlaces.length} consolation slot review(s) ·{' '}
                </span>
              )}
              {flags.outOfRulesCodes?.length > 0 && (
                <span>
                  Out-of-rules: {flags.outOfRulesCodes.join(', ')} ·{' '}
                </span>
              )}
              {fb?.pendingTransfers?.length > 0 && (
                <span>
                  {fb.pendingTransfers.length} pending court move(s)
                </span>
              )}
              {(flags.reviewInbox?.length > 0 || flags.forks?.length > 0) && (
                <div className="buttons" style={{ marginTop: '0.5rem' }}>
                  <button type="button" onClick={onOpenSync}>
                    Open Review Inbox in Sync &amp; Stations
                  </button>
                </div>
              )}
            </aside>
          )}

          {(fb?.pendingTransfers || []).length > 0 && (
            <section className="card">
              <h3>Pending court moves (awaiting source court)</h3>
              {fb.pendingTransfers.map((tr) => (
                <div key={tr.transferID} className="row spread" style={{ padding: '0.5rem 0', borderTop: '1px solid var(--border)' }}>
                  <div>
                    <strong>
                      {tr.matchCodes.join(', ')}: {tr.fromCourtName} →{' '}
                      {tr.toCourtName}
                    </strong>
                    <p className="muted">
                      {tr.operator ? `Requested by ${tr.operator}` : 'Move requested'}
                      {tr.instructedBy ? ` (directed by ${tr.instructedBy})` : ''}
                      {tr.anyStartedOrCalled
                        ? ' · Warning: at least one bout was already called or started.'
                        : ' · Waiting for source court auto-ack.'}
                    </p>
                  </div>
                  {fb.isMain && (
                    <div className="buttons">
                      {confirmForceID === tr.transferID ? (
                        <>
                          <button
                            type="button"
                            className="danger"
                            disabled={busy}
                            onClick={() => forceTransfer(tr)}
                          >
                            Confirm force move
                          </button>
                          <button
                            type="button"
                            onClick={() => setConfirmForceID('')}
                          >
                            Cancel
                          </button>
                        </>
                      ) : (
                        <button
                          type="button"
                          className="danger"
                          disabled={busy}
                          onClick={() => setConfirmForceID(tr.transferID)}
                          title="Only force if you confirmed the source court is offline or not running these bouts"
                        >
                          Force move
                        </button>
                      )}
                    </div>
                  )}
                </div>
              ))}
            </section>
          )}

          {moveOpen && (
            <form className="card" onSubmit={submitMove}>
              <div className="row spread">
                <h3>Move pending bouts between courts</h3>
                <button type="button" onClick={() => setMoveOpen(false)}>
                  Close
                </button>
              </div>
              <div className="row" style={{ gap: '0.75rem', flexWrap: 'wrap' }}>
                <label>
                  From court
                  <select
                    value={moveFrom}
                    onChange={(e) => {
                      setMoveFrom(e.target.value)
                      setMoveSelected({})
                    }}
                  >
                    {courts.map((c) => (
                      <option key={c.courtID} value={c.courtID}>
                        {c.name} ({c.movableCount} movable)
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  To court
                  <select
                    value={moveTo}
                    onChange={(e) => setMoveTo(e.target.value)}
                  >
                    <option value="">Choose destination</option>
                    {courts
                      .filter((c) => c.courtID !== moveFrom)
                      .map((c) => (
                        <option key={c.courtID} value={c.courtID}>
                          {c.name} ({c.remainingCount} remaining)
                        </option>
                      ))}
                  </select>
                </label>
                <label>
                  Division filter
                  <select
                    value={moveDivFilter}
                    onChange={(e) => setMoveDivFilter(e.target.value)}
                  >
                    <option value="">All divisions</option>
                    {(session.activities || []).map((a) => (
                      <option key={a.id} value={a.group}>
                        {a.group}
                      </option>
                    ))}
                  </select>
                </label>
              </div>
              {movableQueue.length === 0 ? (
                <p className="muted">
                  No unstarted pending bouts on this court match that filter.
                </p>
              ) : (
                <>
                  <div className="buttons" style={{ margin: '0.5rem 0' }}>
                    <button
                      type="button"
                      onClick={() => {
                        const all = {}
                        for (const q of movableQueue) all[q.id] = true
                        setMoveSelected(all)
                      }}
                    >
                      Select all ({movableQueue.length})
                    </button>
                    <button
                      type="button"
                      onClick={() => setMoveSelected({})}
                    >
                      Clear
                    </button>
                  </div>
                  <div style={{ maxHeight: '220px', overflow: 'auto', border: '1px solid var(--border)', borderRadius: '8px', padding: '0.5rem' }}>
                    {movableQueue.map((q) => (
                      <label
                        key={q.id}
                        className="check"
                        style={{ display: 'flex', gap: '0.5rem', alignItems: 'center', padding: '0.25rem 0' }}
                      >
                        <input
                          type="checkbox"
                          checked={Boolean(moveSelected[q.id])}
                          onChange={(e) =>
                            setMoveSelected((prev) => ({
                              ...prev,
                              [q.id]: e.target.checked,
                            }))
                          }
                        />
                        <span>
                          {q.matchCode && (
                            <span className="code-badge">{q.matchCode}</span>
                          )}{' '}
                          <strong>{q.group}</strong> · {q.label}:{' '}
                          {q.red || q.redFeed} vs {q.white || q.whiteFeed}
                        </span>
                      </label>
                    ))}
                  </div>
                </>
              )}
              <div className="row" style={{ gap: '0.75rem', marginTop: '0.6rem', flexWrap: 'wrap' }}>
                <label>
                  Directed by (optional)
                  <input
                    value={moveInstructedBy}
                    onChange={(e) => setMoveInstructedBy(e.target.value)}
                    placeholder="e.g. Shunin Sato"
                  />
                </label>
                <label>
                  Note (optional)
                  <input
                    value={moveNote}
                    onChange={(e) => setMoveNote(e.target.value)}
                    placeholder="e.g. Balance schedule"
                  />
                </label>
              </div>
              <div className="buttons" style={{ marginTop: '0.75rem' }}>
                <button
                  className="primary"
                  disabled={busy || movableQueue.length === 0}
                >
                  Move selected bouts
                </button>
                <button type="button" onClick={() => setMoveOpen(false)}>
                  Cancel
                </button>
              </div>
            </form>
          )}

          <div
            style={{
              display: 'grid',
              gridTemplateColumns: 'repeat(auto-fit, minmax(300px, 1fr))',
              gap: '0.9rem',
              marginTop: '0.75rem',
            }}
          >
            {courts.map((c) => (
              <article key={c.courtID} className="card">
                <div className="row spread">
                  <div>
                    <h3>{c.name}</h3>
                    <small className="muted">
                      {c.stationName} · {statusPillLabel(c.onlineStatus)}
                    </small>
                  </div>
                  <span className="code-badge">
                    {c.remainingCount} left · {formatFinish(c.estimatedFinishTimeMs)}
                  </span>
                </div>
                {c.activeBout ? (
                  <div style={{ marginTop: '0.5rem' }}>
                    <small>
                      <strong>ON COURT</strong> · {c.activeBout.group} ·{' '}
                      {c.activeBout.matchCode || c.activeBout.label}
                    </small>
                    <p style={{ margin: '0.2rem 0' }}>
                      <strong>{c.activeBout.red}</strong> {c.activeBout.redPoints}–
                      {c.activeBout.whitePoints}{' '}
                      <strong>{c.activeBout.white}</strong>
                      {c.activeBout.encho > 0
                        ? ` · Encho ${c.activeBout.encho}`
                        : ''}
                    </p>
                    {c.activeBout.interruptedTakeover && (
                      <small className="flag-notice">
                        Forced takeover from {c.activeBout.interruptedFromCourt || 'previous court'}
                      </small>
                    )}
                  </div>
                ) : (
                  <p className="muted" style={{ margin: '0.5rem 0 0' }}>
                    Idle — no bout currently active
                  </p>
                )}
                {c.nextBout && (
                  <p className="muted" style={{ margin: '0.35rem 0 0' }}>
                    <strong>Next:</strong>{' '}
                    {c.nextBout.matchCode ? `${c.nextBout.matchCode} · ` : ''}
                    {c.nextBout.group} — {c.nextBout.red} vs {c.nextBout.white}
                  </p>
                )}
                <div className="buttons" style={{ marginTop: '0.7rem' }}>
                  {courts.length >= 2 && (
                    <button
                      type="button"
                      onClick={() => openMoveFrom(c.courtID)}
                    >
                      Move bouts
                    </button>
                  )}
                  <a
                    className="btn-link"
                    href={`/display?session=${encodeURIComponent(session.id)}&court=${encodeURIComponent(c.courtID)}`}
                    target="_blank"
                    rel="noreferrer"
                  >
                    Court TV
                  </a>
                </div>
              </article>
            ))}
          </div>

          <div className="buttons" style={{ marginTop: '0.75rem' }}>
            <a
              className="btn-link"
              href={`/display?session=${encodeURIComponent(session.id)}&layout=hall`}
              target="_blank"
              rel="noreferrer"
            >
              Open Hall Overview TV
            </a>
            <a
              className="btn-link"
              href={`/display?session=${encodeURIComponent(session.id)}&layout=bracket`}
              target="_blank"
              rel="noreferrer"
            >
              Open Brackets TV
            </a>
            <a
              className="btn-link"
              href={`/display?session=${encodeURIComponent(session.id)}&layout=results`}
              target="_blank"
              rel="noreferrer"
            >
              Open Results TV
            </a>
          </div>
        </>
      )}

      {subTab === 'paper' && (
        <section className="card">
          <h3>Fast paper check by match code</h3>
          <form className="row" onSubmit={handleCodeSearch} style={{ gap: '0.6rem' }}>
            <input
              value={codeQuery}
              onChange={(e) => setCodeQuery(e.target.value)}
              placeholder="Type match code (e.g. A-1, J-4) and press Enter"
              aria-label="Match code lookup"
            />
            <button className="primary">Find bout</button>
          </form>
          {matchedPaper && (
            <div className="notice-box" style={{ marginTop: '0.75rem' }}>
              <div className="row spread">
                <div>
                  <strong>
                    {matchedPaper.matchCode} · {matchedPaper.group} ·{' '}
                    {matchedPaper.label}
                  </strong>
                  <p style={{ margin: '0.2rem 0' }}>
                    {matchedPaper.red} vs {matchedPaper.white} —{' '}
                    {matchedPaper.summary}
                  </p>
                  <small className="muted">
                    {matchedPaper.paperVerified
                      ? `Checked against paper${matchedPaper.paperVerifiedBy ? ` by ${matchedPaper.paperVerifiedBy}` : ''}`
                      : 'Not yet checked against paper'}
                  </small>
                </div>
                <div className="buttons">
                  {!matchedPaper.paperVerified && (
                    <button
                      type="button"
                      className="primary"
                      disabled={busy}
                      onClick={() => quickVerify(matchedPaper)}
                    >
                      Mark matches paper
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => onInspectBout?.(matchedPaper.matchID)}
                  >
                    Open / correct
                  </button>
                </div>
              </div>
            </div>
          )}

          {(fb?.paperGrid || []).length === 0 ? (
            <p className="muted" style={{ marginTop: '0.75rem' }}>
              No completed bouts to check yet.
            </p>
          ) : (
            (fb.paperGrid || []).map((div) => (
              <div key={div.group} style={{ marginTop: '1rem' }}>
                <h4>
                  {div.group}{' '}
                  <small className="muted">
                    ({div.checkedCount}/{div.totalCount} checked against paper)
                  </small>
                </h4>
                <div style={{ display: 'flex', flexWrap: 'wrap', gap: '0.45rem' }}>
                  {div.rows.map((r) => (
                    <button
                      key={r.matchID}
                      type="button"
                      className={
                        r.paperVerified
                          ? ''
                          : r.needsReview
                            ? 'danger'
                            : 'primary'
                      }
                      title={`${r.red} vs ${r.white}: ${r.summary}`}
                      onClick={() => setMatchedPaper({ ...r, group: div.group })}
                    >
                      {r.paperVerified ? '✓ ' : r.needsReview ? '! ' : !r.scoreKnown ? '? ' : '○ '}
                      {r.matchCode || r.label}
                    </button>
                  ))}
                </div>
              </div>
            ))
          )}
        </section>
      )}

      {subTab === 'awards' && (
        <section className="card">
          <div className="row spread">
            <h3>Head-Table Awards Overview</h3>
            <div className="buttons">
              <a
                className="btn-link"
                href={`/display?session=${encodeURIComponent(session.id)}&layout=results`}
                target="_blank"
                rel="noreferrer"
              >
                Open Results TV
              </a>
              <a
                className="btn-link"
                href={`${base}/print?audience=public`}
                target="_blank"
                rel="noreferrer"
              >
                Print results
              </a>
            </div>
          </div>
          {(fb?.awards || []).length === 0 ? (
            <p className="muted">No division draws created yet.</p>
          ) : (
            <table className="summary-table" style={{ marginTop: '0.6rem' }}>
              <thead>
                <tr>
                  <th>Division</th>
                  <th>Status</th>
                  <th>1st</th>
                  <th>2nd</th>
                  <th>3rd</th>
                  <th>Spirit (Kantosho)</th>
                  {fb?.isMain && <th>Action</th>}
                </tr>
              </thead>
              <tbody>
                {fb.awards.map((a) => (
                  <tr key={a.group}>
                    <td>
                      <strong>{a.group}</strong>
                    </td>
                    <td>
                      {a.status === 'confirmed'
                        ? 'Confirmed'
                        : a.status === 'needs_review'
                          ? 'Needs review'
                          : 'In progress'}
                    </td>
                    <td>{a.first || '—'}</td>
                    <td>{a.second || '—'}</td>
                    <td>
                      {a.third && a.third.length > 0 ? a.third.join(' / ') : '—'}
                    </td>
                    <td>
                      {a.spiritAward ? (
                        <>
                          <strong>{a.spiritAward.competitorName}</strong>
                          {a.spiritAward.selectedBy && (
                            <small className="muted">
                              {' '}
                              ({a.spiritAward.selectedBy})
                            </small>
                          )}
                        </>
                      ) : (
                        '—'
                      )}
                    </td>
                    {fb.isMain && (
                      <td>
                        <button
                          type="button"
                          onClick={() => {
                            setSpiritDivID(a.divisionID)
                            setSpiritCompID(a.spiritAward?.competitorID || '')
                            setSpiritBy(a.spiritAward?.selectedBy || '')
                            setSpiritNote(a.spiritAward?.note || '')
                          }}
                        >
                          {a.spiritAward ? 'Edit Spirit' : 'Set Spirit'}
                        </button>
                      </td>
                    )}
                  </tr>
                ))}
              </tbody>
            </table>
          )}

          {fb?.isMain && spiritDivID && (
            <form
              className="notice-box"
              style={{ marginTop: '0.85rem' }}
              onSubmit={saveSpirit}
            >
              <h4>Record Spirit Award (Kantosho)</h4>
              <div className="row" style={{ gap: '0.75rem', flexWrap: 'wrap' }}>
                <label>
                  Competitor
                  <select
                    value={spiritCompID}
                    onChange={(e) => setSpiritCompID(e.target.value)}
                  >
                    <option value="">(Clear Spirit award)</option>
                    {(session.roster || []).map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.displayName || p.name} ({p.group}
                        {p.dojo ? ` · ${p.dojo}` : ''})
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  Selected by (e.g. court shunin)
                  <input
                    value={spiritBy}
                    onChange={(e) => setSpiritBy(e.target.value)}
                    placeholder="e.g. Sensei Yamada"
                  />
                </label>
                <label>
                  Private note (hidden from TVs)
                  <input
                    value={spiritNote}
                    onChange={(e) => setSpiritNote(e.target.value)}
                    placeholder="Optional note"
                  />
                </label>
              </div>
              <div className="buttons" style={{ marginTop: '0.6rem' }}>
                <button className="primary" disabled={busy}>
                  Save Spirit award
                </button>
                <button type="button" onClick={() => setSpiritDivID('')}>
                  Cancel
                </button>
              </div>
            </form>
          )}
        </section>
      )}

      {subTab === 'displays' && (
        <>
          <section className="card">
            <h3>Hall &amp; Court TV Announcements</h3>
            {fb?.isMain ? (
              <form className="row" onSubmit={publishAnnouncement} style={{ gap: '0.6rem', flexWrap: 'wrap' }}>
                <input
                  style={{ flex: '2 1 260px' }}
                  maxLength={240}
                  value={annText}
                  onChange={(e) => setAnnText(e.target.value)}
                  placeholder='e.g. "Lunch break until 1:00 PM" or "Adults report to Court B"'
                />
                <select
                  value={annCourt}
                  onChange={(e) => setAnnCourt(e.target.value)}
                >
                  <option value="">All TVs in hall</option>
                  {courts.map((c) => (
                    <option key={c.courtID} value={c.courtID}>
                      {c.name} only
                    </option>
                  ))}
                </select>
                <button className="primary" disabled={busy || !annText.trim()}>
                  Show on TVs
                </button>
              </form>
            ) : (
              <p className="muted">Only the active Head Table can publish hall announcements.</p>
            )}
            {(fb?.announcements || []).length > 0 && (
              <div style={{ marginTop: '0.65rem' }}>
                {fb.announcements.map((a) => (
                  <div key={a.id} className="row spread" style={{ padding: '0.4rem 0', borderTop: '1px solid var(--border)' }}>
                    <span>
                      <strong>{a.targetCourtName || 'All TVs'}:</strong> {a.text}
                    </span>
                    {fb.isMain && (
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => clearAnnouncement(a)}
                      >
                        Clear
                      </button>
                    )}
                  </div>
                ))}
              </div>
            )}
          </section>

          <section className="card" style={{ marginTop: '0.9rem' }}>
            <div className="row spread">
              <div>
                <h3>Networked TV Displays (Raspberry Pi / Smart TVs / LAN)</h3>
                <p className="muted">
                  Off by default. Turn on only when connecting extra hall TVs over your local venue network (encrypted TLS + 4-digit pairing).
                </p>
              </div>
              {fb?.isMain && (
                <div className="buttons">
                  {displays?.lanDisplayOn ? (
                    <button
                      type="button"
                      className="danger"
                      disabled={busy}
                      onClick={() => toggleLANDisplayServer('stop')}
                    >
                      Stop LAN TV server
                    </button>
                  ) : (
                    <button
                      type="button"
                      className="primary"
                      disabled={busy}
                      onClick={() => toggleLANDisplayServer('start')}
                    >
                      Allow venue TVs on LAN
                    </button>
                  )}
                </div>
              )}
            </div>

            {displays?.lanDisplayOn && (
              <div className="notice-box" style={{ marginTop: '0.6rem' }}>
                <p style={{ margin: 0 }}>
                  <strong>Open on any hall TV browser:</strong>{' '}
                  {(displays.lanIPs || []).length > 0
                    ? displays.lanIPs
                        .map((ip) => {
                          const port =
                            (displays.lanDisplayAddr || ':41908')
                              .split(':')
                              .pop() || '41908'
                          return `https://${ip}:${port}/display?remote=1`
                        })
                        .join(' · ')
                    : `https://localhost${displays.lanDisplayAddr}/display?remote=1`}
                </p>
                {displays.pendingCodes?.length > 0 && (
                  <p style={{ margin: '0.35rem 0 0' }}>
                    <small>
                      Waiting TV codes:{' '}
                      {displays.pendingCodes.map((p) => p.code).join(', ')}
                    </small>
                  </p>
                )}
              </div>
            )}

            {fb?.isMain && displays?.lanDisplayOn && (
              <form onSubmit={approveTVCode} style={{ marginTop: '0.75rem' }}>
                <h4>Pair a waiting TV (4-digit code)</h4>
                <div className="row" style={{ gap: '0.6rem', flexWrap: 'wrap' }}>
                  <label>
                    4-digit code
                    <input
                      value={pairCode}
                      onChange={(e) => setPairCode(e.target.value)}
                      placeholder="4829"
                      maxLength={4}
                      required
                    />
                  </label>
                  <label>
                    TV name
                    <input
                      value={pairName}
                      onChange={(e) => setPairName(e.target.value)}
                      placeholder="Lobby TV"
                    />
                  </label>
                  <label>
                    Layout
                    <select
                      value={pairLayout}
                      onChange={(e) => setPairLayout(e.target.value)}
                    >
                      <option value="score">Court · Big score</option>
                      <option value="call">Court · Big call list</option>
                      <option value="hall">Hall overview</option>
                      <option value="bracket">Brackets &amp; Pools</option>
                      <option value="results">Results &amp; Awards</option>
                    </select>
                  </label>
                  {(pairLayout === 'score' || pairLayout === 'call') && (
                    <label>
                      Court
                      <select
                        value={pairCourt}
                        onChange={(e) => setPairCourt(e.target.value)}
                      >
                        {courts.map((c) => (
                          <option key={c.courtID} value={c.courtID}>
                            {c.name}
                          </option>
                        ))}
                      </select>
                    </label>
                  )}
                  <label>
                    Style
                    <select
                      value={pairStyle}
                      onChange={(e) => setPairStyle(e.target.value)}
                    >
                      <option value="modern">Modern</option>
                      <option value="ajkf">Scoresheet</option>
                    </select>
                  </label>
                  {pairLayout === 'bracket' && (
                    <label>
                      Division
                      <select
                        value={pairDivision}
                        onChange={(e) => setPairDivision(e.target.value)}
                      >
                        <option value="">Auto-cycle all</option>
                        {(session.activities || []).map((a) => (
                          <option key={a.id} value={a.group}>
                            {a.group}
                          </option>
                        ))}
                      </select>
                    </label>
                  )}
                  <button className="primary" disabled={busy}>
                    Pair TV
                  </button>
                </div>
              </form>
            )}

            {(displays?.paired?.length > 0 || syncStations.length > 0) && (
              <div style={{ marginTop: '0.9rem' }}>
                <h4>Connected &amp; Managed TVs</h4>
                {[
                  ...(displays?.paired || []),
                  ...syncStations
                    .filter(
                      (st) =>
                        !(displays?.paired || []).some(
                          (p) => p.displayID === st.deviceID,
                        ),
                    )
                    .map((st) => ({
                      displayID: st.deviceID,
                      kind: 'mtls',
                      name: st.name,
                      config: {
                        layout: 'hall',
                        style: 'modern',
                        leftSide: 'red',
                        screenMode: 'live',
                      },
                    })),
                ].map((tv) => (
                  <div
                    key={tv.displayID}
                    className="row spread"
                    style={{
                      padding: '0.55rem 0',
                      borderTop: '1px solid var(--border)',
                      flexWrap: 'wrap',
                      gap: '0.5rem',
                    }}
                  >
                    <div>
                      <strong>{tv.name}</strong>{' '}
                      <small className="muted">
                        ({tv.kind === 'mtls' ? 'mTLS station' : 'LAN TV'} ·{' '}
                        {tv.config.layout}
                        {tv.config.screenMode !== 'live'
                          ? ` · ${tv.config.screenMode}`
                          : ''}
                        )
                      </small>
                    </div>
                    {fb?.isMain && (
                      <div className="buttons">
                        <select
                          aria-label={`Layout for ${tv.name}`}
                          value={tv.config.layout}
                          onChange={(e) => {
                            const nextLayout = e.target.value
                            const nextCourt =
                              nextLayout === 'score' || nextLayout === 'call'
                                ? tv.config.courtID || courts[0]?.courtID || ''
                                : ''
                            updatePairedTV(tv.displayID, tv.kind, tv.name, {
                              ...tv.config,
                              layout: nextLayout,
                              courtID: nextCourt,
                              division:
                                nextLayout === 'bracket'
                                  ? tv.config.division || ''
                                  : '',
                            })
                          }}
                        >
                          <option value="score">Big score</option>
                          <option value="call">Big call list</option>
                          <option value="hall">Hall overview</option>
                          <option value="bracket">Brackets &amp; Pools</option>
                          <option value="results">Results &amp; Awards</option>
                        </select>
                        {(tv.config.layout === 'score' ||
                          tv.config.layout === 'call') &&
                          courts.length > 0 && (
                            <select
                              aria-label={`Court for ${tv.name}`}
                              value={tv.config.courtID || courts[0]?.courtID || ''}
                              onChange={(e) =>
                                updatePairedTV(tv.displayID, tv.kind, tv.name, {
                                  ...tv.config,
                                  courtID: e.target.value,
                                })
                              }
                            >
                              {courts.map((c) => (
                                <option key={c.courtID} value={c.courtID}>
                                  {c.name}
                                </option>
                              ))}
                            </select>
                          )}
                        {tv.config.layout === 'bracket' &&
                          (session.activities || []).length > 0 && (
                            <select
                              aria-label={`Division for ${tv.name}`}
                              value={tv.config.division || ''}
                              onChange={(e) =>
                                updatePairedTV(tv.displayID, tv.kind, tv.name, {
                                  ...tv.config,
                                  division: e.target.value,
                                })
                              }
                            >
                              <option value="">All divisions</option>
                              {(session.activities || []).map((a) => (
                                <option key={a.id} value={a.group}>
                                  {a.group}
                                </option>
                              ))}
                            </select>
                          )}
                        <button
                          type="button"
                          onClick={() =>
                            updatePairedTV(tv.displayID, tv.kind, tv.name, {
                              ...tv.config,
                              screenMode:
                                tv.config.screenMode === 'privacy'
                                  ? 'live'
                                  : 'privacy',
                            })
                          }
                        >
                          {tv.config.screenMode === 'privacy'
                            ? 'Resume live'
                            : 'Standby screen'}
                        </button>
                        <button
                          type="button"
                          onClick={() =>
                            updatePairedTV(tv.displayID, tv.kind, tv.name, {
                              ...tv.config,
                              screenMode:
                                tv.config.screenMode === 'calibration'
                                  ? 'privacy'
                                  : 'calibration',
                            })
                          }
                        >
                          {tv.config.screenMode === 'calibration'
                            ? 'End test (Standby)'
                            : 'Test screen'}
                        </button>
                        {tv.kind === 'browser' && (
                          <button
                            type="button"
                            className="danger"
                            onClick={() =>
                              revokePairedTV(tv.displayID, tv.name)
                            }
                          >
                            Unpair
                          </button>
                        )}
                      </div>
                    )}
                  </div>
                ))}
              </div>
            )}
          </section>
        </>
      )}
    </section>
  )
}
