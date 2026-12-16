// Helpers for volunteer attribution, initials formatting, and mm:ss timer parsing.

export function formatInitials(name) {
  const trimmed = String(name || '').trim()
  if (!trimmed) return ''
  // Already short initials (e.g. "KB", "AB")
  if (trimmed.length <= 3 && !/\s/.test(trimmed)) return trimmed.toUpperCase()
  const parts = trimmed.split(/\s+/).filter(Boolean)
  if (parts.length >= 2) {
    const first = [...parts[0]][0] || ''
    const last = [...parts[parts.length - 1]][0] || ''
    return (first + last).toUpperCase()
  }
  return [...trimmed].slice(0, 2).join('').toUpperCase()
}

export function shouldRequireOperator(policy, isCorrectionOrOverride = false) {
  if (policy === 'all') return true
  if (policy === 'corrections') return Boolean(isCorrectionOrOverride)
  return false
}

export function formatClock(seconds) {
  const safe = Math.max(0, Math.floor(Number(seconds) || 0))
  const m = Math.floor(safe / 60)
  const s = safe % 60
  return `${m}:${String(s).padStart(2, '0')}`
}

// Parse "3:00", "2:30", or plain seconds ("180") into whole seconds (1..7200).
// Returns null if invalid.
export function parseDurationInput(raw) {
  const text = String(raw || '').trim()
  if (!text) return null
  if (/^\d+:\d{1,2}$/.test(text)) {
    const [mStr, sStr] = text.split(':')
    const mins = Number(mStr)
    const secs = Number(sStr)
    if (secs >= 60) return null
    const total = mins * 60 + secs
    return total >= 1 && total <= 7200 ? total : null
  }
  if (/^\d+$/.test(text)) {
    const total = Number(text)
    return total >= 1 && total <= 7200 ? total : null
  }
  return null
}
