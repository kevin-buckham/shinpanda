// Shared plain-language bout and competitor label helpers for Desk, TV, and Reporting Order.

/**
 * Formats a bout's context line without duplicating identical group/stage names,
 * while always preserving distinct stages such as "Consolation" or "Championship".
 */
export function formatBoutContext(
  { matchCode = '', group = '', stage = '', label = '' } = {},
  { includeCode = true, includeGroup = true } = {},
) {
  const parts = []
  if (includeCode && matchCode) parts.push(matchCode)
  if (includeGroup && group) parts.push(group)
  if (stage && stage !== group) parts.push(stage)
  if (label && label !== stage && label !== group) parts.push(label)
  return parts.join(' · ')
}

/**
 * Shortens duplicate-name disambiguators like "Sam Lee · Juniors · UVIC · #1"
 * for tight displays (TV cards, court rows) while keeping any dojo and #N tag.
 */
export function compactCompetitorName(raw = '', group = '') {
  if (!raw || !raw.includes(' · ')) {
    return { name: raw || '', detail: '' }
  }
  const parts = raw.split(' · ').map((s) => s.trim()).filter(Boolean)
  if (parts.length <= 1) return { name: raw, detail: '' }
  const base = parts[0]
  const rest = parts.slice(1).filter((p) => p !== group)
  const numTag = rest.find((p) => /^#\d+$/.test(p))
  const others = rest.filter((p) => p !== numTag)
  const name = numTag ? `${base} (${numTag})` : base
  return { name, detail: others.join(' · ') }
}
