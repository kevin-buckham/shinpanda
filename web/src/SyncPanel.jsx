import React, { useEffect, useState } from 'react'

function newReqID(prefix) {
  const rand =
    typeof crypto !== 'undefined' && crypto.randomUUID
      ? crypto.randomUUID().slice(0, 8)
      : Math.random().toString(36).slice(2, 10)
  return `${prefix}-${Date.now()}-${rand}`
}

async function apiJSON(url, opts = {}) {
  const res = await fetch(url, opts)
  const text = await res.text()
  let data = {}
  try {
    data = text ? JSON.parse(text) : {}
  } catch {
    data = { error: text }
  }
  if (!res.ok) {
    throw new Error(data.error || `Request failed (${res.status})`)
  }
  return data
}

function fileToBase64(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      const result = String(reader.result || '')
      const idx = result.indexOf(',')
      resolve(idx >= 0 ? result.slice(idx + 1) : result)
    }
    reader.onerror = () => reject(new Error('Could not read selected file.'))
    reader.readAsDataURL(file)
  })
}

function formatAge(ms) {
  if (!ms) return 'Never'
  const sec = Math.max(0, Math.round((Date.now() - ms) / 1000))
  if (sec < 5) return 'Just now'
  if (sec < 60) return `${sec}s ago`
  const min = Math.round(sec / 60)
  if (min < 60) return `${min}m ago`
  return `${Math.round(min / 60)}h ago`
}

export function JoinTaikaiCard({ onJoined }) {
  const [open, setOpen] = useState(false)
  const [mode, setMode] = useState('lan') // 'lan' | 'usb'
  const [hubs, setHubs] = useState([])
  const [scanningLAN, setScanningLAN] = useState(false)
  const [hostAddr, setHostAddr] = useState('')
  const [code, setCode] = useState('')
  const [stationName, setStationName] = useState('Court B')
  const [role, setRole] = useState('court')
  const [pairID, setPairID] = useState('')
  const [joinStatus, setJoinStatus] = useState(null)

  const [usbDrives, setUsbDrives] = useState([])
  const [scanningUSB, setScanningUSB] = useState(false)
  const [enrollPreview, setEnrollPreview] = useState(null)
  const [enrollSource, setEnrollSource] = useState(null) // { fileBase64?, usbPath? }
  const [usbLocalName, setUsbLocalName] = useState('')

  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function scanLAN() {
    setScanningLAN(true)
    setError('')
    try {
      const data = await apiJSON('/api/sync/discover')
      setHubs(data.hubs || [])
    } catch (e) {
      setError(e.message)
    } finally {
      setScanningLAN(false)
    }
  }

  async function scanUSB() {
    setScanningUSB(true)
    setError('')
    try {
      const data = await apiJSON('/api/sync/usb')
      setUsbDrives(data.drives || [])
    } catch (e) {
      setError(e.message)
    } finally {
      setScanningUSB(false)
    }
  }

  useEffect(() => {
    if (!pairID) return
    let active = true
    const timer = setInterval(async () => {
      try {
        const st = await apiJSON('/api/sync/join/lan/' + encodeURIComponent(pairID))
        if (!active) return
        setJoinStatus(st)
        if (st.status === 'approved') {
          setPairID('')
          if (st.role === 'display') {
            window.location.href = '/display?session=' + encodeURIComponent(st.sessionID)
          } else {
            onJoined(st.sessionID)
          }
        } else if (st.status === 'rejected') {
          setPairID('')
          setError(st.reason || 'Join request was declined by Head Table.')
        }
      } catch (e) {
        if (active) setError(e.message)
      }
    }, 1500)
    return () => {
      active = false
      clearInterval(timer)
    }
  }, [pairID, onJoined])

  async function startLANJoin(e) {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      const addr = hostAddr.includes(':') ? hostAddr.trim() : hostAddr.trim() + ':41906'
      const data = await apiJSON('/api/sync/join/lan', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          hostAddr: addr,
          code: code.trim().toUpperCase(),
          stationName: stationName.trim(),
          role,
        }),
      })
      setPairID(data.pairID)
      setJoinStatus(data.status)
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  async function inspectUSBEnroll(source) {
    setBusy(true)
    setError('')
    try {
      let payload
      if (source.file) {
        const b64 = await fileToBase64(source.file)
        payload = { fileBase64: b64 }
        setEnrollSource(payload)
      } else if (source.usbPath) {
        payload = { usbPath: source.usbPath }
        setEnrollSource(payload)
      } else {
        throw new Error('Select an enrollment file first.')
      }
      const data = await apiJSON('/api/sync/join/usb/inspect', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      })
      setEnrollPreview(data)
      setUsbLocalName(data.invite_name || '')
    } catch (err) {
      setEnrollSource(null)
      setEnrollPreview(null)
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  async function acceptUSBEnroll() {
    if (!enrollSource) return
    setBusy(true)
    setError('')
    try {
      const data = await apiJSON('/api/sync/join/usb/accept', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          ...enrollSource,
          localName: usbLocalName.trim(),
        }),
      })
      setEnrollPreview(null)
      setEnrollSource(null)
      onJoined(data.session.id)
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <article className="practice-card">
      <div className="row spread">
        <div>
          <span className="door-kicker">Multi-court</span>
          <h3>Join an existing taikai</h3>
          <p className="muted">
            Connect this laptop as a court station, standby head table, helper, or remote TV display over LAN or USB.
          </p>
        </div>
        <button
          type="button"
          className={open ? '' : 'primary'}
          onClick={() => {
            const next = !open
            setOpen(next)
            if (next) scanLAN()
          }}
        >
          {open ? 'Hide' : 'Join taikai'}
        </button>
      </div>

      {open && (
        <div style={{ marginTop: '1rem' }}>
          <div className="buttons" style={{ marginBottom: '0.75rem' }}>
            <button
              type="button"
              className={mode === 'lan' ? 'primary' : ''}
              onClick={() => setMode('lan')}
            >
              Join over LAN (Wi-Fi / Ethernet)
            </button>
            <button
              type="button"
              className={mode === 'usb' ? 'primary' : ''}
              onClick={() => {
                setMode('usb')
                scanUSB()
              }}
            >
              Join with USB (.shinpanda-enroll)
            </button>
          </div>

          {error && <p role="alert">{error}</p>}

          {mode === 'lan' && !pairID && (
            <div>
              <div className="row spread" style={{ marginBottom: '0.5rem' }}>
                <small className="muted">
                  {scanningLAN
                    ? 'Looking for Head Table on the local network…'
                    : hubs.length > 0
                      ? `Found ${hubs.length} Head Table hub(s) on this network`
                      : 'No hubs auto-discovered (enter Head Table IP below)'}
                </small>
                <button type="button" onClick={scanLAN} disabled={scanningLAN}>
                  Scan LAN
                </button>
              </div>
              {hubs.length > 0 && (
                <div className="buttons" style={{ marginBottom: '0.75rem' }}>
                  {hubs.map((h) => (
                    <button
                      key={`${h.tournament_id}-${h.host}:${h.port}`}
                      type="button"
                      onClick={() => setHostAddr(`${h.host}:${h.port}`)}
                    >
                      Use {h.tournament_name || 'Head Table'} ({h.host}:{h.port})
                    </button>
                  ))}
                </div>
              )}

              <form onSubmit={startLANJoin} className="door-form">
                <div className="columns">
                  <label>
                    Head Table IP address
                    <input
                      required
                      placeholder="192.168.8.100:41906"
                      value={hostAddr}
                      onChange={(e) => setHostAddr(e.target.value)}
                    />
                  </label>
                  <label>
                    6-character pairing code
                    <input
                      required
                      maxLength={8}
                      placeholder="e.g. K7M4P2"
                      value={code}
                      onChange={(e) => setCode(e.target.value.toUpperCase())}
                    />
                  </label>
                </div>
                <div className="columns">
                  <label>
                    This laptop’s name
                    <input
                      required
                      placeholder="e.g. Court B"
                      value={stationName}
                      onChange={(e) => setStationName(e.target.value)}
                    />
                  </label>
                  <label>
                    Requested role
                    <select value={role} onChange={(e) => setRole(e.target.value)}>
                      <option value="court">Court timing &amp; scoring</option>
                      <option value="standby">Standby Head Table</option>
                      <option value="helper">Registration / Check-in helper</option>
                      <option value="spare">Spare laptop</option>
                      <option value="display">Remote TV display only</option>
                    </select>
                  </label>
                </div>
                <button className="primary" disabled={busy}>
                  {busy ? 'Connecting…' : 'Request to join'}
                </button>
              </form>
            </div>
          )}

          {mode === 'lan' && pairID && joinStatus && (
            <div className="warn-box" role="status">
              <h3>Confirm this 6-digit code at Head Table</h3>
              <p style={{ fontSize: '2rem', fontWeight: 700, letterSpacing: '0.12em', margin: '0.5rem 0' }}>
                {joinStatus.sas}
              </p>
              <p className="muted">
                Read <strong>{joinStatus.sas}</strong> to Head Table for{' '}
                <strong>{joinStatus.tournamentName || 'this taikai'}</strong>. Waiting for approval…
              </p>
              <button
                type="button"
                onClick={() => {
                  setPairID('')
                  setJoinStatus(null)
                }}
              >
                Cancel
              </button>
            </div>
          )}

          {mode === 'usb' && (
            <div>
              <div className="row spread" style={{ marginBottom: '0.5rem' }}>
                <small className="muted">
                  Plug in the USB stick from Head Table, or pick a <code>.shinpanda-enroll</code> file.
                </small>
                <button type="button" onClick={scanUSB} disabled={scanningUSB}>
                  {scanningUSB ? 'Scanning…' : 'Scan USB'}
                </button>
              </div>
              {usbDrives.flatMap((d) =>
                (d.files || [])
                  .filter((f) => f.kind === 'enroll')
                  .map((f) => (
                    <div key={f.path} className="row spread" style={{ marginBottom: '0.4rem' }}>
                      <span>
                        <strong>{d.name}</strong> / {f.name}
                      </span>
                      <button
                        type="button"
                        onClick={() => inspectUSBEnroll({ usbPath: f.path, name: f.name })}
                      >
                        Select
                      </button>
                    </div>
                  )),
              )}
              <label style={{ display: 'block', marginTop: '0.5rem' }}>
                Or choose <code>.shinpanda-enroll</code> file
                <input
                  type="file"
                  accept=".shinpanda-enroll"
                  onChange={(e) => {
                    const file = e.target.files?.[0]
                    if (file) inspectUSBEnroll({ file })
                  }}
                />
              </label>

              {enrollPreview && (
                <div className="warn-box" style={{ marginTop: '0.75rem' }}>
                  <h4>Verify Head Table fingerprint before joining</h4>
                  <p>
                    Tournament: <strong>{enrollPreview.tournament_name}</strong> · Role:{' '}
                    <strong>{enrollPreview.role}</strong>
                  </p>
                  <p>
                    Head Table fingerprint:{' '}
                    <strong style={{ fontFamily: 'monospace', fontSize: '1.1rem' }}>
                      {enrollPreview.bootstrap_fingerprint}
                    </strong>
                  </p>
                  <label>
                    Local station name
                    <input
                      value={usbLocalName}
                      onChange={(e) => setUsbLocalName(e.target.value)}
                      placeholder={enrollPreview.invite_name || 'Court B'}
                    />
                  </label>
                  <div className="buttons" style={{ marginTop: '0.5rem' }}>
                    <button
                      type="button"
                      className="primary"
                      disabled={busy}
                      onClick={acceptUSBEnroll}
                    >
                      {busy ? 'Joining…' : 'Confirm & Join'}
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        setEnrollPreview(null)
                        setEnrollSource(null)
                      }}
                    >
                      Cancel
                    </button>
                  </div>
                </div>
              )}
            </div>
          )}
        </div>
      )}
    </article>
  )
}

