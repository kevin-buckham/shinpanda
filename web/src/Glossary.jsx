import React, { useEffect, useState } from 'react'

const TERMS = [
  {
    category: 'Scoring strikes (Ippon)',
    term: 'Ippon (一本)',
    plain:
      'One valid point. Standard matches (sanbon-shobu) are best of three: the first competitor to score 2 ippon wins.',
  },
  {
    category: 'Scoring strikes (Ippon)',
    term: 'Men · M / メ',
    plain: 'Strike to the top of the head protector (men).',
  },
  {
    category: 'Scoring strikes (Ippon)',
    term: 'Kote · K / コ',
    plain: 'Strike to the wrist / forearm protector (kote).',
  },
  {
    category: 'Scoring strikes (Ippon)',
    term: 'Do · D / ド',
    plain: 'Strike to the torso / side of the chest protector (do).',
  },
  {
    category: 'Scoring strikes (Ippon)',
    term: 'Tsuki · T / ツ',
    plain: 'Thrust to the throat guard (tsuki-dare). Usually adult divisions only.',
  },
  {
    category: 'Penalties & cancellations',
    term: 'Hansoku · △ (反則)',
    plain:
      'A penalty foul (such as stepping out of bounds or dropping the shinai). Two hansoku on one competitor automatically award 1 ippon to the opponent.',
  },
  {
    category: 'Penalties & cancellations',
    term: 'Torikeshi (取り消し)',
    plain:
      'A point that was initially called and then cancelled by the referees. Shown struck-through on the scoresheet so the audit trail matches paper.',
  },
  {
    category: 'Decisions & overtime',
    term: 'Encho (延長)',
    plain:
      'Overtime period played when a bout ends tied and a winner is needed. The first ippon in encho wins immediately.',
  },
  {
    category: 'Decisions & overtime',
    term: 'Hantei (判定)',
    plain:
      'Referee decision by flag vote when a bout remains tied after regulation or limited encho.',
  },
  {
    category: 'Decisions & overtime',
    term: 'Hikiwake (引き分け)',
    plain:
      'Confirmed draw (typically in round-robin pools or team matches when time expires tied).',
  },
  {
    category: 'Decisions & overtime',
    term: 'Fusen (不戦勝 / 不戦敗)',
    plain:
      'Win by default / forfeit when the opponent does not appear for the bout.',
  },
  {
    category: 'Decisions & overtime',
    term: 'Kiken (棄権)',
    plain:
      'Withdrawal mid-bout due to injury or inability to continue. The cause determines whether the injured competitor loses or wins (if caused by an opponent foul).',
  },
  {
    category: 'Court & roles',
    term: 'Aka / Shiro tasuki',
    plain:
      'Red (aka) and White (shiro) ribbons tied on the competitors’ backs so referees and tables can distinguish the two sides.',
  },
  {
    category: 'Court & roles',
    term: 'Nafuda (名札)',
    plain:
      'The name and dojo cloth tag worn on the tare (hip protector). Displayed large on court screens.',
  },
  {
    category: 'Court & roles',
    term: 'Shushin / Shinpan / Shunin',
    plain:
      'Shushin is the chief referee on court; shinpan are the three referees; court shunin is the head official overseeing the court.',
  },
  {
    category: 'Court & roles',
    term: 'Taikai (大会)',
    plain: 'A kendo tournament or formal competition day.',
  },
  {
    category: 'Team positions',
    term: 'Senpo · Jiho · Chuken · Fukusho · Taisho',
    plain:
      'The five positions in a standard team match, from 1st (Senpo, vanguard) through 5th (Taisho, captain).',
  },
  {
    category: 'Team positions',
    term: 'Daihyosen (代表戦)',
    plain:
      'A single deciding representative bout played when a team match ends tied on both wins and total ippon.',
  },
]

export default function Glossary({ open, onClose }) {
  const [query, setQuery] = useState('')
  useEffect(() => {
    if (!open) return
    function onKey(e) {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])
  if (!open) return null
  const q = query.trim().toLowerCase()
  const filtered = q
    ? TERMS.filter(
        (t) =>
          t.term.toLowerCase().includes(q) ||
          t.plain.toLowerCase().includes(q) ||
          t.category.toLowerCase().includes(q),
      )
    : TERMS
  const categories = [...new Set(filtered.map((t) => t.category))]
  return (
    <div className="modal-backdrop" role="presentation" onClick={onClose}>
      <aside
        className="modal-panel"
        role="dialog"
        aria-modal="true"
        aria-label="Kendo and Shinpanda glossary"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="row spread">
          <h2>Kendo &amp; Desk Glossary</h2>
          <button type="button" onClick={onClose}>
            Close
          </button>
        </div>
        <p className="muted">
          Quick plain-language reference for new volunteers at the court table.
        </p>
        <label>
          Filter terms
          <input
            type="search"
            placeholder="Search e.g. hansoku, encho, men…"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            autoFocus
          />
        </label>
        {categories.length === 0 && <p>No matching terms.</p>}
        {categories.map((cat) => (
          <section key={cat} className="glossary-group">
            <h3>{cat}</h3>
            <dl className="glossary-list">
              {filtered
                .filter((t) => t.category === cat)
                .map((t) => (
                  <div key={t.term}>
                    <dt>{t.term}</dt>
                    <dd>{t.plain}</dd>
                  </div>
                ))}
            </dl>
          </section>
        ))}
      </aside>
    </div>
  )
}
