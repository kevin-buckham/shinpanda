import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { compactCompetitorName, formatBoutContext } from './bout-label.mjs'
import { formatClock } from './operator.mjs'
import { markSymbol, projectScoreline } from './scoreline.mjs'
import './display.css'

const PREF_KEY = 'shinpanda.display.prefs'
const CIRCLE_KEY = 'shinpanda.circleRule'
const BEARER_KEY = 'shinpanda.tv.bearer'
const VALID_LAYOUTS = ['score', 'call', 'hall', 'bracket', 'results']

function loadPrefs() {
  try {
    const raw = JSON.parse(localStorage.getItem(PREF_KEY) || '{}')
    return {
      layout: VALID_LAYOUTS.includes(raw.layout) ? raw.layout : 'score',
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
      <div
        className="tv-ledger unreported"
        aria-label="Result without detailed score"
      >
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

function AnnouncementBanner({ announcements }) {
  const [idx, setIdx] = useState(0)
  const count = announcements?.length || 0
  useEffect(() => {
    if (count <= 1) {
      setIdx(0)
      return
    }
    const id = setInterval(() => setIdx((i) => (i + 1) % count), 8000)
    return () => clearInterval(id)
  }, [count])
  if (!announcements || count === 0) return null
  const current = announcements[idx % count]
  return (
    <section className="tv-announcement-banner" role="status" aria-label="Tournament notice">
      <span className="tv-announcement-tag">
        Notice{count > 1 ? ` ${(idx % count) + 1}/${count}` : ''}
      </span>
      <span>
        {current.courtName ? `${current.courtName}: ${current.text}` : current.text}
      </span>
    </section>
  )
}

function CourtMoveBanner({ moves }) {
  if (!moves || moves.length === 0) return null
  return (
    <div className="tv-move-strip" role="status" aria-label="Recent court moves">
      {moves.map((m, idx) => (
        <span key={idx}>
          {m.matchCode ? `${m.matchCode} moved: ` : 'Bout moved: '}
          {m.fromCourt} → {m.toCourt}
        </span>
      ))}
    </div>
  )
}

function HallOverviewView({ courts, leftSide, feedOutage }) {
  const [page, setPage] = useState(0)
  const perPage = 6
  const totalPages = Math.max(1, Math.ceil((courts?.length || 0) / perPage))

  useEffect(() => {
    if (totalPages <= 1) {
      setPage(0)
      return
    }
    const id = setInterval(() => setPage((p) => (p + 1) % totalPages), 15000)
    return () => clearInterval(id)
  }, [totalPages])

  if (!courts || courts.length === 0) {
    return (
      <section className="tv-idle">
        <div className="tv-idle-inner">
          <span className="tv-idle-kicker">Hall overview</span>
          <p className="tv-idle-sub">No courts configured yet.</p>
        </div>
      </section>
    )
  }
  const slice = courts.slice(page * perPage, page * perPage + perPage)
  return (
    <section className="tv-hall-grid" aria-label="Hall overview">
      {slice.map((c) => {
        const stale = feedOutage || c.freshness === 'stale'
        const active = c.active
        const leftName = active
          ? compactCompetitorName(active[leftSide], active.group).name
          : ''
        const rightSide = leftSide === 'red' ? 'white' : 'red'
        const rightName = active
          ? compactCompetitorName(active[rightSide], active.group).name
          : ''
        return (
          <article
            key={c.courtID}
            className={'tv-hall-card' + (stale ? ' stale' : '')}
          >
            <div className="tv-hall-head">
              <h2>{c.court}</h2>
              {c.activeDivision && (
                <span className="tv-hall-div">{c.activeDivision}</span>
              )}
            </div>
            {stale ? (
              <p className="tv-hall-stale-note">
                Court updates delayed — check with {c.court} desk.
                {c.lastVerifiedMs > 0
                  ? ` Last update ${wallFmt.format(new Date(c.lastVerifiedMs))}.`
                  : ''}
              </p>
            ) : active ? (
              <div className="tv-hall-live">
                <span className="tv-status-badge report_now">
                  ON COURT{active.matchCode ? ` · ${active.matchCode}` : ''}
                </span>
                <div className="tv-hall-pair">
                  <span>
                    <span className={'tv-hall-dot ' + leftSide} aria-hidden="true" />
                    {leftName}
                  </span>
                  <span className="tv-hall-score">
                    {active.scoreKnown
                      ? `${active[leftSide + 'Points'] || 0}–${active[rightSide + 'Points'] || 0}`
                      : 'Live'}
                  </span>
                  <span style={{ textAlign: 'right' }}>
                    {rightName}
                    <span className={'tv-hall-dot ' + rightSide} aria-hidden="true" />
                  </span>
                </div>
              </div>
            ) : c.reportNow ? (
              <div className="tv-hall-live">
                <span className="tv-status-badge report_now">
                  REPORT NOW
                  {c.reportNow.matchCode ? ` · ${c.reportNow.matchCode}` : ''}
                </span>
                <div className="tv-hall-pair">
                  <span>
                    <span className={'tv-hall-dot ' + leftSide} aria-hidden="true" />
                    {compactCompetitorName(c.reportNow[leftSide], c.reportNow.group).name}
                  </span>
                  <span className="tv-hall-score">vs</span>
                  <span style={{ textAlign: 'right' }}>
                    {compactCompetitorName(c.reportNow[rightSide], c.reportNow.group).name}
                    <span className={'tv-hall-dot ' + rightSide} aria-hidden="true" />
                  </span>
                </div>
              </div>
            ) : (
              <p className="tv-deck-empty">Standby</p>
            )}
            {(() => {
              // When a court has a live bout, reportNow is the actual next pairing up;
              // when idle, reportNow is already shown above so onDeck is the following pairing.
              const nextPair = active ? c.reportNow : c.onDeck
              if (stale || !nextPair) return null
              return (
                <div className="tv-hall-next">
                  <span>
                    <strong>On deck{nextPair.matchCode ? ` (${nextPair.matchCode})` : ''}:</strong>{' '}
                    {compactCompetitorName(nextPair[leftSide], nextPair.group).name} vs{' '}
                    {compactCompetitorName(nextPair[rightSide], nextPair.group).name}
                  </span>
                </div>
              )
            })()}
            {c.recentMoves?.length > 0 && (
              <div className="tv-hall-next">
                {c.recentMoves.map((m, i) => (
                  <small key={i}>
                    Moved: {m.matchCode || 'Bout'} ({m.fromCourt} → {m.toCourt})
                  </small>
                ))}
              </div>
            )}
            <div className="tv-hall-foot">
              <span>{c.remainingCount} remaining</span>
              {totalPages > 1 && (
                <span>
                  Page {page + 1}/{totalPages}
                </span>
              )}
            </div>
          </article>
        )
      })}
    </section>
  )
}

function BracketPoolView({ divisions, selectedDivision, onSelectDivision, lockedDivision }) {
  const [cursor, setCursor] = useState({ divIdx: 0, subPage: 0 })
  const list = divisions || []

  const fixedName = lockedDivision || selectedDivision
  const activeDivIdx = fixedName
    ? Math.max(
        0,
        list.findIndex((d) => d.group === fixedName),
      )
    : list.length > 0
      ? cursor.divIdx % list.length
      : 0
  const current = list[activeDivIdx] || null

  // Separate pool standings pages and bracket match pages so every page fits
  // cleanly inside 1280x720 (even with notices/overscan) with zero scrolling.
  const POOL_ROWS_PER_PAGE = 7
  const ROUNDS_PER_PAGE = 3
  const MATCHES_PER_ROUND_PAGE = 4

  const { pages } = useMemo(() => {
    if (!current) return { pages: [] }
    const pools = current.pools || []
    const roundsMap = new Map()
    for (const m of current.matches || []) {
      const key = m.stage ? `${m.stage} · Round ${m.round}` : `Round ${m.round}`
      if (!roundsMap.has(key)) roundsMap.set(key, [])
      roundsMap.get(key).push(m)
    }
    const allRounds = Array.from(roundsMap.entries())
    const built = []

    // If a small division (<=4 pool rows and <=3 rounds with <=2 matches each)
    // fits comfortably on a single 720p screen, show both together on 1 page;
    // otherwise paginate standings and match rounds onto separate pages.
    const smallCombined =
      pools.length > 0 &&
      pools.length <= 4 &&
      allRounds.length > 0 &&
      allRounds.length <= 3 &&
      allRounds.every(([, ms]) => ms.length <= 2)

    if (smallCombined) {
      built.push({ pools, rounds: allRounds })
      return { pages: built }
    }

    for (let i = 0; i < pools.length; i += POOL_ROWS_PER_PAGE) {
      built.push({
        pools: pools.slice(i, i + POOL_ROWS_PER_PAGE),
        rounds: [],
      })
    }

    for (let r = 0; r < allRounds.length; r += ROUNDS_PER_PAGE) {
      const slice = allRounds.slice(r, r + ROUNDS_PER_PAGE)
      const maxLen = Math.max(...slice.map(([, ms]) => ms.length), 1)
      const verticalPages = Math.ceil(maxLen / MATCHES_PER_ROUND_PAGE)
      for (let v = 0; v < verticalPages; v++) {
        const start = v * MATCHES_PER_ROUND_PAGE
        const end = start + MATCHES_PER_ROUND_PAGE
        // Omit empty trailing columns so a 1-match Final never renders as "Final (2/3)".
        const cols = slice
          .map(([title, ms]) => {
            const chunk = ms.slice(start, end)
            if (chunk.length === 0) return null
            const colPages = Math.ceil(ms.length / MATCHES_PER_ROUND_PAGE)
            return [colPages > 1 ? `${title} (${v + 1}/${colPages})` : title, chunk]
          })
          .filter(Boolean)
        if (cols.length > 0) {
          built.push({ pools: [], rounds: cols })
        }
      }
    }

    if (built.length === 0) {
      built.push({ pools: [], rounds: [] })
    }
    return { pages: built }
  }, [current])

  const totalPages = Math.max(1, pages.length)

  useEffect(() => {
    setCursor((c) => (c.subPage === 0 ? c : { ...c, subPage: 0 }))
  }, [fixedName])

  // Pure single-state rotation: step through every sub-page of the current
  // division every 12s, then advance cleanly to the next division.
  useEffect(() => {
    const canCycleDiv = !selectedDivision && !lockedDivision && list.length > 1
    if (totalPages <= 1 && !canCycleDiv) return
    const ms = totalPages > 1 ? 12000 : 20000
    const id = setInterval(() => {
      setCursor((cur) => {
        if (cur.subPage + 1 < totalPages) {
          return { divIdx: cur.divIdx, subPage: cur.subPage + 1 }
        }
        return {
          divIdx: canCycleDiv ? (cur.divIdx + 1) % list.length : cur.divIdx,
          subPage: 0,
        }
      })
    }, ms)
    return () => clearInterval(id)
  }, [selectedDivision, lockedDivision, list.length, totalPages])

  if (list.length === 0 || !current) {
    return (
      <section className="tv-idle">
        <div className="tv-idle-inner">
          <span className="tv-idle-kicker">Brackets &amp; Pools</span>
          <p className="tv-idle-sub">No draws generated yet.</p>
        </div>
      </section>
    )
  }

  const pageNum = cursor.subPage % totalPages
  const activePage = pages[pageNum] || { pools: [], rounds: [] }

  return (
    <section className="tv-board-wrap" aria-label="Live bracket and pool standings">
      <div className="tv-board-head">
        <div style={{ display: 'flex', alignItems: 'center', gap: '0.65rem' }}>
          <h2>{current.group}</h2>
          {totalPages > 1 && (
            <span className="tv-status-badge on_deck">
              Page {pageNum + 1}/{totalPages}
            </span>
          )}
        </div>
        {!lockedDivision && list.length > 1 && (
          <label>
            Division{' '}
            <select
              value={selectedDivision}
              onChange={(e) => onSelectDivision(e.target.value)}
            >
              <option value="">Auto-cycle ({list.length})</option>
              {list.map((d) => (
                <option key={d.group} value={d.group}>
                  {d.group}
                </option>
              ))}
            </select>
          </label>
        )}
      </div>
      {activePage.pools.length > 0 && (
        <table className="tv-deck-table">
          <thead>
            <tr>
              <th>Pool</th>
              <th>#</th>
              <th>Competitor</th>
              <th>P</th>
              <th>W</th>
              <th>D</th>
              <th>L</th>
              <th>Pts</th>
              <th>Ippon</th>
            </tr>
          </thead>
          <tbody>
            {activePage.pools.map((r, idx) => (
              <tr key={idx} className={r.rank === 1 ? 'next-up' : ''}>
                <td>{r.pool}</td>
                <td>{r.rank}</td>
                <td>{compactCompetitorName(r.name, current.group).name}</td>
                <td>{r.played}</td>
                <td>{r.wins}</td>
                <td>{r.draws}</td>
                <td>{r.losses}</td>
                <td>{r.points}</td>
                <td>
                  {r.ipponFor}–{r.ipponAgainst}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {activePage.rounds.length > 0 && (
        <div className="tv-bracket-rounds">
          {activePage.rounds.map(([roundTitle, matches]) => (
            <div key={roundTitle} className="tv-bracket-col">
              <h3>{roundTitle}</h3>
              {matches.map((m) => (
                <article
                  key={m.id}
                  className={'tv-bracket-node' + (m.active ? ' active' : '')}
                >
                  <div className="tv-bracket-meta">
                    <span>{m.matchCode || m.label}</span>
                    <span>
                      {m.active
                        ? 'LIVE'
                        : m.done
                          ? 'Final'
                          : m.courtName || ''}
                    </span>
                  </div>
                  <div
                    className={
                      'tv-bracket-row' + (m.winner === 'red' ? ' winner' : '')
                    }
                  >
                    <span>
                      {compactCompetitorName(m.red, current.group).name || 'TBD'}
                    </span>
                    {m.done && m.scoreKnown && <span>{m.redPoints}</span>}
                  </div>
                  <div
                    className={
                      'tv-bracket-row' + (m.winner === 'white' ? ' winner' : '')
                    }
                  >
                    <span>
                      {compactCompetitorName(m.white, current.group).name ||
                        'TBD'}
                    </span>
                    {m.done && m.scoreKnown && <span>{m.whitePoints}</span>}
                  </div>
                </article>
              ))}
            </div>
          ))}
        </div>
      )}
    </section>
  )
}

function ResultsAwardsView({ awards }) {
  if (!awards || awards.length === 0) {
    return (
      <section className="tv-idle">
        <div className="tv-idle-inner">
          <span className="tv-idle-kicker">Results &amp; Awards</span>
          <p className="tv-idle-sub">No division results posted yet.</p>
        </div>
      </section>
    )
  }
  return (
    <section className="tv-awards-grid" aria-label="Results and awards">
      {awards.map((a) => (
        <article key={a.group} className="tv-award-card">
          <div className="tv-hall-head">
            <h2>{a.group}</h2>
            <span className="tv-status-badge on_deck">
              {a.status === 'confirmed'
                ? 'CONFIRMED'
                : a.status === 'needs_review'
                  ? 'UNDER REVIEW'
                  : 'IN PROGRESS'}
            </span>
          </div>
          <div className="tv-award-row">
            <span>1st Place</span>
            <strong>{a.first || 'Pending'}</strong>
          </div>
          <div className="tv-award-row">
            <span>2nd Place</span>
            <strong>{a.second || 'Pending'}</strong>
          </div>
          <div className="tv-award-row">
            <span>3rd Place</span>
            <strong>
              {a.third && a.third.length > 0 ? a.third.join(' / ') : 'Pending'}
            </strong>
          </div>
          {a.spiritRecipient && (
            <div className="tv-award-spirit">
              <strong>Spirit Award (Kantosho):</strong> {a.spiritRecipient}
            </div>
          )}
        </article>
      ))}
    </section>
  )
}

function DisplayPairingScreen({ code, error, onRefresh }) {
  return (
    <section className="tv-pair-screen" aria-label="Pair TV display">
      <img src="/referee.png" alt="" className="tv-privacy-crest" />
      <h1>Pair this TV with Head Table</h1>
      {code ? (
        <>
          <div className="tv-pair-code">{code}</div>
          <p>
            At the Head Table, open{' '}
            <strong>Floor Board → Displays &amp; Notices</strong> and enter code{' '}
            <strong>{code}</strong> to assign this screen.
          </p>
        </>
      ) : (
        <p>{error || 'Requesting pairing code from Head Table…'}</p>
      )}
      {error && (
        <button type="button" className="cal-done" onClick={onRefresh}>
          Request new code
        </button>
      )}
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
  // Remote TLS LAN display mode (when opened on opt-in LAN display server without /api/sessions).
  const [remoteMode, setRemoteMode] = useState(
    () => initialQuery.get('remote') === '1',
  )
  const [bearerToken, setBearerToken] = useState(() => {
    try {
      return sessionStorage.getItem(BEARER_KEY) || ''
    } catch {
      return ''
    }
  })
  const [pairCode, setPairCode] = useState('')
  const [pairStatus, setPairStatus] = useState('idle') // idle | pending | paired
  const [pairError, setPairError] = useState('')
  const [selectedDivision, setSelectedDivision] = useState('')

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
      layout: VALID_LAYOUTS.includes(qLayout) ? qLayout : saved.layout,
      style: qStyle === 'ajkf' || qStyle === 'modern' ? qStyle : saved.style,
      leftSide: qLeft === 'white' || qLeft === 'red' ? qLeft : saved.leftSide,
      safeMargin: saved.safeMargin,
    }
  })
  // Never persist public countdown clock across sessions (D38).
  const [showClock, setShowClock] = useState(
    () => initialQuery.get('clock') === '1',
  )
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
  const viewCourtIDRef = useRef('')
  if (view?.courtID) viewCourtIDRef.current = view.courtID
  const reqSeqRef = useRef(0)
  const lastScopeKeyRef = useRef('')
  const lastConfigRevRef = useRef(0)
  const lastDataRevRef = useRef(0)
  const inFlightRef = useRef(false)
  const pendingFetchRef = useRef(false)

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

  const updateCleared = useCallback((id) => {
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
  }, [])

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

  // 1-second monotonic freshness heartbeat + wall clock.
  useEffect(() => {
    const id = setInterval(() => {
      const t = Date.now()
      setNow(t)
      if (typeof performance !== 'undefined') setMonoNow(performance.now())
      setWallTime(wallFmt.format(new Date(t)))
    }, 1000)
    return () => clearInterval(id)
  }, [])

  const registerRemoteCode = useCallback(async () => {
    setPairError('')
    try {
      const res = await fetch('/api/display-pair/register', { method: 'POST' })
      if (!res.ok) throw new Error('Could not get pairing code.')
      const data = await res.json()
      setPairCode(data.code)
      setBearerToken(data.token)
      setPairStatus('pending')
      try {
        sessionStorage.setItem(BEARER_KEY, data.token)
      } catch {}
    } catch (e) {
      setPairError(e.message || 'Could not reach Head Table.')
    }
  }, [])

  // Detect whether we are running on local loopback app server vs opt-in TLS LAN Display server.
  const fetchList = useCallback(async () => {
    const res = await fetch('/api/sessions')
    const ct = (res.headers.get('content-type') || '').toLowerCase()
    if (res.status === 404 || !ct.includes('application/json')) {
      setRemoteMode(true)
      return []
    }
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

  // Apply server-assigned display config (for paired LAN TVs and mTLS display stations),
  // fencing both configRevision and data revision scoped strictly to (sessionID, displayID).
  const applyRemoteDetail = useCallback(
    (detail) => {
      const scopeKey =
        (detail?.sessionID || '') + '|' + (detail?.assigned?.displayID || '')
      if (scopeKey !== lastScopeKeyRef.current) {
        lastScopeKeyRef.current = scopeKey
        lastConfigRevRef.current = 0
        lastDataRevRef.current = 0
      }
      const cfgRev = detail?.assigned?.configRevision || 0
      if (cfgRev > 0 && cfgRev < lastConfigRevRef.current) {
        return // Fence delayed responses from before reassignment or Privacy mode!
      }
      const dataRev = detail?.revision || 0
      if (
        cfgRev === lastConfigRevRef.current &&
        dataRev > 0 &&
        dataRev < lastDataRevRef.current
      ) {
        return // Fence regressing data snapshots within the same assignment!
      }
      if (cfgRev > lastConfigRevRef.current) {
        lastConfigRevRef.current = cfgRev
      }
      if (dataRev > lastDataRevRef.current) {
        lastDataRevRef.current = dataRev
      }
      setView(detail)
      setLastOkAt(Date.now())
      if (typeof performance !== 'undefined') {
        const m = performance.now()
        setLastOkMono(m)
        setMonoNow(m)
      }
      setFetchError('')
      if (detail.circleRule) setCircleRule(detail.circleRule)
      if (detail.formal) setShowClock(false)
      if (detail.assigned?.config) {
        const c = detail.assigned.config
        setPrefs((p) => ({
          ...p,
          layout: VALID_LAYOUTS.includes(c.layout) ? c.layout : p.layout,
          style: c.style === 'ajkf' ? 'ajkf' : 'modern',
          leftSide: c.leftSide === 'white' ? 'white' : 'red',
        }))
        setScreenMode(
          detail.privacy || c.screenMode === 'privacy'
            ? 'privacy'
            : c.screenMode === 'calibration'
              ? 'calibration'
              : 'live',
        )
      } else if (detail.privacy) {
        setScreenMode('privacy')
      }
    },
    [setScreenMode],
  )

  const fetchDisplay = useCallback(
    async (id) => {
      if (!remoteMode && !id) return
      if (remoteMode && (!bearerToken || pairStatus !== 'paired')) return
      if (inFlightRef.current) {
        pendingFetchRef.current = true
        return
      }
      inFlightRef.current = true
      pendingFetchRef.current = false
      const seq = ++reqSeqRef.current
      const ctrl = new AbortController()
      const timer = setTimeout(() => ctrl.abort(), 8000)
      try {
        let res
        if (remoteMode) {
          res = await fetch('/api/display-feed', {
            headers: { Authorization: 'Bearer ' + bearerToken },
            signal: ctrl.signal,
          })
          if (res.status === 401) {
            // Revoked or unpaired by Head Table — wipe state & reset revision fences cleanly!
            try {
              sessionStorage.removeItem(BEARER_KEY)
            } catch {}
            lastScopeKeyRef.current = ''
            lastConfigRevRef.current = 0
            lastDataRevRef.current = 0
            setBearerToken('')
            setPairStatus('idle')
            setPairCode('')
            setView(null)
            return
          }
        } else {
          const qs = new URLSearchParams()
          if (requestedCourt) qs.set('court', requestedCourt)
          // Apply per-court desk focus ONLY to court layouts (score / call),
          // never to Brackets & Pools or Hall Overview TVs.
          const isCourtView =
            layoutRef.current === 'score' || layoutRef.current === 'call'
          if (isCourtView) {
            let courtFocusDiv = initialQuery.get('division') || ''
            if (!courtFocusDiv) {
              try {
                const effectiveCID = requestedCourt || viewCourtIDRef.current || ''
                if (effectiveCID) {
                  courtFocusDiv =
                    localStorage.getItem(
                      `shinpanda.courtFocus.${id}.${effectiveCID}`,
                    ) || ''
                }
              } catch {}
            }
            if (courtFocusDiv) qs.set('division', courtFocusDiv)
          }
          const suffix = qs.toString() ? '?' + qs.toString() : ''
          res = await fetch('/api/display/' + encodeURIComponent(id) + suffix, {
            signal: ctrl.signal,
          })
        }
        if (!res.ok) throw new Error('Display feed unavailable.')
        const detail = await res.json()
        if (seq !== reqSeqRef.current) return
        if (!remoteMode && id !== sessionIDRef.current) return
        applyRemoteDetail(detail)
      } catch (e) {
        if (seq === reqSeqRef.current) {
          setFetchError(
            e?.name === 'AbortError' ? 'Display request timed out.' : e.message,
          )
        }
      } finally {
        clearTimeout(timer)
        inFlightRef.current = false
        if (pendingFetchRef.current) {
          pendingFetchRef.current = false
          fetchDisplay(sessionIDRef.current)
        }
      }
    },
    [remoteMode, bearerToken, pairStatus, requestedCourt, applyRemoteDetail],
  )

  useEffect(() => {
    if (!remoteMode && !initialQuery.get('session')) {
      fetchList().catch((e) => setFetchError(e.message))
    }
  }, [remoteMode, fetchList, initialQuery])

  // Remote mode pairing lifecycle (strictly Bearer header, never URL tokens).
  useEffect(() => {
    if (!remoteMode) return
    let active = true
    async function poll() {
      if (!bearerToken) {
        await registerRemoteCode()
        return
      }
      try {
        const res = await fetch('/api/display-pair/poll', {
          method: 'POST',
          headers: { Authorization: 'Bearer ' + bearerToken },
        })
        if (!res.ok) return
        const data = await res.json()
        if (!active) return
        if (data.status === 'paired') {
          setPairStatus('paired')
          setPairCode('')
          setControlsHidden(true)
        } else if (data.status === 'pending') {
          setPairStatus('pending')
          if (data.code) setPairCode(data.code)
        } else {
          try {
            sessionStorage.removeItem(BEARER_KEY)
          } catch {}
          setBearerToken('')
          setPairStatus('idle')
        }
      } catch {}
    }
    poll()
    if (pairStatus === 'paired') return () => { active = false }
    const id = setInterval(poll, 2000)
    return () => {
      active = false
      clearInterval(id)
    }
  }, [remoteMode, bearerToken, pairStatus, registerRemoteCode])

  useEffect(() => {
    if (!remoteMode && !sessionID) return
    if (remoteMode && pairStatus !== 'paired') return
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
  }, [remoteMode, pairStatus, sessionID, fetchDisplay])

  const active = view?.active || null
  const activeID = active?.id || ''
  const lastCompleted = view?.lastCompleted || null
  const lastCompletedIDRef = useRef('')
  lastCompletedIDRef.current = lastCompleted?.id || ''

  useEffect(() => {
    setClockState(readLiveDeskClock(activeID))
  }, [activeID, active?.encho])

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
    if (remoteMode) return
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
        } else if (msg.type === 'court-focus') {
          if (
            (!msg.sessionID || msg.sessionID === sessionIDRef.current) &&
            (!requestedCourt || !msg.courtID || msg.courtID === requestedCourt)
          ) {
            fetchDisplay(msg.sessionID || sessionIDRef.current)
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
          // Scope court desk controls to matching court TVs (don't hijack open Hall/Bracket/Results windows
          // unless the desk explicitly switched layout on its own popup).
          const isCourtTV =
            layoutRef.current === 'score' || layoutRef.current === 'call'
          if (
            msg.targetCourtID &&
            requestedCourt &&
            msg.targetCourtID !== requestedCourt
          ) {
            return
          }
          if (
            !isCourtTV &&
            initialQuery.get('layout') &&
            msg.command !== 'layout'
          ) {
            return
          }
          if (msg.command === 'layout') {
            const nextLayout = VALID_LAYOUTS.includes(msg.value)
              ? msg.value
              : 'score'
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
  }, [remoteMode, activeID, fetchDisplay, updateCleared, sendAck, setScreenMode])

  useEffect(() => {
    if (remoteMode) return
    let ch
    try {
      ch = new BroadcastChannel('shinpanda.live')
      sendAck(ch)
    } catch {}
    return () => ch?.close()
  }, [remoteMode, screenMode, prefs.layout, controlsHidden, sessionID, view?.court, sendAck])

  const canShowClock = Boolean(showClock && !view?.formal && clockState && !remoteMode)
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

  useEffect(() => {
    const wasFsRef = { current: Boolean(document.fullscreenElement) }
    function onFsChange() {
      const isNowFs = Boolean(document.fullscreenElement)
      if (wasFsRef.current && !isNowFs) {
        setControlsHidden(false)
        setFsNotice('Fullscreen ended — click Fullscreen or press F.')
      } else if (isNowFs) {
        setFsNotice('')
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
  }, [toggleFullscreen, screenMode, setScreenMode])

  if (remoteMode && pairStatus !== 'paired') {
    return (
      <div className="tv-root style-modern">
        <DisplayPairingScreen
          code={pairCode}
          error={pairError}
          onRefresh={registerRemoteCode}
        />
      </div>
    )
  }

  const notation = view?.markNotation || 'latin'
  const isCleared = Boolean(lastCompleted && lastCompleted.id === clearedBoutID)
  const displayBout = active || (!isCleared ? lastCompleted : null)
  const showingFinal = Boolean(!active && displayBout)
  const reportingOrder = view?.reportingOrder || []
  const courtStale = view?.courtFreshness === 'stale'
  const reportNowRow =
    !courtStale
      ? reportingOrder.find((r) => r.state === 'report_now') || null
      : null
  const visibleOrder = courtStale
    ? []
    : prefs.layout === 'call'
      ? reportingOrder.slice(0, 4)
      : displayBout
        ? reportingOrder.filter((r) => r.state !== 'awaiting').slice(0, 2)
        : reportingOrder
            .filter((r) => !reportNowRow || r.id !== reportNowRow.id)
            .slice(0, 3)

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
  const isCourtLayout = prefs.layout === 'score' || prefs.layout === 'call'
  const showDeck =
    isCourtLayout &&
    !feedOutage &&
    !courtStale &&
    (prefs.layout === 'call' || visibleOrder.length > 0)

  const metaHeading =
    prefs.layout === 'hall'
      ? 'Hall Overview' + (view?.assigned?.name && view?.sessionName ? ' · ' + view.sessionName : '')
      : prefs.layout === 'bracket'
        ? 'Brackets & Pools' + (view?.assigned?.name && view?.sessionName ? ' · ' + view.sessionName : '')
        : prefs.layout === 'results'
          ? 'Results & Awards' + (view?.assigned?.name && view?.sessionName ? ' · ' + view.sessionName : '')
          : displayBout
            ? formatBoutContext(displayBout) || view?.sessionName || 'Shinpanda'
            : view?.sessionName || 'Shinpanda'

  const managedByHead = Boolean(remoteMode || view?.assigned)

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
              {feedOutage || courtStale
                ? 'CHECK WITH COURT DESK'
                : reportNowRow
                  ? `REPORT NOW · ${view?.court || 'Court A'}${callContext ? ' · ' + callContext : ''}`
                  : 'Standby'}
            </span>
            {!feedOutage && !courtStale && reportNowRow ? (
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
                {feedOutage || courtStale
                  ? 'Court updates paused — confirm next pairing at the court desk.'
                  : 'Waiting for next bout to be called…'}
              </p>
            )}
          </div>
        </section>
      )
    }

    if (prefs.style === 'ajkf') {
      const leftInfo = compactCompetitorName(
        displayBout[leftSide],
        displayBout.group,
      )
      const rightInfo = compactCompetitorName(
        displayBout[rightSide],
        displayBout.group,
      )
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
          const info = compactCompetitorName(
            displayBout[side],
            displayBout.group,
          )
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
          {!remoteMode && (
            <a
              href={
                sessionID ? `/#session=${encodeURIComponent(sessionID)}` : '/'
              }
            >
              ‹ Table desk
            </a>
          )}
          {!managedByHead && sessions.length > 0 && (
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
          {!managedByHead && (
            <label>
              Layout
              <select
                value={prefs.layout}
                onChange={(e) => {
                  if (screenMode !== 'privacy') setScreenMode('live')
                  setPrefs((p) => ({ ...p, layout: e.target.value }))
                }}
              >
                <option value="score">Court · Big score</option>
                <option value="call">Court · Big call list</option>
                <option value="hall">Hall overview</option>
                <option value="bracket">Brackets &amp; Pools</option>
                <option value="results">Results &amp; Awards</option>
              </select>
            </label>
          )}
          {!managedByHead && (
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
          )}
          {!managedByHead && isCourtLayout && (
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
          )}
          {!managedByHead && isCourtLayout && !view?.formal && (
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
          {!managedByHead && (
            <>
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
              {isCourtLayout && !active && lastCompleted && (
                <button
                  type="button"
                  onClick={() =>
                    updateCleared(isCleared ? '' : lastCompleted.id)
                  }
                >
                  {isCleared ? 'Show last result' : 'Clear result'}
                </button>
              )}
            </>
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
      ) : screenMode === 'privacy' || view?.privacy ? (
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
          {view?.courtNotFound && isCourtLayout && (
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
          ) : isCourtLayout && courtStale ? (
            <div className="tv-error" role="alert">
              <strong>CHECK WITH COURT DESK</strong> — {view?.court || 'Court'}{' '}
              updates are delayed
              {view?.courtLastSeenMs > 0
                ? ` · Last court sync ${wallFmt.format(new Date(view.courtLastSeenMs))}`
                : ''}. Reporting calls paused.
            </div>
          ) : (
            (feedDelayed ||
              fetchError ||
              (isCourtLayout && view?.courtFreshness === 'delayed')) && (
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

          <AnnouncementBanner announcements={view?.announcements} />

          <div className="tv-mast">
            <div className="tv-court-id">
              <img src="/referee.png" alt="" className="tv-crest" />
              <span>
                {isCourtLayout
                  ? view?.court || 'Court A'
                  : view?.assigned?.name || view?.sessionName || 'Shinpanda'}
              </span>
            </div>
            <div className="tv-meta">{metaHeading}</div>
            <div className="tv-clocks">
              {isCourtLayout && active && canShowClock && remaining !== null ? (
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
              ) : isCourtLayout && active && period > 0 ? (
                <div className="tv-encho-banner" role="status">
                  <span>ENCHO{period > 1 ? ` ${period}` : ''}</span>
                </div>
              ) : isCourtLayout && showingFinal ? (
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

          {isCourtLayout && <CourtMoveBanner moves={view?.recentMoves} />}

          {prefs.layout === 'hall' ? (
            <HallOverviewView
              courts={view?.hallCourts}
              leftSide={leftSide}
              feedOutage={feedOutage}
            />
          ) : prefs.layout === 'bracket' ? (
            <BracketPoolView
              divisions={view?.divisions}
              selectedDivision={selectedDivision}
              onSelectDivision={setSelectedDivision}
              lockedDivision={view?.assigned?.config?.division || ''}
            />
          ) : prefs.layout === 'results' ? (
            <ResultsAwardsView awards={view?.awards} />
          ) : (
            <div className={'tv-content' + (!showDeck ? ' single-stage' : '')}>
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
          )}
        </main>
      )}
    </div>
  )
}

createRoot(document.getElementById('root')).render(<DisplayApp />)