export function SyncStatusFooter({ sessionID, onOpenSync }) {
  const [ov, setOv] = useState(null)

  useEffect(() => {
    if (!sessionID) return
    let active = true
    async function load() {
      try {
        const data = await apiJSON('/api/sessions/' + encodeURIComponent(sessionID) + '/sync')
        if (active) setOv(data)
      } catch {}
    }
    load()
    const timer = setInterval(load, 5000)
    return () => {
      active = false
      clearInterval(timer)
    }
  }, [sessionID])

  if (!ov) return null
  const multiCourt =
    ov.hubRunning ||
    Boolean(ov.clientStatus) ||
    Boolean(ov.lora?.running) ||
    (ov.stations && ov.stations.length > 1) ||
    Boolean(ov.authorityMovedTo) ||
    (ov.forks && ov.forks.length > 0)
  if (!multiCourt) return null

  return (
    <footer
      role="status"
      style={{
        marginTop: '1.25rem',
        padding: '0.65rem 0.9rem',
        borderRadius: '8px',
        border: '1px solid var(--border, #ccc)',
        display: 'flex',
        flexWrap: 'wrap',
        justifyContent: 'space-between',
        alignItems: 'center',
        gap: '0.5rem',
        fontSize: '0.9rem',
      }}
    >
      <div>
        {ov.forks && ov.forks.length > 0 ? (
          <strong>WARNING: Log fork detected — open Sync &amp; Stations immediately.</strong>
        ) : ov.authorityMovedTo ? (
          <strong>
            Head Table authority moved to {ov.authorityMovedTo}. Head-table actions are locked here.
          </strong>
        ) : ov.hubRunning ? (
          <span>
            <strong>Head Table LAN sync active</strong> · Code <code>{ov.pairCode}</code> ·{' '}
            {(ov.stations || []).length} station(s)
            {(ov.pendingPairings || []).length > 0 &&
              ` · ${ov.pendingPairings.length} waiting approval`}
          </span>
        ) : ov.clientStatus ? (
          <span>
            <strong>
              {ov.stations?.find((s) => s.isSelf)?.courtName ||
                (ov.role === 'court'
                  ? 'Court station'
                  : ov.role === 'standby'
                    ? 'Standby Head Table'
                    : ov.role)}
            </strong>{' '}
            ·{' '}
            {ov.clientStatus.connected
              ? ov.clientStatus.pending_count > 0
                ? `Connected · ${ov.clientStatus.pending_count} update(s) sending`
                : `Connected · All scores synced (${formatAge(ov.clientStatus.last_synced_at)})`
              : `Offline — keep scoring${ov.clientStatus.pending_count > 0 ? ` (${ov.clientStatus.pending_count} waiting to send)` : ''}`}
          </span>
        ) : ov.lora?.running ? (
          <span>
            <strong>
              {ov.isMain
                ? 'Head Table · 915 MHz LoRa Radio'
                : `${ov.stations?.find((s) => s.isSelf)?.courtName || 'Court station'} · 915 MHz LoRa Radio`}
            </strong>{' '}
            · {ov.lora.freqMHz || 915} MHz (Ch {ov.lora.channel})
            {ov.lora.rescueMode ? ' · Radio Rescue Mode' : ''}
            {ov.lora.lastSyncedAt
              ? ` · Synced ${formatAge(ov.lora.lastSyncedAt)}`
              : ov.isMain
                ? ` · ${(ov.lora.connectedPeers || []).length} peer(s)`
                : ' · Waiting for Head Table'}
          </span>
        ) : (
          <span>
            Multi-court session · {(ov.stations || []).length} station(s) enrolled
          </span>
        )}
      </div>
      <button type="button" onClick={onOpenSync}>
        Sync &amp; Stations
      </button>
    </footer>
  )
}

