(function () {
  var html = document.documentElement
  var mql = window.matchMedia('(prefers-color-scheme: dark)')
  function applyMode(mode) {
    if (mode !== 'light' && mode !== 'dark' && mode !== 'system') mode = 'system'
    var dark = mode === 'dark' || (mode === 'system' && mql.matches)
    html.dataset.mode = mode
    html.dataset.theme = dark ? 'dark' : 'light'
    try { localStorage.setItem('brus-ui-theme', mode) } catch (e) {}
    document.querySelectorAll('[data-theme-mode]').forEach(function (b) {
      b.classList.toggle('active', b.getAttribute('data-theme-mode') === mode)
    })
  }
  function togglePageTheme() {
    var next = html.dataset.theme === 'dark' ? 'light' : 'dark'
    try { localStorage.setItem('brus-ui-theme', next) } catch (_) {}
    applyMode(next)
  }

  function rootRel() { return html.getAttribute('data-root') || '' }
  function catalog() { return window.__brusCatalog || null }

  function pumpFrameSwitch() {
    var frame = document.querySelector('iframe.demo-iframe')
    if (!frame || !frame.dataset.wantSlug) return
    try {
      var w = frame.contentWindow
      if (!w || typeof w.__brusSwitchDemo !== 'function' || !w.__brusReady) return
      var want = frame.dataset.wantSlug
      if (w.__brusDemo === want) {
        delete frame.dataset.wantSlug
        return
      }
      w.__brusSwitchDemo(want)
    } catch (_) {}
  }
  setInterval(pumpFrameSwitch, 30)

  function switchDemo(slug, push) {
    var c = catalog()
    var e = c && c[slug]
    if (!e || document.body.dataset.page !== 'component') return
    document.title = e.name + ' — Brus UI Components'
    document.body.dataset.slug = slug

    var topLabel = document.querySelector('.topbar-left strong')
    if (topLabel) topLabel.textContent = e.name
    var crumbs = document.querySelectorAll('.breadcrumb span')
    if (crumbs[1]) crumbs[1].textContent = e.category
    var crumbStrong = document.querySelector('.breadcrumb strong')
    if (crumbStrong) crumbStrong.textContent = e.name

    var h1 = document.querySelector('main.content > h1')
    if (h1) h1.textContent = e.name
    var lead = document.querySelector('main.content > .lead')
    if (lead) lead.textContent = e.summary

    var frame = document.querySelector('iframe.demo-iframe')
    if (frame) {
      frame.style.height = e.height + 'px'
      frame.title = 'Live ' + e.name + ' demo'
      frame.dataset.wantSlug = slug
    }
    var isolated = document.querySelector('.preview-links a[target="_blank"]')
    if (isolated) isolated.href = rootRel() + 'mygo/?demo=' + slug

    var code = document.getElementById('usageCode')
    if (code) code.textContent = e.code
    var apiBox = document.querySelector('.api-section')
    if (apiBox) apiBox.innerHTML = e.apiHTML
    var pagerBox = document.querySelector('.pager-section')
    if (pagerBox) pagerBox.innerHTML = e.pagerHTML

    document.querySelectorAll('[data-nav-slug]').forEach(function (a) {
      a.classList.toggle('active', a.getAttribute('data-nav-slug') === slug)
    })
    var sb = document.querySelector('.sidebar')
    if (sb) sb.classList.remove('open')

    pumpFrameSwitch()
    window.scrollTo(0, 0)
    if (push) {
      var url = new URL(rootRel() + slug + '/', location.href).href
      history.pushState({ slug: slug }, '', url)
    }
  }

  document.addEventListener('click', function (e) {
    var themeToggle = e.target.closest('[data-toggle-page-theme]')
    if (themeToggle) {
      e.preventDefault()
      togglePageTheme()
      return
    }
    var copyBtn = e.target.closest('[data-copy]')
    if (copyBtn) {
      var el = document.getElementById(copyBtn.getAttribute('data-copy'))
      if (!el) return
      var text = el.innerText
      var done = function () {
        var old = copyBtn.textContent
        copyBtn.textContent = 'Copied!'
        setTimeout(function () { copyBtn.textContent = old }, 1500)
      }
      if (navigator.clipboard && navigator.clipboard.writeText) navigator.clipboard.writeText(text).then(done, done)
      else done()
      return
    }
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    var a = e.target.closest('a[href]')
    if (!a || a.target === '_blank') return
    var c = catalog()
    if (!c || document.body.dataset.page !== 'component') return
    var slug = a.getAttribute('data-nav-slug') || a.getAttribute('data-pager-slug')
    if (!slug) {
      try {
        var u = new URL(a.href, location.href)
        if (u.origin !== location.origin || !/\/$/.test(u.pathname)) return
        var seg = decodeURIComponent(u.pathname.replace(/\/$/, '').split('/').pop())
        if (c[seg]) slug = seg
      } catch (_) {}
    }
    if (slug && c[slug]) {
      e.preventDefault()
      switchDemo(slug, true)
    }
  })

  window.addEventListener('popstate', function () {
    var c = catalog()
    if (!c || document.body.dataset.page !== 'component') return
    var seg = decodeURIComponent(location.pathname.replace(/\/$/, '').split('/').pop())
    if (seg && c[seg]) switchDemo(seg, false)
  })

  window.addEventListener('DOMContentLoaded', function () {
    var initial = 'system'
    try { initial = localStorage.getItem('brus-ui-theme') || 'system' } catch (e) {}
    applyMode(initial)
    document.querySelectorAll('[data-theme-mode]').forEach(function (b) {
      b.addEventListener('click', function () { applyMode(b.getAttribute('data-theme-mode')) })
    })
    var input = document.querySelector('[data-nav-search]')
    if (input) {
      input.addEventListener('input', function () {
        var q = input.value.trim().toLowerCase()
        document.querySelectorAll('[data-nav-item]').forEach(function (el) {
          el.style.display = !q || el.textContent.toLowerCase().indexOf(q) >= 0 ? '' : 'none'
        })
        document.querySelectorAll('[data-nav-group]').forEach(function (g) {
          var visible = g.querySelectorAll('[data-nav-item]:not([style*="none"])').length
          g.style.display = visible ? '' : 'none'
        })
      })
      document.addEventListener('keydown', function (e) {
        if (e.key === '/' && document.activeElement !== input && !/INPUT|TEXTAREA/.test(document.activeElement.tagName)) {
          e.preventDefault()
          input.focus()
        }
      })
    }
    var menuBtn = document.querySelector('[data-mobile-menu]')
    if (menuBtn) menuBtn.addEventListener('click', function () {
      var sb = document.querySelector('.sidebar')
      if (sb) sb.classList.toggle('open')
    })
  })
  mql.addEventListener('change', function () {
    if (html.dataset.mode === 'system') applyMode('system')
  })
})()
