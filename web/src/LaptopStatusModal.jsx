import React, { useEffect, useState } from 'react'

export default function LaptopStatusModal({ open, onClose }) {
  const [status, setStatus] = useState(null)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (!open) return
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
    return () => {
      active = false
      clearTimeout(timer)
    }
  }, [open])

  useEffect(() => {
    if (!open) return
    function onKey(e) {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])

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
          <h2>Laptop status</h2>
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
            </section>
            <section className="status-card">
              <h3>Startup check</h3>
              {status.configError && (
                <div role="alert" className="warn-box">
                  <p>
                    Could not read settings file: {status.configError}
                  </p>
                  <button
                    type="button"
                    disabled={saving}
                    onClick={() => update({ action: 'reset' })}
                  >
                    Reset settings to defaults
                  </button>
                </div>
              )}
              <p className="muted">
                Runs a quick memory, disk, and test-write check on launch.
              </p>
              <div className="buttons">
                <button
                  type="button"
                  className="primary"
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
