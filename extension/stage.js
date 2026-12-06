(() => {
  for (const old of document.querySelectorAll('[data-lirik-stage]')) old.remove()
  const { lineAt } = globalThis.lirikLines
  const LEAD = 250
  const HOLD = 3500
  const GAP = 6000
  const PREVIEW = 3000
  const music = location.hostname.startsWith('music.')
  const lyricsTab = '#tab-renderer[page-type="MUSIC_PAGE_TYPE_TRACK_LYRICS"]'
  let styled = false
  const bars = '<svg viewBox="0 0 512 512" aria-hidden="true"><defs><linearGradient id="wg" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#ff8a4c"/><stop offset="1" stop-color="#d6336c"/></linearGradient></defs><rect width="512" height="512" rx="112" fill="url(#wg)"/><g stroke="#fff8f2" stroke-width="52" stroke-linecap="round"><path d="M136 228v56M212 156v200M300 196v120M376 140v232"/></g></svg>'
  const icon = d => `<svg viewBox="0 0 24 24" aria-hidden="true">${d}</svg>`
  const chevron = icon('<path d="M6 9l6 6 6-6" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/>')
  const flagIcon = icon('<path d="M5 21V4h11l-2 4 2 4H5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>')
  const PROBLEMS = { missing: 'Missing', words: 'Wrong words', timing: 'Out of sync', other: 'Something else' }
  const translateIcon = icon('<path d="M4 5h9M8.5 3v2M6 5c.6 3.2 2.8 5.8 6 7.5M11 5c-.6 3.4-3.2 6.4-7 8M12.5 21l4-10 4 10M14 17.5h5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>')
  const READINGS = { off: 'Off', respell: 'Simple', ipa: 'IPA' }
  const captionIcon = icon('<rect x="3" y="5" width="18" height="14" rx="3" fill="none" stroke="currentColor" stroke-width="1.8"/><path d="M7 13h4M13 13h4M7 16h7" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/>')

  let view = null
  let alive = true
  let folded = false
  let lyricsKey = ''
  let active = -2
  let gap = false
  let holdUntil = 0
  let tween = 0
  let overlayKey = ''
  let introCount = ''
  let toastTimer = 0

  const run = Math.random().toString(36).slice(2, 10)
  const mine = () => document.querySelectorAll(`[data-lirik-run="${run}"]`)
  const guard = document.createElement('style')
  guard.dataset.lirikStage = 'guard'
  guard.dataset.lirikRun = run
  guard.textContent = `[data-lirik-stage]:not([data-lirik-run="${run}"]) { display: none !important; }`
  document.head.append(guard)

  function die() {
    alive = false
    for (const el of mine()) el.remove()
    document.documentElement.removeAttribute('data-lirik-lyrics')
  }
  const ask = msg => {
    try {
      return chrome.runtime.sendMessage(msg).catch(() => null)
    } catch {
      die()
      return Promise.resolve(null)
    }
  }
  const seek = ms => window.postMessage({ lirikYouTubeCommand: { op: 'seek', positionMs: Math.max(0, ms - 100) } }, location.origin)
  const player = () => document.getElementById('movie_player')
  const video = () => player()?.querySelector('video')
  const h = (tag, cls, html) => Object.assign(document.createElement(tag), cls ? { className: cls } : {}, html != null ? { innerHTML: html } : {})
  const text = (tag, cls, t) => Object.assign(h(tag, cls), { textContent: t })

  function shell(kind) {
    const host = h('div')
    host.dataset.lirikStage = kind
    host.dataset.lirikRun = run
    const root = host.attachShadow({ mode: 'open' })
    root.append(document.createElement('style'))
    return { host, root }
  }

  const panel = shell('panel')
  panel.root.append(h('section', 'card', `
    <div class="ambient"><img alt=""></div>
    <header>
      <img class="cover" alt="">
      <div class="meta"><div class="title"></div><div class="sub"></div></div>
      <a class="lirik" target="_blank" rel="noopener">${bars}<span class="dot"></span></a>
    </header>
    <div class="progress"><i></i></div>
    <div class="body"></div>
    <footer>
      <button class="credit" type="button"></button>
      <div class="tools">
        <button type="button" class="icon extras-toggle" title="Translation and pronunciation">${translateIcon}</button>
        <button type="button" class="icon flag-toggle" title="Lyrics missing or wrong? Flag them in lirik">${flagIcon}</button>
        <button type="button" class="icon overlay-toggle" title="Lyrics on the video (Shift L)">${captionIcon}</button>
        <button type="button" class="icon fold" title="Fold">${chevron}</button>
      </div>
    </footer>
    <div class="about" hidden></div>
    <div class="extrasbox" hidden>
      <div class="xrow"><span>Translation</span><button type="button" class="chip" data-x="translation"></button></div>
      <div class="xrow"><span>Pronunciation</span><div class="chips">${Object.entries(READINGS).map(([k, label]) => `<button type="button" class="chip" data-reading="${k}">${label}</button>`).join('')}</div></div>
      <div class="xrow"><span>Notes</span><button type="button" class="chip" data-x="notes"></button></div>
      <div class="xsong"></div>
    </div>
    <form class="flagbox" hidden>
      <p class="flaghead"></p>
      <div class="problems">${Object.entries(PROBLEMS).map(([k, label]) => `<button type="button" class="chip" data-problem="${k}">${label}</button>`).join('')}</div>
      <input class="note" maxlength="500" placeholder="Anything to add (optional)">
      <label class="at"><input type="checkbox"> <span></span></label>
      <div class="row"><button type="button" class="pill clear">Clear flag</button><button class="pill send">Flag</button></div>
    </form>`))
  const $ = sel => panel.root.querySelector(sel)
  const card = $('.card')
  const body = $('.body')

  const overlay = shell('overlay')
  overlay.root.append(h('div', 'ov', '<div class="cur"><span class="words"></span></div><div class="ovx"></div><div class="nxt"></div>'), h('div', 'toast'))
  const ov = overlay.root.querySelector('.ov')
  const toastEl = overlay.root.querySelector('.toast')

  const hideYouTubeLyrics = h('style')
  hideYouTubeLyrics.dataset.lirikStage = 'style'
  hideYouTubeLyrics.dataset.lirikRun = run
  hideYouTubeLyrics.textContent = `html[data-lirik-lyrics] ${lyricsTab} > :not([data-lirik-stage]) { display: none !important; }`

  function toast(msg) {
    toastEl.textContent = msg
    toastEl.classList.add('on')
    clearTimeout(toastTimer)
    toastTimer = setTimeout(() => toastEl.classList.remove('on'), 1800)
  }

  chrome.storage.local.get('folded').then(v => { folded = Boolean(v.folded); card.classList.toggle('folded', folded) }).catch(() => {})
  $('.fold').onclick = () => {
    folded = !folded
    card.classList.toggle('folded', folded)
    chrome.storage.local.set({ folded }).catch(() => {})
    if (!folded) requestAnimationFrame(() => follow(active, true))
  }
  const toggleOverlay = () => {
    if (!view) return
    ask({ type: 'overlay', on: !view.overlay })
    toast(view.overlay ? 'Lyrics on the video: off' : 'Lyrics on the video: on')
  }
  $('.overlay-toggle').onclick = toggleOverlay

  const flagbox = $('.flagbox')
  let problem = 'missing'
  let flagAt = 0
  const pick = p => {
    problem = p
    for (const c of flagbox.querySelectorAll('.chip')) c.classList.toggle('on', c.dataset.problem === p)
  }
  for (const c of flagbox.querySelectorAll('.chip')) c.onclick = () => pick(c.dataset.problem)
  const mmss = ms => `${Math.floor(ms / 60000)}:${String(Math.floor(ms / 1000) % 60).padStart(2, '0')}`
  const openFlag = (toggle = true) => {
    if (!view) return
    if (toggle && !flagbox.hidden) return void (flagbox.hidden = true)
    flagbox.hidden = false
    $('.about').hidden = true
    const f = view.flag
    pick(f?.problem ?? (view.lyrics ? 'words' : 'missing'))
    flagbox.querySelector('.note').value = f?.note ?? ''
    flagAt = Math.round((video()?.currentTime ?? 0) * 1000)
    flagbox.querySelector('.at input').checked = f?.atMs != null || (Boolean(view.lyrics) && problem !== 'missing')
    flagbox.querySelector('.at span').textContent = `At ${mmss(flagAt)}`
    flagbox.querySelector('.flaghead').textContent = f ? `Flagged: ${PROBLEMS[f.problem] ?? f.problem}` : "What's wrong with the lyrics?"
    flagbox.querySelector('.clear').hidden = !f
    flagbox.querySelector('.send').textContent = f ? 'Update' : 'Flag'
    flagbox.scrollIntoView({ block: 'nearest' })
  }
  $('.flag-toggle').onclick = () => openFlag()

  const extrasbox = $('.extrasbox')
  const prefs = () => view?.extras ?? {}
  const setPrefs = next => ask({ type: 'extras', extras: { ...prefs(), ...next } })
  for (const c of extrasbox.querySelectorAll('[data-x]')) c.onclick = () => setPrefs({ [c.dataset.x]: !prefs()[c.dataset.x] })
  for (const c of extrasbox.querySelectorAll('[data-reading]')) c.onclick = () => setPrefs({ reading: c.dataset.reading })
  $('.extras-toggle').onclick = () => {
    extrasbox.hidden = !extrasbox.hidden
    if (!extrasbox.hidden) flagbox.hidden = $('.about').hidden = true
  }
  const langName = (() => {
    try {
      const n = new Intl.DisplayNames(undefined, { type: 'language' })
      return c => (c ? n.of(c) ?? c : '')
    } catch {
      return c => c ?? ''
    }
  })()
  function showExtras(v) {
    const p = v.extras ?? {}
    const on = Boolean(p.translation || (p.reading && p.reading !== 'off') || p.notes)
    const t = $('.extras-toggle')
    t.hidden = v.ad || !(v.extrasOn || v.lyrics?.extras)
    t.classList.toggle('on', on)
    for (const c of extrasbox.querySelectorAll('[data-x]')) {
      c.classList.toggle('on', Boolean(p[c.dataset.x]))
      c.textContent = p[c.dataset.x] ? 'On' : 'Off'
    }
    for (const c of extrasbox.querySelectorAll('[data-reading]')) c.classList.toggle('on', (p.reading ?? 'off') === c.dataset.reading)
    const x = v.lyrics?.extras
    const song = extrasbox.querySelector('.xsong')
    const rows = !x ? [on ? 'Asking lirik for them…' : 'Turn one on and lirik makes it for this song, once.']
      : x.state === 'making' ? ['Making them for this song, a moment…']
      : x.state === 'failed' ? [`Couldn't make them: ${x.error ?? ''}`]
      : [
          [(x.languages?.length ? x.languages : [x.language]).filter(Boolean).map(langName).join(', '), x.mood, ...(x.themes ?? [])].filter(Boolean).join(' · '),
          x.title && `“${x.title}”`, x.about, x.background,
          x.original && `Of ${x.original.title}${x.original.artist ? ` by ${x.original.artist}` : ''}${x.original.note ? `: ${x.original.note}` : ''}`,
          `${x.own ? 'Given by' : 'Made by'} ${x.by}`,
        ]
    song.replaceChildren(...rows.filter(Boolean).map(r => text('p', '', r)))
  }
  const readingOf = (x, p) => (p.reading === 'ipa' ? x.ipa : p.reading === 'respell' ? x.respell : '')
  const ovExtra = x => {
    const p = view?.extras ?? {}
    if (view?.lyrics?.extras?.state !== 'ready') return ''
    return (p.translation && x.translation) || readingOf(x, p) || ''
  }
  const sendFlag = async flag => {
    for (const b of flagbox.querySelectorAll('.row button')) b.disabled = true
    const r = await ask({ type: 'flag', flag })
    for (const b of flagbox.querySelectorAll('.row button')) b.disabled = false
    if (!r?.ok) return toast(r?.error || 'lirik did not take the flag')
    flagbox.hidden = true
    toast(flag.clear ? 'Flag cleared' : 'Flagged in lirik for an agent to fix')
  }
  flagbox.onsubmit = e => {
    e.preventDefault()
    const note = flagbox.querySelector('.note').value.trim()
    sendFlag({ problem, ...(note && { note }), ...(flagbox.querySelector('.at input').checked && { atMs: flagAt }) })
  }
  flagbox.querySelector('.clear').onclick = () => sendFlag({ clear: true })
  for (const ev of ['keydown', 'keyup', 'keypress']) flagbox.querySelector('.note').addEventListener(ev, e => e.stopPropagation())
  $('.credit').onclick = () => {
    const a = $('.about')
    a.hidden = !a.hidden
    if (!a.hidden) flagbox.hidden = true
  }
  for (const ev of ['wheel', 'touchstart', 'keydown']) body.addEventListener(ev, () => { cancelAnimationFrame(tween); holdUntil = Date.now() + HOLD }, { passive: true })

  addEventListener('keydown', e => {
    if (!view || !e.shiftKey || e.ctrlKey || e.metaKey || e.altKey) return
    const t = e.composedPath()[0]
    if (t?.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t?.tagName)) return
    if (e.code !== 'KeyL') return
    e.preventDefault()
    e.stopImmediatePropagation()
    toggleOverlay()
  }, true)

  function place() {
    if (!alive) return
    if (!chrome.runtime?.id) return die()
    if (!styled) return
    const p = player()
    let target = null
    let after = null
    if (view && !music && location.pathname === '/watch') {
      const side = document.querySelector('#secondary-inner')
      if (side?.offsetParent) target = side
      else {
        target = document.querySelector('#below')
        after = target?.querySelector('ytd-watch-metadata')
      }
    }
    const tab = music && view?.lyrics?.synced ? document.querySelector(lyricsTab) : null
    if (tab) target = tab
    card.classList.toggle('embedded', Boolean(tab))
    panel.host.style.cssText = tab ? 'display:block;height:100%' : 'display:block;margin:0 0 16px'
    if (tab && !hideYouTubeLyrics.isConnected) document.head.append(hideYouTubeLyrics)
    document.documentElement.toggleAttribute('data-lirik-lyrics', Boolean(tab))
    if (target) {
      const placed = after ? panel.host.previousElementSibling === after : panel.host.parentNode === target
      if (!placed) {
        if (after) after.after(panel.host)
        else target.prepend(panel.host)
        requestAnimationFrame(() => follow(active, true))
      }
    } else panel.host.remove()
    if (view && p) {
      if (overlay.host.parentNode !== p) p.append(overlay.host)
    } else overlay.host.remove()
  }

  function tinted(hex) {
    const m = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(hex || '')
    if (!m) return false
    const [r, g, b] = m.slice(1).map(x => parseInt(x, 16))
    return Math.max(r, g, b) > 48 && Math.max(r, g, b) - Math.min(r, g, b) > 24
  }

  function origin(l) {
    if (!l) return ''
    if (l.origin === 'manual') return 'set in lirik'
    if (l.origin === 'lookup') return 'found by lirik'
    return 'found by the extension'
  }

  function show(v) {
    if (!alive) return
    const was = view
    view = v
    place()
    if (!v) return
    const tint = tinted(v.artColor) ? v.artColor : '#6d4bd8'
    card.style.setProperty('--tint', tint)
    ov.style.setProperty('--tint', tint)
    for (const img of [$('.cover'), $('.ambient img')]) if (img.getAttribute('src') !== v.song.art) img.src = v.song.art
    $('.title').textContent = v.song.title
    $('.sub').textContent = v.song.via ? [v.song.artists.join(', '), v.song.album].filter(Boolean).join(' · ') : 'Finding the song…'
    card.classList.toggle('finding', v.finding)
    const w = $('.lirik')
    w.classList.toggle('off', !v.lirik?.ok)
    w.title = v.lirik?.ok ? 'In lirik\'s Now playing' : v.lirik?.error || 'Not reporting to lirik yet'
    if (v.lirik?.url) w.href = v.lirik.url
    else w.removeAttribute('href')
    card.classList.toggle('ad', v.ad)
    $('.overlay-toggle').classList.toggle('on', v.overlay)
    const flagToggle = $('.flag-toggle')
    flagToggle.hidden = v.ad || !v.song.via
    flagToggle.classList.toggle('on', Boolean(v.flag))
    flagToggle.title = v.flag ? `Flagged in lirik: ${PROBLEMS[v.flag.problem] ?? v.flag.problem}` : 'Lyrics missing or wrong? Flag them in lirik'
    const l = v.lyrics
    const credit = $('.credit')
    credit.hidden = !l
    if (l) credit.textContent = `${l.synced ? 'Synced' : 'Lyrics'} · ${l.source || 'lirik'} · ${origin(l)}`
    const x = l?.extras?.state === 'ready' ? l.extras : null
    $('.about').replaceChildren(...[
      x?.title && ['Title', `“${x.title}”`],
      x?.about && ['About', x.about],
      x?.background && ['Background', x.background],
      x?.original && ['Original', `${x.original.title}${x.original.artist ? ` by ${x.original.artist}` : ''}${x.original.note ? `: ${x.original.note}` : ''}`],
      x && ['Language', (x.languages?.length ? x.languages : [x.language]).filter(Boolean).map(langName).join(', ')],
      x && (x.mood || x.themes?.length) && ['Mood', [x.mood, ...(x.themes ?? [])].filter(Boolean).join(' · ').toLowerCase()],
      l?.record && ['Record', l.record, l.url],
      l?.match && ['Matched on', l.match],
      l?.note && ['Note', l.note],
      v.song.via && ['Song from', v.song.via],
      l?.at && ['When', new Date(l.at).toLocaleString()],
    ].filter(Boolean).map(([k, val, href]) => {
      const value = href ? Object.assign(h('a'), { href, target: '_blank', rel: 'noopener', textContent: val }) : text('span', '', val)
      const row = h('div')
      row.append(text('b', '', k), value)
      return row
    }))
    showExtras(v)
    const key = `${v.videoId}|${v.lyricsState}|${v.finding && !l}|${JSON.stringify(l)}|${JSON.stringify(v.extras)}`
    if (key !== lyricsKey) {
      lyricsKey = key
      render(v)
    }
    if (was?.videoId !== v.videoId) $('.about').hidden = flagbox.hidden = extrasbox.hidden = true
  }

  function render(v) {
    active = -2
    overlayKey = ''
    introCount = ''
    gap = false
    const l = v.lyrics
    body.className = 'body'
    if (v.lyricsState === 'looking') {
      body.classList.add('looking')
      body.replaceChildren(h('span'), h('span'), h('span'))
    } else if (!l) {
      body.classList.add('state')
      const again = Object.assign(h('button', 'pill'), { type: 'button', textContent: v.finding ? 'Looking again…' : 'Look again', disabled: v.finding, onclick: () => ask({ type: 'again', videoId: v.videoId }) })
      const flagged = v.flag && (PROBLEMS[v.flag.problem] ?? v.flag.problem)
      const flagIt = Object.assign(h('button', 'pill' + (flagged ? ' flagged' : '')), { type: 'button', textContent: flagged ? `Flagged: ${flagged}` : 'Flag as missing', onclick: () => openFlag(false) })
      flagIt.hidden = v.ad || !v.song.via
      const pills = h('div', 'pills')
      pills.append(again, flagIt)
      body.replaceChildren(text('p', '', 'No lyrics for this one'), pills)
    } else if (l.instrumental) {
      body.classList.add('state')
      body.replaceChildren(h('div', 'eq', '<i></i><i></i><i></i><i></i>'), text('p', '', 'Instrumental'))
    } else if (!l.synced) {
      body.classList.add('plain')
      body.replaceChildren(...l.lines.flatMap(x => [text('p', 'pline', x.text || ' '), ...subs(v, x).map(([k, t]) => text('p', 'sub ' + k, t))]))
    } else {
      body.classList.add('synced')
      const kids = [h('div', 'pad top'), h('div', 'intro', '<span class="dots"><i></i><i></i><i></i></span><span class="count"></span>')]
      l.lines.forEach((x, i) => {
        if (!x.text.trim()) {
          const rest = h('div', 'breath', '<span class="dots"><i></i><i></i><i></i></span>')
          rest.dataset.i = i
          return kids.push(rest)
        }
        const b = h('button', 'line')
        b.type = 'button'
        b.dataset.i = i
        b.disabled = !v.can.includes('seek')
        b.append(text('span', 'words', x.text), ...subs(v, x).map(([k, t]) => text('span', 'sub ' + k, t)))
        b.onclick = () => { holdUntil = 0; seek(x.at) }
        kids.push(b)
      })
      kids.push(h('div', 'pad bottom'))
      body.replaceChildren(...kids)
    }
    body.scrollTop = 0
  }

  function subs(v, x) {
    const p = v.extras ?? {}
    if (v.lyrics?.extras?.state !== 'ready') return []
    const r = readingOf(x, p)
    return [r && ['rd', r], p.translation && x.translation && ['tr', x.translation], p.notes && x.note && ['nt', x.note]].filter(Boolean)
  }

  function follow(i, instant = false) {
    const el = body.querySelector(`[data-i="${i}"]`) ?? body.querySelector('.intro')
    if (!el || (folded && !card.classList.contains('embedded'))) return
    const to = Math.max(0, el.offsetTop - body.clientHeight * 0.36 + el.offsetHeight / 2)
    cancelAnimationFrame(tween)
    if (instant) return void (body.scrollTop = to)
    const from = body.scrollTop
    const t0 = performance.now()
    const step = t => {
      const k = Math.min(1, (t - t0) / 620)
      body.scrollTop = from + (to - from) * (1 - Math.pow(1 - k, 3))
      if (k < 1) tween = requestAnimationFrame(step)
    }
    tween = requestAnimationFrame(step)
  }

  const sung = (lines, from) => {
    for (let k = from; k < lines.length; k++) if (lines[k].text.trim()) return k
    return -1
  }

  function frame() {
    if (!alive) return
    requestAnimationFrame(frame)
    if (!view) return
    const vid = video()
    const p = player()
    if (!vid) return
    const t = vid.currentTime * 1000
    if (vid.duration) $('.progress i').style.transform = `scaleX(${Math.min(1, t / (vid.duration * 1000))})`
    card.classList.toggle('paused', vid.paused)
    const lines = view.lyrics?.synced ? view.lyrics.lines : []
    ov.classList.toggle('on', view.overlay && !view.ad && lines.length > 0)
    if (p) {
      ov.classList.toggle('controls', !p.classList.contains('ytp-autohide'))
      ov.classList.toggle('captions', Boolean(p.querySelector('.ytp-caption-segment')))
      ov.style.setProperty('--u', `${Math.max(3, p.clientWidth / 100)}px`)
      toastEl.style.setProperty('--u', `${Math.max(3, p.clientWidth / 100)}px`)
    }
    if (!lines.length) return
    const pos = t + LEAD
    const i = lineAt(lines, pos)
    const at = i >= 0 ? lines[i].at : 0
    const next = lines[i + 1]?.at ?? at + 5000
    const isGap = i < 0 ? lines[0].at > 2500 : !lines[i].text.trim() || (next - at > GAP && pos - at > 4500)
    const fill = String(Math.max(0, Math.min(1, (pos - at) / Math.max(400, Math.min(next - at, 6000)))))
    const up = isGap ? sung(lines, i + 1) : -1
    if (i !== active || isGap !== gap) {
      for (const el of body.querySelectorAll('.line, .breath')) {
        const k = Number(el.dataset.i)
        el.classList.toggle('active', k === i)
        el.classList.toggle('sung', k < i)
        el.classList.toggle('next', k === up)
        const far = Math.min(Math.abs(k - (up >= 0 ? up : i)), 4)
        el.style.setProperty('--far', String(far))
        el.classList.toggle('soft', far > 1)
      }
      body.querySelector('.intro')?.classList.toggle('on', isGap && i < 0)
      active = i
      gap = isGap
      if (Date.now() >= holdUntil) follow(isGap && i < 0 ? -1 : i)
    }
    if (isGap && i < 0) {
      const left = Math.ceil((lines[up >= 0 ? up : 0].at - pos) / 1000)
      const count = left > 3 ? `${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}` : ''
      if (count !== introCount) body.querySelector('.intro .count').textContent = introCount = count
    }
    if (holdUntil && Date.now() >= holdUntil) {
      holdUntil = 0
      follow(active)
    }
    body.querySelector(`.line[data-i="${i}"] .words`)?.style.setProperty('--fill', fill)

    const singing = i >= 0 && !isGap && lines[i].text.trim()
    const soon = up >= 0 && lines[up].at - pos < PREVIEW ? up : -1
    const key = singing ? `s${i}` : soon >= 0 ? `p${soon}` : ''
    if (key !== overlayKey) {
      overlayKey = key
      const after = singing ? sung(lines, i + 1) : -1
      ov.querySelector('.words').textContent = singing ? lines[i].text : ''
      ov.querySelector('.ovx').textContent = singing ? ovExtra(lines[i]) : ''
      ov.querySelector('.nxt').textContent = singing
        ? after >= 0 && lines[after].at - lines[i].at < 12000 ? lines[after].text : ''
        : soon >= 0 ? lines[soon].text : ''
      ov.classList.remove('swap')
      void ov.offsetWidth
      ov.classList.add('swap')
      ov.classList.toggle('empty', !key)
      ov.classList.toggle('preview', !singing && soon >= 0)
    }
    ov.querySelector('.words').style.setProperty('--fill', fill)
  }

  chrome.runtime.onMessage.addListener(msg => {
    if (msg.type === 'stage') show(msg.view)
  })
  ask({ type: 'stage' }).then(v => v !== undefined && show(v))
  fetch(chrome.runtime.getURL('stage.css')).then(r => r.text()).then(text => {
    for (const root of [panel.root, overlay.root]) root.querySelector('style').textContent = text
    styled = true
    place()
  }).catch(die)
  setInterval(place, 1000)
  addEventListener('yt-navigate-finish', () => setTimeout(place, 50))
  requestAnimationFrame(frame)
})()
