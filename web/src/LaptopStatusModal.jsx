import React, { useEffect, useState } from 'react'

function formatBytes(n) {
  if (!Number.isFinite(n) || n <= 0) return ''
  if (n < 1024) return n + ' B'
  if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB'
  return (n / (1024 * 1024)).toFixed(1) + ' MB'
}

function formatBackupTime(iso) {
  const ts = Date.parse(iso)
  if (!Number.isFinite(ts)) return iso || ''
  return new Intl.DateTimeFormat(undefined, {
    dateStyle: 'medium',
    timeStyle: 'short',
  }).format(ts)
}

export default function LaptopStatusModal({
  open,
  onClose,
  activeSessionID = '',
  activeSessionName = '',
  onRestored,
}) {
  const [status, setStatus] = useState(null)
  const [backups, setBackups] = useState([])
  const [showAllBackups, setShowAllBackups] = useState(false)
  const [showPracticeBackups, setShowPracticeBackups] = useState(false)
  const [backupNotice, setBackupNotice] = useState('')
  const [confirmRestore, setConfirmRestore] = useState('')
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)

  async function loadBackups() {
    try {
      const res = await fetch('/api/backups')
      if (!res.ok) return
      const data = await res.json()
      setBackups(data.backups || [])
    } catch {}
  }

  useEffect(() => {
    if (!open) return
    setBackupNotice('')
    setConfirmRestore('')
    let active = true
    let timer
    async function load() {
      try {
        const res = await fetch('/api/status')
        if (!res.ok) throw new Error('Could not read laptop status.')
        const data = await res.json()
        if (!active) return
        setStatus(data)
        setError('')
        if (data.pending) timer = setTimeout(load, 1000)
      } catch (e) {
        if (active) setError(e.message)
      }
    }
    load()
    loadBackups()
    return () => {
      active = false
      clearTimeout(timer)
    }
  }, [open])

  useEffect(() => {
    if (!open) return
    function onKey(e) {
      if (e.key === 'Escape') {
        if (confirmRestore) setConfirmRestore('')
        else onClose()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose, confirmRestore])

  if (!open) return null

  async function update(payload) {
    setSaving(true)
    setError('')
    try {
      const res = await fetch('/api/status/settings', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      })
      const data = await res.json()
      if (!res.ok) throw new Error(data.error || 'Could not save setting.')
      setStatus(data)
    } catch (e) {
      setError(e.message)
    } finally {
      setSaving(false)
    }
  }

  async function backupNow() {
    if (!activeSessionID) return
    setSaving(true)
    setError('')
    setBackupNotice('')
    try {
      const res = await fetch(
        '/api/sessions/' + encodeURIComponent(activeSessionID) + '/backup',
        { method: 'POST' },
      )
      const data = await res.json()
      if (!res.ok) throw new Error(data.error || 'Could not save backup copy.')
      setBackupNotice(`Saved backup copy: ${data.filename}`)
      await loadBackups()
    } catch (e) {
      setError(e.message)
    } finally {
      setSaving(false)
    }
  }

  async function restoreFile(filename) {
    setSaving(true)
    setError('')
    setBackupNotice('')
    try {
      const res = await fetch('/api/backups/restore', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ filename }),
      })
      const data = await res.json()
      if (!res.ok) throw new Error(data.error || 'Could not restore backup.')
      setConfirmRestore('')
      setBackupNotice(
        `Restored "${data.name}" (${data.completed}/${data.total} bouts).`,
      )
      await loadBackups()
      if (onRestored) onRestored(data.id)
    } catch (e) {
      setError(e.message)
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="modal-backdrop" role="presentation" onClick={onClose}>
      <aside
        className="modal-panel"
        role="dialog"
        aria-modal="true"
        aria-label="Laptop settings and status"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="row spread">
          <h2>Laptop status &amp; backups</h2>
          <button type="button" onClick={onClose}>
            Close
          </button>
        </div>
        {error && <p role="alert">{error}</p>}
        {!status ? (
          <p>Loading laptop status…</p>
        ) : (
          <>
            <p className="muted">
              Shinpanda {status.version || 'dev'} · Data folder:{' '}
              <code>{status.dataDir}</code>
            </p>
            {status.warnings?.length > 0 && (
              <div role="status" className="warn-box">
                <strong>Advisories</strong>
                <ul>
                  {status.warnings.map((w) => (
                    <li key={w}>{w}</li>
                  ))}
                </ul>
              </div>
            )}

            <section className="status-card">
              <h3>Multi-court &amp; USB readiness</h3>
              <p className="muted">
                USB update pack self-test:{' '}
                <strong>
                  {status.pending
                    ? 'Running…'
                    : status.packVerified
                      ? 'Passed (.ktpack sign & verify OK)'
                      : 'Not yet verified'}
                </strong>
              </p>
              <p className="muted">
                Detected LAN IP(s):{' '}
                {status.lanIPs && status.lanIPs.length > 0 ? (
                  status.lanIPs.map((ip) => (
                    <code key={ip} style={{ marginRight: '0.5rem' }}>
                      {ip}
                    </code>
                  ))
                ) : (
                  <span>None detected (USB sync always works offline)</span>
                )}
              </p>
              <p className="muted">
                <small>
                  For multi-court LAN sync, connect all laptops to your own travel router set as a{' '}
                  <strong>Private network</strong> (Windows Firewall blocks inbound sync on Public
                  Wi-Fi). Single-laptop mode stays loopback-only.
                </small>
              </p>
            </section>

            <section className="status-card">
              <div className="row spread">
                <h3>Backups &amp; recovery</h3>
                {activeSessionID && (
                  <button
                    type="button"
                    className="primary"
                    disabled={saving}
                    onClick={backupNow}
                  >
                    Back up now
                  </button>
                )}
              </div>
              <p className="muted">
                {activeSessionID
                  ? `Shinpanda also saves an automatic recovery copy of "${activeSessionName || 'this session'}" after every confirmed result. Use Download copy to save a copy onto a USB stick — if this laptop is lost, copies stored only on it are lost too.`
                  : 'Open a session to save a manual backup copy, or download/restore an existing backup below.'}
              </p>
              {backupNotice && <p role="status">{backupNotice}</p>}
              {(() => {
                const practiceCount = backups.filter((b) => b.practice).length
                const visibleBackups = showPracticeBackups
                  ? backups
                  : backups.filter((b) => !b.practice)
                return (
                  <>
                    {practiceCount > 0 && (
                      <label className="check">
                        <input
                          type="checkbox"
                          checked={showPracticeBackups}
                          onChange={(e) =>
                            setShowPracticeBackups(e.target.checked)
                          }
                        />
                        <small>
                          Show Practice Mode backups ({practiceCount})
                        </small>
                      </label>
                    )}
                    {visibleBackups.length === 0 ? (
                      <p className="muted">
                        <small>No backup copies saved yet.</small>
                      </p>
                    ) : (
                      <>
                        <ul className="backup-list">
                          {(showAllBackups
                            ? visibleBackups
                            : visibleBackups.slice(0, 8)
                          ).map((b) => (
                            <li key={b.filename} className="row spread">
                              <div>
                                <strong>{b.sessionName || b.filename}</strong>{' '}
                                <small className="muted">
                                  {b.preRestore
                                    ? 'Before last restore'
                                    : b.auto
                                      ? 'Automatic copy'
                                      : 'Manual backup'}{' '}
                                  · {formatBackupTime(b.createdAt)} ·{' '}
                                  {formatBytes(b.sizeBytes)}
                                </small>
                                <br />
                                <small className="muted">
                                  <code>{b.filename}</code>
                                </small>
                              </div>
                              {confirmRestore === b.filename ? (
                                <div className="swap-confirm-card">
                                  <small>
                                    Replace “{b.sessionName || 'this session'}”
                                    with the copy from{' '}
                                    {formatBackupTime(b.createdAt)}? Results
                                    saved after that time will be removed from
                                    this session (a safety copy is saved first).
                                  </small>
                                  <div className="buttons">
                                    <button
                                      type="button"
                                      className="danger"
                                      disabled={saving}
                                      onClick={() => restoreFile(b.filename)}
                                    >
                                      Replace with this copy
                                    </button>
                                    <button
                                      type="button"
                                      onClick={() => setConfirmRestore('')}
                                    >
                                      Keep current
                                    </button>
                                  </div>
                                </div>
                              ) : (
                                <div className="buttons">
                                  <a
                                    className="btn-link"
                                    href={
                                      '/api/backups/' +
                                      encodeURIComponent(b.filename)
                                    }
                                    download={b.filename}
                                  >
                                    Download copy
                                  </a>
                                  <button
                                    type="button"
                                    disabled={saving}
                                    onClick={() => setConfirmRestore(b.filename)}
                                  >
                                    Restore
                                  </button>
                                </div>
                              )}
                            </li>
                          ))}
                        </ul>
                        {visibleBackups.length > 8 && (
                          <button
                            type="button"
                            className="ghost-btn"
                            onClick={() => setShowAllBackups((s) => !s)}
                          >
                            {showAllBackups
                              ? 'Show fewer'
                              : `Show all (${visibleBackups.length})`}
                          </button>
                        )}
                      </>
                    )}
                  </>
                )
              })()}
            </section>

            <section className="status-card">
              <h3>Startup check</h3>
              {status.pending ? (
                <p>
                  {status.slow
                    ? 'The check is taking longer than two seconds. You can continue working while it finishes.'
                    : 'Checking this laptop and saving a practice score…'}
                </p>
              ) : status.scanned ? (
                <>
                  {status.reopened && (
                    <p>
                      Rehearsal score and paper correction saved and verified
                      after reopening.
                    </p>
                  )}
                  <dl className="status-dl">
                    <div>
                      <dt>Available memory</dt>
                      <dd>{status.availableMemory}</dd>
                    </div>
                    <div>
                      <dt>Disk space available</dt>
                      <dd>{status.availableDisk}</dd>
                    </div>
                    <div>
                      <dt>Small write &amp; sync (median)</dt>
                      <dd>{status.writeSyncMedian}</dd>
                    </div>
                    {(status.scoreWrites || []).map((ms, i) => (
                      <div key={i}>
                        <dt>
                          {i === 0
                            ? 'Save a live point'
                            : 'Save a paper correction'}
                        </dt>
                        <dd>{ms}</dd>
                      </div>
                    ))}
                    {status.elapsed && (
                      <div>
                        <dt>Whole check</dt>
                        <dd>{status.elapsed}</dd>
                      </div>
                    )}
                  </dl>
                </>
              ) : (
                <p>The startup check was skipped for this launch.</p>
              )}
              {status.configError && (
                <div role="alert" className="warn-box">
                  <p>Could not read settings file: {status.configError}</p>
                  <button
                    type="button"
                    disabled={saving}
                    onClick={() => update({ action: 'reset' })}
                  >
                    Reset settings to defaults
                  </button>
                </div>
              )}
              <div className="buttons">
                <button
                  type="button"
                  disabled={saving}
                  onClick={() => update({ enabled: !status.enabled })}
                >
                  {status.enabled ? 'Disable on startup' : 'Enable on startup'}
                </button>
                <a href="/status" target="_blank" rel="noreferrer">
                  Open full page
                </a>
              </div>
              <p className="muted">
                <small>
                  Settings file: <code>{status.configPath}</code>
                </small>
              </p>
            </section>
          </>
        )}
      </aside>
    </div>
  )
}