export default function SyncPanel({
  session,
  sessions,
  operatorName,
  onSessionRefresh,
  onInspectBout,
}) {
  const [ov, setOv] = useState(null)
  const [usbDrives, setUsbDrives] = useState([])
  const [loraPorts, setLoraPorts] = useState([])
  const [loraPort, setLoraPort] = useState('')
  const [loraChannel, setLoraChannel] = useState(65)
  const [loraPower, setLoraPower] = useState(10)
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState('')
  const [error, setError] = useState('')

  // Approval inputs keyed by pairID
  const [sasInputs, setSasInputs] = useState({})
  const [roleInputs, setRoleInputs] = useState({})
  const [courtInputs, setCourtInputs] = useState({})

  // Create USB enroll bundle form
  const [enrollName, setEnrollName] = useState('Court B')
  const [enrollRole, setEnrollRole] = useState('court')
  const [enrollCourt, setEnrollCourt] = useState('')

  // Standby promotion & station revoke confirms
  const [confirmPromote, setConfirmPromote] = useState(false)
  const [confirmReassign, setConfirmReassign] = useState(null) // { courtID, courtName, deviceID, stationName }
  const [adoptSnap, setAdoptSnap] = useState(null) // { eventID, currentResultID, currentStatus, currentInProgress, strandedSummary, proposedAdoption }
  const [adoptNote, setAdoptNote] = useState('')
  const [adoptPaperChecked, setAdoptPaperChecked] = useState(false)
  const [adoptStaleNotice, setAdoptStaleNotice] = useState('')
  const loadSeqRef = React.useRef(0)
  const [confirmRevoke, setConfirmRevoke] = useState('')

  // Add court form (Head Table)
  const [newCourtName, setNewCourtName] = useState('')

  // Attach Whiteboard form
  const [wbSourceID, setWbSourceID] = useState('')
  const [wbDivision, setWbDivision] = useState('Imported fallback')

  async function refresh() {
    const seq = ++loadSeqRef.current
    try {
      const data = await apiJSON('/api/sessions/' + encodeURIComponent(session.id) + '/sync')
      if (seq !== loadSeqRef.current) return
      setOv(data)
    } catch (e) {
      if (seq === loadSeqRef.current) setError(e.message)
    }
  }

  // Invalidate any open Review Inbox adoption confirmation if the bout's official
  // status, revision, eligibility, or reconstructed proposal changed during polling.
  useEffect(() => {
    if (!adoptSnap || !ov?.reviewInboxDetails) return
    const cur = ov.reviewInboxDetails.find((d) => d.eventID === adoptSnap.eventID)
    const curSummary = cur ? cur.strandedSummary || cur.summary || '' : ''
    const curProposalJSON = cur ? JSON.stringify(cur.proposedAdoption || null) : ''
    if (
      !cur ||
      !cur.canAdopt ||
      Boolean(cur.alreadyAdopted) ||
      (cur.currentResultID || '') !== (adoptSnap.currentResultID || '') ||
      (cur.currentStatus || '') !== (adoptSnap.currentStatus || '') ||
      curSummary !== (adoptSnap.strandedSummary || '') ||
      curProposalJSON !== (adoptSnap.proposalJSON || '')
    ) {
      setAdoptPaperChecked(false)
      setAdoptSnap(null)
      setAdoptStaleNotice(
        'This bout or stranded report changed while you were reviewing it — re-check against paper before confirming adoption.',
      )
    }
  }, [ov?.reviewInboxDetails, adoptSnap])

  async function scanLoRaPorts() {
    try {
      const res = await apiJSON('/api/lora/ports')
      const list = res.ports || []
      setLoraPorts(list)
      // Only auto-select when exactly 1 radio is detected; multiple ports require explicit choice.
      if (!loraPort && list.length === 1) {
        setLoraPort(list[0].Path || list[0].path || '')
      }
    } catch {}
  }

  useEffect(() => {
    refresh()
    scanLoRaPorts()
    const t = setInterval(refresh, 4000)
    return () => clearInterval(t)
  }, [session.id])

  async function runAction(fn, okMsg) {
    setBusy(true)
    setError('')
    setNotice('')
    try {
      const res = await fn()
      if (okMsg) setNotice(typeof okMsg === 'function' ? okMsg(res) : okMsg)
      await refresh()
      if (onSessionRefresh) onSessionRefresh()
    } catch (e) {
      setError(e.message)
    } finally {
      setBusy(false)
    }
  }

  async function scanUSB() {
    setBusy(true)
    setError('')
    try {
      const data = await apiJSON('/api/sync/usb')
      setUsbDrives(data.drives || [])
      if ((data.drives || []).length === 0) {
        setNotice('No removable USB drives detected. You can still use the file picker below.')
      }
    } catch (e) {
      setError(e.message)
    } finally {
      setBusy(false)
    }
  }

  async function importPackFile(file) {
    const b64 = await fileToBase64(file)
    await runAction(
      () =>
        apiJSON('/api/sessions/' + encodeURIComponent(session.id) + '/ktpack', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ fileBase64: b64 }),
        }),
      (res) => res.summary || 'Update pack imported.',
    )
  }

  async function createEnrollBundle(drivePath = '') {
    await runAction(
      async () => {
        const res = await apiJSON(
          '/api/sessions/' + encodeURIComponent(session.id) + '/enroll-bundle',
          {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
              requestID: newReqID('enroll'),
              stationName: enrollName.trim(),
              role: enrollRole,
              courtID: enrollRole === 'court' ? enrollCourt : '',
              operator: operatorName || '',
              drivePath,
            }),
          },
        )
        if (res.fileBase64) {
          const bytes = Uint8Array.from(atob(res.fileBase64), (c) => c.charCodeAt(0))
          const blob = new Blob([bytes], { type: 'application/octet-stream' })
          const url = URL.createObjectURL(blob)
          const a = document.createElement('a')
          a.href = url
          a.download = res.filename
          a.click()
          setTimeout(() => URL.revokeObjectURL(url), 5000)
        }
        return res
      },
      (res) =>
        res.message
          ? `${res.message} (${res.filename}) — Head Table fingerprint: ${res.preview.bootstrap_fingerprint}`
          : `Downloaded ${res.filename} — compare fingerprint ${res.preview.bootstrap_fingerprint} on the joining laptop.`,
    )
  }

  if (!ov) return <p>Loading sync status…</p>

  const attachableWhiteboards = (sessions || []).filter(
    (s) => s.id !== session.id && !s.practice && s.completed > 0,
  )

  return (
    <section aria-label="Sync and Stations">
      <h2>Sync &amp; Stations</h2>
      <p className="muted">
        This laptop: <strong>{ov.isMain ? 'Head Table (Main)' : ov.isStandby ? 'Standby Head Table' : session.court || ov.role}</strong>
        {ov.bootstrapFingerprint ? (
          <>
            {' '}· Tournament fingerprint: <code>{ov.bootstrapFingerprint}</code>
          </>
        ) : null}
      </p>
      <details style={{ marginBottom: '0.75rem' }}>
        <summary>Technical station details</summary>
        <p className="muted" style={{ marginTop: '0.35rem' }}>
          Device ID: <code>{ov.deviceID}</code> · Role: <code>{ov.role}</code>
        </p>
      </details>

      {error && <p role="alert">{error}</p>}
      {notice && (
        <p role="status" className="warn-box">
          {notice}
        </p>
      )}

      {ov.authorityMovedTo && (
        <aside role="alert" className="warn-box">
          <h3>Main authority moved to {ov.authorityMovedTo}</h3>
          <p>
            Another laptop was promoted to Head Table. Head-table changes are locked here so
            standings never split. If this laptop still owns a court, court scoring remains active.
          </p>
        </aside>
      )}

      {ov.forks && ov.forks.length > 0 && (
        <aside role="alert" className="warn-box">
          <h3>Log fork detected ({ov.forks.length})</h3>
          <p>
            Two laptops signed different events with the same sequence number. Stop syncing the
            affected laptop, verify paper sheets, and re-enroll it with a fresh station key.
          </p>
          <ul>
            {ov.forks.map((f, i) => (
              <li key={i}>
                <code>{f.device}</code> #{f.seq}: {f.reason}
              </li>
            ))}
          </ul>
        </aside>
      )}

      {/* LAN Sync Hub (Head Table only) */}
      {ov.isMain && (
        <article className="session-card">
          <div className="row spread">
            <div>
              <h3>LAN Multi-Court Sync (Head Table)</h3>
              <p className="muted">
                {ov.hubRunning
                  ? `Ready for court laptops on ${ov.hubAddr} (encrypted local link)`
                  : 'Off in single-laptop mode (stays private to this laptop until turned on).'}
              </p>
            </div>
            <div className="buttons">
              {!ov.hubRunning ? (
                <button
                  type="button"
                  className="primary"
                  disabled={busy}
                  onClick={() =>
                    runAction(
                      () =>
                        apiJSON('/api/sessions/' + encodeURIComponent(session.id) + '/sync/hub', {
                          method: 'POST',
                          headers: { 'Content-Type': 'application/json' },
                          body: JSON.stringify({ action: 'start' }),
                        }),
                      'LAN sync hub started.',
                    )
                  }
                >
                  Enable multi-court sync
                </button>
              ) : (
                <>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() =>
                      runAction(
                        () =>
                          apiJSON('/api/sessions/' + encodeURIComponent(session.id) + '/sync/hub', {
                            method: 'POST',
                            headers: { 'Content-Type': 'application/json' },
                            body: JSON.stringify({ action: 'rotate' }),
                          }),
                        'Generated fresh pairing code.',
                      )
                    }
                  >
                    New code
                  </button>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() =>
                      runAction(
                        () =>
                          apiJSON('/api/sessions/' + encodeURIComponent(session.id) + '/sync/hub', {
                            method: 'POST',
                            headers: { 'Content-Type': 'application/json' },
                            body: JSON.stringify({ action: 'stop' }),
                          }),
                        'LAN sync hub stopped.',
                      )
                    }
                  >
                    Stop LAN sync
                  </button>
                </>
              )}
            </div>
          </div>

          {ov.hubRunning && (
            <div style={{ marginTop: '0.75rem' }}>
              <p>
                Pairing code:{' '}
                <strong style={{ fontSize: '1.4rem', letterSpacing: '0.12em' }}>
                  {ov.pairCode}
                </strong>{' '}
                <small className="muted">(single-use, rotates after approval)</small>
              </p>
              {ov.lanIPs && ov.lanIPs.length > 0 && (
                <p className="muted">
                  LAN address(es):{' '}
                  {ov.lanIPs.map((ip) => (
                    <code key={ip} style={{ marginRight: '0.5rem' }}>
                      {ip}:{ov.hubAddr?.split(':').pop() || '41906'}
                    </code>
                  ))}
                </p>
              )}

              {(ov.pendingPairings || []).length > 0 && (
                <div className="warn-box" style={{ marginTop: '0.75rem' }}>
                  <h4>Stations waiting for approval</h4>
                  {ov.pendingPairings.map((p) => {
                    const chosenRole = roleInputs[p.pair_id] || p.requested_role
                    // Smart default: pre-select a court matching the laptop's requested name or an unassigned court.
                    const suggestedCourt =
                      (ov.courts || []).find(
                        (c) =>
                          c.name.toLowerCase() ===
                          (p.station_name || '').trim().toLowerCase(),
                      )?.courtID ||
                      (ov.courts || []).find(
                        (c) =>
                          c.deviceID === ov.authorityMain &&
                          c.name.toLowerCase() !== 'court a',
                      )?.courtID ||
                      ''
                    const chosenCourt =
                      courtInputs[p.pair_id] !== undefined
                        ? courtInputs[p.pair_id]
                        : suggestedCourt
                    return (
                      <div key={p.pair_id} style={{ padding: '0.5rem 0', borderTop: '1px solid var(--border, #ccc)' }}>
                        <p>
                          <strong>{p.station_name}</strong> requested{' '}
                          <strong>{p.requested_role}</strong>
                        </p>
                        <div className="columns">
                          <label>
                            Type 6-digit code shown on joining screen
                            <input
                              placeholder="XXX-XXX"
                              value={sasInputs[p.pair_id] || ''}
                              onChange={(e) =>
                                setSasInputs({ ...sasInputs, [p.pair_id]: e.target.value })
                              }
                            />
                          </label>
                          <label>
                            Approve role
                            <select
                              value={chosenRole}
                              onChange={(e) =>
                                setRoleInputs({ ...roleInputs, [p.pair_id]: e.target.value })
                              }
                            >
                              <option value="court">Court</option>
                              <option value="standby">Standby Head Table</option>
                              <option value="helper">Helper</option>
                              <option value="spare">Spare</option>
                              <option value="display">Remote TV display</option>
                            </select>
                          </label>
                          {chosenRole === 'court' && (
                            <label>
                              Which court will this laptop run?
                              <select
                                value={chosenCourt}
                                onChange={(e) =>
                                  setCourtInputs({ ...courtInputs, [p.pair_id]: e.target.value })
                                }
                              >
                                <option value="">Assign later</option>
                                {(ov.courts || []).map((c) => (
                                  <option key={c.courtID} value={c.courtID}>
                                    {c.name} (currently {c.stationName})
                                  </option>
                                ))}
                              </select>
                            </label>
                          )}
                        </div>
                        <div className="buttons" style={{ marginTop: '0.4rem' }}>
                          <button
                            type="button"
                            className="primary"
                            disabled={busy}
                            onClick={() =>
                              runAction(
                                () =>
                                  apiJSON(
                                    '/api/sessions/' +
                                      encodeURIComponent(session.id) +
                                      '/sync/pair/approve',
                                    {
                                      method: 'POST',
                                      headers: { 'Content-Type': 'application/json' },
                                      body: JSON.stringify({
                                        pairID: p.pair_id,
                                        sas: sasInputs[p.pair_id] || '',
                                        role: chosenRole,
                                        courtID: chosenCourt,
                                        operator: operatorName || '',
                                      }),
                                    },
                                  ),
                                `Approved ${p.station_name}.`,
                              )
                            }
                          >
                            Approve station
                          </button>
                          <button
                            type="button"
                            disabled={busy}
                            onClick={() =>
                              runAction(
                                () =>
                                  apiJSON(
                                    '/api/sessions/' +
                                      encodeURIComponent(session.id) +
                                      '/sync/pair/reject',
                                    {
                                      method: 'POST',
                                      headers: { 'Content-Type': 'application/json' },
                                      body: JSON.stringify({ pairID: p.pair_id }),
                                    },
                                  ),
                                `Declined ${p.station_name}.`,
                              )
                            }
                          >
                            Decline
                          </button>
                        </div>
                      </div>
                    )
                  })}
                </div>
              )}
            </div>
          )}
        </article>
      )}

      {/* 915 MHz LoRa Radio Sync (Head Table & Court stations — for venues without Wi-Fi) */}
      {ov.role !== 'display' && (
        <article className="session-card">
          <div className="row spread">
            <div>
              <h3>LoRa Radio Sync (915 MHz Canadian ISM)</h3>
              <p className="muted">
                {ov.lora?.running
                  ? `${ov.lora.mode === 'hub' ? 'Head Table Radio Hub' : 'Court Radio Link'} active · ${ov.lora.freqMHz} MHz (Ch ${ov.lora.channel}, SF${ov.lora.sf}, ${ov.lora.bwKHz} kHz, ${ov.lora.powerDBm} dBm, ${ov.lora.firmware || 'SX1262'})`
                  : 'Optional encrypted 915 MHz radio link for venues without Wi-Fi. Seed new courts by USB first, then start 915 MHz radio here.'}
              </p>
            </div>
            <div className="buttons">
              {!ov.lora?.running ? (
                <>
                  <button type="button" disabled={busy} onClick={scanLoRaPorts}>
                    Scan USB radios
                  </button>
                  <button
                    type="button"
                    className="primary"
                    disabled={busy}
                    onClick={() =>
                      runAction(
                        () =>
                          apiJSON(
                            '/api/sessions/' + encodeURIComponent(session.id) + '/sync/lora/start',
                            {
                              method: 'POST',
                              headers: { 'Content-Type': 'application/json' },
                              body: JSON.stringify({
                                port: loraPort,
                                channel: Number(loraChannel) || 65,
                                powerDBm: Number(loraPower) || 10,
                              }),
                            },
                          ),
                        ov.isMain
                          ? '915 MHz LoRa Radio Hub started.'
                          : '915 MHz LoRa Court Radio connected.',
                      )
                    }
                  >
                    {ov.isMain ? 'Start 915 MHz Radio Hub' : 'Connect via 915 MHz Radio'}
                  </button>
                </>
              ) : (
                <button
                  type="button"
                  disabled={busy}
                  onClick={() =>
                    runAction(
                      () =>
                        apiJSON(
                          '/api/sessions/' + encodeURIComponent(session.id) + '/sync/lora/stop',
                          { method: 'POST' },
                        ),
                      '915 MHz LoRa radio stopped.',
                    )
                  }
                >
                  Stop LoRa radio
                </button>
              )}
            </div>
          </div>

          {!ov.lora?.running ? (
            <div className="row" style={{ marginTop: '0.6rem', gap: '0.65rem', flexWrap: 'wrap' }}>
              <label style={{ minWidth: '220px' }}>
                USB LoRa dongle
                {loraPorts.length > 0 ? (
                  <select
                    value={loraPort}
                    onChange={(e) => setLoraPort(e.target.value)}
                  >
                    <option value="">Choose detected radio…</option>
                    {loraPorts.map((p) => {
                      const pPath = p.Path || p.path || ''
                      const pLabel = p.Label || p.label || pPath
                      return (
                        <option key={pPath} value={pPath}>
                          {pLabel}
                        </option>
                      )
                    })}
                  </select>
                ) : (
                  <input
                    value={loraPort}
                    onChange={(e) => setLoraPort(e.target.value)}
                    placeholder="e.g. COM4 or /dev/cu.usbmodem…"
                  />
                )}
              </label>
              <label>
                Channel (Canadian 915 MHz)
                <select
                  value={loraChannel}
                  onChange={(e) => setLoraChannel(Number(e.target.value))}
                >
                  <option value={65}>Ch 65 · 915 MHz (default)</option>
                  <option value={67}>Ch 67 · 917 MHz</option>
                  <option value={70}>Ch 70 · 920 MHz</option>
                  <option value={73}>Ch 73 · 923 MHz</option>
                </select>
              </label>
              <label>
                Power
                <select
                  value={loraPower}
                  onChange={(e) => setLoraPower(Number(e.target.value))}
                >
                  <option value={10}>10 dBm · Indoor / Desk</option>
                  <option value={14}>14 dBm · Standard Gym</option>
                  <option value={20}>20 dBm · Large Hall</option>
                </select>
              </label>
            </div>
          ) : (
            <div style={{ marginTop: '0.5rem', fontSize: '0.9rem' }}>
              <span>
                Port: <code>{ov.lora.port}</code> · Sent: <strong>{ov.lora.txMessages || 0}</strong> · Received:{' '}
                <strong>{ov.lora.rxMessages || 0}</strong> · Retries: {ov.lora.retries || 0}
                {ov.lora.lastSyncedAt ? ` · Last synced ${formatAge(ov.lora.lastSyncedAt)}` : ''}
              </span>
              {ov.lora.rescueMode && (
                <div className="warn-box" style={{ marginTop: '0.4rem' }}>
                  <strong>Radio Rescue Mode active:</strong> prioritizing confirmed results and court moves while RF traffic is congested.
                </div>
              )}
              {ov.lora.lastError && (
                <div className="muted" style={{ marginTop: '0.3rem' }}>
                  Radio status: {ov.lora.lastError}
                </div>
              )}
            </div>
          )}
        </article>
      )}

      {/* Non-Main Station Controls (Court Handoff & Standby Promotion) */}
      {!ov.isMain && (
        <article className="session-card">
          <h3>This station</h3>
          {ov.clientStatus && (
            <p>
              Status:{' '}
              <strong>{ov.clientStatus.connected ? 'Connected to Head Table' : 'Offline — keep scoring'}</strong>{' '}
              · Last synced: {formatAge(ov.clientStatus.last_synced_at)} · Saved here: #
              {ov.clientStatus.last_local_seq} · Received by Main: #
              {ov.clientStatus.last_acked_seq}
            </p>
          )}
          <div className="buttons">
            {ov.clientStatus && session.courtID && (
              <button
                type="button"
                disabled={busy}
                onClick={() =>
                  runAction(
                    () =>
                      apiJSON(
                        '/api/sessions/' + encodeURIComponent(session.id) + '/sync/handoff',
                        {
                          method: 'POST',
                          headers: { 'Content-Type': 'application/json' },
                          body: JSON.stringify({
                            courtID: session.courtID,
                            cancel: Boolean(ov.clientStatus.handoff_pending),
                          }),
                        },
                      ),
                    ov.clientStatus.handoff_pending
                      ? 'Cancelled court handoff request.'
                      : 'Handoff requested — keep scoring until Head Table completes reassignment.',
                  )
                }
              >
                {ov.clientStatus.handoff_pending ? 'Cancel court handoff' : 'Hand over court'}
              </button>
            )}

            {ov.isStandby && !confirmPromote && (
              <button
                type="button"
                className="danger"
                disabled={busy}
                onClick={() => setConfirmPromote(true)}
              >
                Promote to Head Table (Main)
              </button>
            )}
          </div>

          {ov.isStandby && confirmPromote && (
            <div className="warn-box" style={{ marginTop: '0.75rem' }}>
              <h4>Emergency Standby Promotion</h4>
              <p>
                Only promote if the original Head Table laptop has failed. Courts will automatically
                switch to this laptop once LAN sync starts.
              </p>
              <div className="buttons">
                <button
                  type="button"
                  className="danger"
                  disabled={busy}
                  onClick={() => {
                    setConfirmPromote(false)
                    runAction(
                      () =>
                        apiJSON(
                          '/api/sessions/' + encodeURIComponent(session.id) + '/sync/promote',
                          {
                            method: 'POST',
                            headers: { 'Content-Type': 'application/json' },
                            body: JSON.stringify({
                              requestID: newReqID('promote'),
                              operator: operatorName || '',
                              startHub: true,
                            }),
                          },
                        ),
                      'This laptop is now Head Table (Main) and accepting court connections.',
                    )
                  }}
                >
                  Confirm promotion to Main
                </button>
                <button type="button" onClick={() => setConfirmPromote(false)}>
                  Cancel
                </button>
              </div>
            </div>
          )}
        </article>
      )}

      {/* Enrolled Stations & Courts */}
      <article className="session-card">
        <div className="row spread">
          <h3>Stations ({(ov.stations || []).length}) &amp; Courts ({(ov.courts || []).length})</h3>
          {ov.isMain && (
            <form
              className="row"
              style={{ gap: '0.4rem' }}
              onSubmit={(e) => {
                e.preventDefault()
                if (!newCourtName.trim()) return
                const name = newCourtName.trim()
                setNewCourtName('')
                runAction(
                  () =>
                    apiJSON('/api/sessions/' + encodeURIComponent(session.id) + '/sync/courts', {
                      method: 'POST',
                      headers: { 'Content-Type': 'application/json' },
                      body: JSON.stringify({
                        requestID: newReqID('court'),
                        name,
                        operator: operatorName || '',
                      }),
                    }),
                  `Added ${name}.`,
                )
              }}
            >
              <input
                placeholder="Add court (e.g. Court B)"
                value={newCourtName}
                onChange={(e) => setNewCourtName(e.target.value)}
              />
              <button type="submit" disabled={busy || !newCourtName.trim()}>
                Add court
              </button>
            </form>
          )}
        </div>
        {(ov.stations || []).map((st) => (
          <div
            key={st.deviceID}
            className="row spread"
            style={{ padding: '0.5rem 0', borderTop: '1px solid var(--border, #ddd)' }}
          >
            <div>
              <strong>{st.name || st.deviceID}</strong>{' '}
              <small className="muted">
                · {st.role}
                {st.isMain && ' · Active Head Table'}
                {st.isStandby && ' · Standby Main'}
                {st.courtName && ` · ${st.courtName}`}
                {st.revoked && ' · REVOKED'}
                {st.handoffPending && ' · Handoff requested'}
                {st.lastSeq > 0 && ` · #${st.lastSeq}`}
                {st.lastSeenAt > 0 && ` · Seen ${formatAge(st.lastSeenAt)}`}
              </small>
            </div>
            {ov.isMain && !st.isMain && !st.revoked && (
              <div className="buttons">
                {st.role !== 'display' && !st.isStandby && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() =>
                      runAction(
                        () =>
                          apiJSON(
                            '/api/sessions/' + encodeURIComponent(session.id) + '/sync/standby',
                            {
                              method: 'POST',
                              headers: { 'Content-Type': 'application/json' },
                              body: JSON.stringify({
                                requestID: newReqID('standby'),
                                deviceID: st.deviceID,
                                operator: operatorName || '',
                              }),
                            },
                          ),
                        `${st.name} designated as Standby Main.`,
                      )
                    }
                  >
                    Set Standby
                  </button>
                )}
                {st.role !== 'display' &&
                  (ov.courts || []).map(
                    (c) =>
                      c.deviceID !== st.deviceID &&
                      (confirmReassign &&
                      confirmReassign.courtID === c.courtID &&
                      confirmReassign.deviceID === st.deviceID ? (
                        <React.Fragment key={c.courtID}>
                          <button
                            type="button"
                            className="danger"
                            disabled={busy}
                            onClick={() => {
                              setConfirmReassign(null)
                              runAction(
                                () =>
                                  apiJSON(
                                    '/api/sessions/' +
                                      encodeURIComponent(session.id) +
                                      '/sync/reassign-court',
                                    {
                                      method: 'POST',
                                      headers: { 'Content-Type': 'application/json' },
                                      body: JSON.stringify({
                                        requestID: newReqID('reassign'),
                                        courtID: c.courtID,
                                        deviceID: st.deviceID,
                                        operator: operatorName || '',
                                      }),
                                    },
                                  ),
                                `Assigned ${c.name} to ${st.name}.`,
                              )
                            }}
                          >
                            Confirm move {c.name}
                          </button>
                          <button
                            type="button"
                            onClick={() => setConfirmReassign(null)}
                          >
                            Cancel
                          </button>
                        </React.Fragment>
                      ) : (
                        <button
                          key={c.courtID}
                          type="button"
                          disabled={busy}
                          onClick={() =>
                            setConfirmReassign({
                              courtID: c.courtID,
                              courtName: c.name,
                              deviceID: st.deviceID,
                              stationName: st.name,
                            })
                          }
                        >
                          Assign {c.name}
                        </button>
                      )),
                  )}
                {confirmRevoke === st.deviceID ? (
                  <>
                    <button
                      type="button"
                      className="danger"
                      disabled={busy}
                      onClick={() => {
                        setConfirmRevoke('')
                        runAction(
                          () =>
                            apiJSON(
                              '/api/sessions/' + encodeURIComponent(session.id) + '/sync/revoke',
                              {
                                method: 'POST',
                                headers: { 'Content-Type': 'application/json' },
                                body: JSON.stringify({
                                  requestID: newReqID('revoke'),
                                  deviceID: st.deviceID,
                                  operator: operatorName || '',
                                }),
                              },
                            ),
                          `Revoked ${st.name}.`,
                        )
                      }}
                    >
                      Confirm revoke
                    </button>
                    <button type="button" onClick={() => setConfirmRevoke('')}>
                      Cancel
                    </button>
                  </>
                ) : (
                  <button type="button" onClick={() => setConfirmRevoke(st.deviceID)}>
                    Revoke
                  </button>
                )}
              </div>
            )}
          </div>
        ))}
      </article>

      {/* USB Sync (.ktpack & .shinpanda-enroll) */}
      <article className="session-card">
        <div className="row spread">
          <div>
            <h3>USB Sync (.ktpack)</h3>
            <p className="muted">
              Works completely offline. Export carries everything this laptop knows so one USB stick
              syncs the whole hall.
            </p>
          </div>
          <div className="buttons">
            <a
              className="btn-link"
              href={'/api/sessions/' + encodeURIComponent(session.id) + '/ktpack'}
              download
            >
              Download .ktpack
            </a>
            <button type="button" disabled={busy} onClick={scanUSB}>
              Sync with USB
            </button>
          </div>
        </div>

        {usbDrives.length > 0 && (
          <div style={{ marginTop: '0.75rem' }}>
            {usbDrives.map((d) => (
              <div
                key={d.path}
                style={{ padding: '0.5rem 0', borderTop: '1px solid var(--border, #ddd)' }}
              >
                <div className="row spread">
                  <strong>USB: {d.name}</strong>
                  <button
                    type="button"
                    className="primary"
                    disabled={busy}
                    onClick={() =>
                      runAction(
                        () =>
                          apiJSON(
                            '/api/sessions/' + encodeURIComponent(session.id) + '/ktpack/save-usb',
                            {
                              method: 'POST',
                              headers: { 'Content-Type': 'application/json' },
                              body: JSON.stringify({ drivePath: d.path }),
                            },
                          ),
                        (res) => `${res.message} (${res.path})`,
                      )
                    }
                  >
                    Save .ktpack to {d.name}
                  </button>
                </div>
                {(d.files || [])
                  .filter((f) => f.kind === 'ktpack')
                  .map((f) => (
                    <div key={f.path} className="row spread" style={{ marginTop: '0.35rem' }}>
                      <span>{f.name}</span>
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() =>
                          runAction(
                            () =>
                              apiJSON(
                                '/api/sessions/' + encodeURIComponent(session.id) + '/ktpack',
                                {
                                  method: 'POST',
                                  headers: { 'Content-Type': 'application/json' },
                                  body: JSON.stringify({ usbPath: f.path }),
                                },
                              ),
                            (res) => res.summary,
                          )
                        }
                      >
                        Import
                      </button>
                    </div>
                  ))}
              </div>
            ))}
          </div>
        )}

        <label style={{ display: 'block', marginTop: '0.75rem' }}>
          Import <code>.ktpack</code> from file
          <input
            type="file"
            accept=".ktpack"
            onChange={(e) => {
              const f = e.target.files?.[0]
              if (f) importPackFile(f)
              e.target.value = ''
            }}
          />
        </label>

        {ov.isMain && (
          <details style={{ marginTop: '0.85rem' }}>
            <summary>Create one-time USB station enrollment (.shinpanda-enroll)</summary>
            <p className="muted" style={{ marginTop: '0.4rem' }}>
              Sets up an offline laptop in one USB trip. The joining laptop generates its own
              private key locally; compare fingerprint <code>{ov.bootstrapFingerprint}</code> on
              both screens.
            </p>
            <div className="columns">
              <label>
                Station name
                <input value={enrollName} onChange={(e) => setEnrollName(e.target.value)} />
              </label>
              <label>
                Role
                <select value={enrollRole} onChange={(e) => setEnrollRole(e.target.value)}>
                  <option value="court">Court</option>
                  <option value="standby">Standby Head Table</option>
                  <option value="helper">Helper</option>
                  <option value="spare">Spare</option>
                </select>
              </label>
              {enrollRole === 'court' && (
                <label>
                  Pre-assign court
                  <select value={enrollCourt} onChange={(e) => setEnrollCourt(e.target.value)}>
                    <option value="">Assign later</option>
                    {(ov.courts || []).map((c) => (
                      <option key={c.courtID} value={c.courtID}>
                        {c.name}
                      </option>
                    ))}
                  </select>
                </label>
              )}
            </div>
            <div className="buttons" style={{ marginTop: '0.5rem' }}>
              <button
                type="button"
                className="primary"
                disabled={busy || !enrollName.trim()}
                onClick={() => createEnrollBundle('')}
              >
                Download .shinpanda-enroll
              </button>
              {usbDrives.map((d) => (
                <button
                  key={d.path}
                  type="button"
                  disabled={busy || !enrollName.trim()}
                  onClick={() => createEnrollBundle(d.path)}
                >
                  Save to USB ({d.name})
                </button>
              ))}
            </div>
          </details>
        )}
      </article>

      {/* Whiteboard Attach-Later (Head Table only) */}
      {ov.isMain && attachableWhiteboards.length > 0 && (
        <article className="session-card">
          <h3>Attach offline Quick bouts / Whiteboard session</h3>
          <p className="muted">
            Import completed bouts from a standalone session into this tournament with automatic
            duplicate protection.
          </p>
          <div className="columns">
            <label>
              Source session
              <select value={wbSourceID} onChange={(e) => setWbSourceID(e.target.value)}>
                <option value="">Choose session…</option>
                {attachableWhiteboards.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name} ({s.completed} completed)
                  </option>
                ))}
              </select>
            </label>
            <label>
              Destination division
              <input value={wbDivision} onChange={(e) => setWbDivision(e.target.value)} />
            </label>
          </div>
          <button
            type="button"
            className="primary"
            style={{ marginTop: '0.5rem' }}
            disabled={busy || !wbSourceID}
            onClick={() =>
              runAction(
                () =>
                  apiJSON(
                    '/api/sessions/' + encodeURIComponent(session.id) + '/sync/attach-whiteboard',
                    {
                      method: 'POST',
                      headers: { 'Content-Type': 'application/json' },
                      body: JSON.stringify({
                        requestID: newReqID('wb'),
                        sourceSessionID: wbSourceID,
                        divisionName: wbDivision.trim(),
                        operator: operatorName || '',
                      }),
                    },
                  ),
                (res) =>
                  `Attached ${res.adoptedBouts} bout(s) into "${res.divisionName}" (${res.skippedExisting} already imported).`,
              )
            }
          >
            Attach completed bouts
          </button>
        </article>
      )}

      {/* Main Review Inbox */}
      {((ov.reviewInboxDetails || []).length > 0 || (ov.reviewInbox || []).length > 0) && (
        <article className="session-card">
          <h3>
            Main Review Inbox (
            {(ov.reviewInboxDetails || ov.reviewInbox || []).length})
          </h3>
          <p className="muted">
            Signed reports received after a handoff cutoff, stale court assignment, or duplicate
            enrollment claim are preserved here and never silently dropped. Check the paper
            scoresheet before adopting any stranded result.
          </p>
          {adoptStaleNotice && (
            <p role="alert" style={{ marginTop: '0.5rem' }}>
              {adoptStaleNotice}
            </p>
          )}
          {(ov.reviewInboxDetails || ov.reviewInbox || []).map((item, i) => {
            const itemKey = item.eventID || `inbox-${i}`
            const isAdopting = Boolean(adoptSnap && adoptSnap.eventID === itemKey)
            return (
              <div
                key={itemKey}
                style={{
                  padding: '0.65rem 0',
                  borderTop: '1px solid var(--border, #ddd)',
                }}
              >
                <div className="row spread" style={{ gap: '0.5rem', flexWrap: 'wrap' }}>
                  <div>
                    {item.matchCode && (
                      <span className="code-badge">{item.matchCode}</span>
                    )}{' '}
                    <strong>
                      {item.red && item.white
                        ? `${item.red} vs ${item.white}`
                        : item.summary}
                    </strong>
                    {item.group && <small className="muted"> · {item.group}</small>}
                    {item.eventType && (
                      <small className="muted"> · {item.eventType}</small>
                    )}
                    <p className="muted" style={{ margin: '0.25rem 0 0' }}>
                      From <strong>{item.stationName || item.device}</strong>: {item.reason}
                    </p>
                    {item.supersededWarning && (
                      <p className="flag-notice" style={{ margin: '0.35rem 0 0' }}>
                        {item.supersededWarning}
                      </p>
                    )}
                  </div>
                  <div className="buttons">
                    {ov.isMain && item.match_id && onInspectBout && (
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => onInspectBout(item.match_id)}
                      >
                        Check paper &amp; review bout
                      </button>
                    )}
                    {ov.isMain &&
                      item.canAdopt &&
                      !item.alreadyAdopted &&
                      !isAdopting && (
                        <button
                          type="button"
                          className="primary"
                          disabled={busy}
                          onClick={() => {
                            setAdoptStaleNotice('')
                            setAdoptSnap({
                              eventID: itemKey,
                              currentResultID: item.currentResultID || '',
                              currentStatus: item.currentStatus || '',
                              currentInProgress: Boolean(item.currentInProgress),
                              strandedSummary: item.strandedSummary || item.summary || '',
                              proposedAdoption: item.proposedAdoption,
                              proposalJSON: JSON.stringify(item.proposedAdoption || null),
                            })
                            setAdoptNote('')
                            setAdoptPaperChecked(false)
                          }}
                        >
                          Adopt stranded result
                        </button>
                      )}
                    {item.alreadyAdopted && (
                      <span className="paper-ok-pill">✓ Adopted</span>
                    )}
                  </div>
                </div>

                {(item.strandedSummary || item.currentStatus) && (
                  <div
                    className="columns"
                    style={{ marginTop: '0.5rem', gap: '0.65rem' }}
                  >
                    {item.strandedSummary && (
                      <div className="notice-box" style={{ margin: 0 }}>
                        <small className="muted">Stranded report</small>
                        <div>
                          <strong>{item.strandedSummary}</strong>
                        </div>
                        {item.strandedMarks && (
                          <small className="muted">{item.strandedMarks}</small>
                        )}
                        {item.strandedOperator && (
                          <div>
                            <small className="muted">
                              Volunteer: {item.strandedOperator}
                            </small>
                          </div>
                        )}
                      </div>
                    )}
                    {item.currentStatus && (
                      <div className="notice-box" style={{ margin: 0 }}>
                        <small className="muted">Current official status</small>
                        <div>
                          <strong>{item.currentStatus}</strong>
                        </div>
                      </div>
                    )}
                  </div>
                )}

                {isAdopting && adoptSnap?.proposedAdoption && (
                  <div className="warn-box" style={{ marginTop: '0.6rem' }}>
                    {adoptSnap.currentInProgress && (
                      <p style={{ marginTop: 0 }}>
                        <strong>Warning:</strong> This bout is currently being fought on a court.
                        Adopting this result will end it and reject further marks from that court.
                      </p>
                    )}
                    <label>
                      Adoption note (optional)
                      <input
                        value={adoptNote}
                        onChange={(e) => setAdoptNote(e.target.value)}
                        placeholder="e.g. Verified against Court B paper scoresheet"
                      />
                    </label>
                    <label className="check" style={{ marginTop: '0.45rem' }}>
                      <input
                        type="checkbox"
                        checked={adoptPaperChecked}
                        onChange={(e) => setAdoptPaperChecked(e.target.checked)}
                      />
                      I checked the paper scoresheet and confirm adopting{' '}
                      <strong>{adoptSnap.strandedSummary}</strong>
                      {adoptSnap.currentResultID
                        ? ` (replacing ${adoptSnap.currentStatus})`
                        : ''}
                      .
                    </label>
                    <div className="buttons" style={{ marginTop: '0.55rem' }}>
                      <button
                        type="button"
                        className="primary"
                        disabled={busy || !adoptPaperChecked}
                        onClick={async () => {
                          const payload = {
                            requestID: newReqID('adopt'),
                            operator: operatorName || '',
                            adoption: {
                              ...adoptSnap.proposedAdoption,
                              note:
                                adoptNote.trim() ||
                                adoptSnap.proposedAdoption.note ||
                                '',
                            },
                            ...(adoptSnap.currentResultID
                              ? { supersedes: adoptSnap.currentResultID }
                              : {}),
                          }
                          setBusy(true)
                          setError('')
                          setNotice('')
                          try {
                            await apiJSON(
                              '/api/sessions/' +
                                encodeURIComponent(session.id) +
                                '/sync/adopt',
                              {
                                method: 'POST',
                                headers: { 'Content-Type': 'application/json' },
                                body: JSON.stringify(payload),
                              },
                            )
                            setAdoptSnap(null)
                            setAdoptPaperChecked(false)
                            setNotice(
                              `Adopted stranded result for ${item.matchCode || item.summary}.`,
                            )
                            await refresh()
                            if (onSessionRefresh) onSessionRefresh()
                          } catch (err) {
                            setError(err.message)
                          } finally {
                            setBusy(false)
                          }
                        }}
                      >
                        Confirm adoption
                      </button>
                      <button
                        type="button"
                        onClick={() => {
                          setAdoptSnap(null)
                          setAdoptPaperChecked(false)
                        }}
                      >
                        Cancel
                      </button>
                    </div>
                  </div>
                )}
              </div>
            )
          })}
        </article>
      )}
    </section>
  )
}
