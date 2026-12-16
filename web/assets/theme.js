;(() => {
  function resolveTheme() {
    try {
      const saved = localStorage.getItem('shinpanda.theme')
      if (saved === 'dark' || saved === 'light') return saved
      return window.matchMedia?.('(prefers-color-scheme: dark)').matches
        ? 'dark'
        : 'light'
    } catch {
      return 'light'
    }
  }
  function applyTheme(theme) {
    document.documentElement.dataset.theme = theme
    document.documentElement.style.colorScheme = theme
    document.querySelectorAll('[data-theme-toggle]').forEach((btn) => {
      const isDark = theme === 'dark'
      btn.setAttribute('aria-pressed', String(isDark))
      btn.setAttribute(
        'aria-label',
        isDark ? 'Switch to light view' : 'Switch to dark view',
      )
      btn.textContent = isDark ? '☀ Light' : '☾ Dark'
    })
  }
  applyTheme(resolveTheme())
  document.addEventListener('DOMContentLoaded', () => {
    applyTheme(document.documentElement.dataset.theme || resolveTheme())
    document.querySelectorAll('[data-theme-toggle]').forEach((btn) => {
      btn.addEventListener('click', () => {
        const next =
          document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark'
        try {
          localStorage.setItem('shinpanda.theme', next)
        } catch {}
        applyTheme(next)
      })
    })
  })
  window.addEventListener('storage', (e) => {
    if (
      e.key === 'shinpanda.theme' &&
      (e.newValue === 'dark' || e.newValue === 'light')
    ) {
      applyTheme(e.newValue)
    }
  })
})()
