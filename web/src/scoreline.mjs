export const MARK_SYMBOLS = {
  men: ['M', 'メ'],
  kote: ['K', 'コ'],
  do: ['D', 'ド'],
  tsuki: ['T', 'ツ'],
  hansoku: ['△', '△'],
  penalty: ['H', '反'],
  encho: ['E', '延'],
}

export function markSymbol(type, notation = 'latin') {
  const pair = MARK_SYMBOLS[type]
  if (!pair) return type
  return pair[notation === 'kana' ? 1 : 0]
}

/**
 * Projects canonical bout marks into an AJKF/IKF per-side scoreline.
 *
 * circleRule:
 *   - 'match-first' | 'bout': circle only the opening ippon of the match (AJKF senko standard)
 *   - 'per-side' | 'side': circle each side's first effective ippon
 *
 * Torikeshi marks are excluded from active points and circling.
 * Paired hansoku (every 2 fouls on a side) award a penalty ippon ('penalty' -> H / 反)
 * to the opponent in chronological order.
 */
export function projectScoreline(marks = [], circleRule = 'match-first') {
  const scored = new Set()
  const penalties = { red: 0, white: 0 }
  const redPoints = []
  const whitePoints = []
  let enchoCount = 0
  let seenEncho = false
  const perSide = circleRule === 'side' || circleRule === 'per-side'

  function isFirst(side) {
    const first = perSide ? !scored.has(side) : scored.size === 0
    scored.add(side)
    return first
  }

  for (const m of marks || []) {
    if (!m) continue
    if (m.type === 'encho') {
      enchoCount++
      seenEncho = true
      continue
    }
    if (m.torikeshi) continue
    const side = m.side === 'white' ? 'white' : 'red'
    if (m.type === 'hansoku') {
      penalties[side]++
      if (penalties[side] % 2 === 0) {
        const opp = side === 'red' ? 'white' : 'red'
        const target = opp === 'red' ? redPoints : whitePoints
        target.push({
          type: 'penalty',
          first: isFirst(opp),
          encho: seenEncho,
          origin: m.origin || '',
        })
      }
      continue
    }
    const target = side === 'red' ? redPoints : whitePoints
    target.push({
      type: m.type,
      first: isFirst(side),
      encho: seenEncho,
      origin: m.origin || '',
    })
  }

  return {
    red: {
      points: redPoints,
      outstandingHansoku: penalties.red % 2 === 1,
      totalHansoku: penalties.red,
    },
    white: {
      points: whitePoints,
      outstandingHansoku: penalties.white % 2 === 1,
      totalHansoku: penalties.white,
    },
    enchoCount,
  }
}
