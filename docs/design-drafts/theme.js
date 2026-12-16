;(() => {
  const KEY = 'shinpanda.theme'
  function resolveTheme() {
    try {
      const saved = localStorage.getItem(KEY)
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
    // Wire existing toggle button or mount one at the top right of the page header.
    let btn = document.querySelector('[data-theme-toggle]')
    if (!btn) {
      const host =
        document.querySelector('header .top nav') ||
        document.querySelector('header .top') ||
        document.querySelector('.wb-mast .wb-wrap') ||
        document.querySelector('body > .top') ||
        document.querySelector('body > header')
      if (host) {
        btn = document.createElement('button')
        btn.type = 'button'
        btn.className = 'shinpanda-theme-toggle'
        btn.setAttribute('data-theme-toggle', '')
        host.appendChild(btn)
      }
    }
    if (btn) {
      btn.addEventListener('click', () => {
        const next =
          document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark'
        try {
          localStorage.setItem(KEY, next)
        } catch {}
        applyTheme(next)
      })
    }
    applyTheme(document.documentElement.dataset.theme || resolveTheme())
  })

  window.addEventListener('storage', (e) => {
    if (e.key === KEY && (e.newValue === 'dark' || e.newValue === 'light')) {
      applyTheme(e.newValue)
    }
  })
})()
