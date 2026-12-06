const $ = id => document.getElementById(id)
const ask = msg => chrome.runtime.sendMessage(msg)

function el(tag, props = {}, ...kids) {
  const e = Object.assign(document.createElement(tag), props)
  e.append(...kids.filter(k => k != null))
  return e
}

function seconds(ms) {
  return (ms > 0 ? '+' : ms < 0 ? '−' : '') + Math.abs(ms / 1000).toFixed(1) + ' s'
}

const PROBLEMS = { missing: 'missing', words: 'wrong words', timing: 'out of sync', other: 'something else' }

function lyricsLine(t) {
  if (t.looking) return 'Finding the song…'
  if (!t.song) return t.error ? `Lookup failed: ${t.error}` : 'Not a song, so not in Now playing.'
  if (t.finding) return 'Looking again…'
  if (t.lirik) return `${t.lirik.synced ? 'Synced' : 'Plain'} lyrics ${t.lirik.origin === 'manual' ? 'set in lirik' : 'found by lirik'} (${t.lirik.source}) · song from ${t.song.via}`
  if (!t.lyrics) return `No lyrics found · song from ${t.song.via}`
  return `${t.lyrics.synced ? 'Synced' : 'Plain'} lyrics from ${t.lyrics.source} · song from ${t.song.via}`
}

function render(view) {
  const list = $('tabs')
  list.replaceChildren()
  if (!view.tabs.length) list.append(el('p', { className: 'empty', textContent: 'Nothing plays on YouTube.' }))
  for (const t of view.tabs) {
    const card = el('section', { className: 'tab' + (t.song ? '' : ' plain') })
    if (t.artColor) card.style.setProperty('--tint', t.artColor)
    const name = t.ad ? 'Ad' : t.song?.title ?? t.title
    const who = t.song ? t.song.artists.join(', ') : t.author
    card.append(
      el('img', { className: 'cover', src: t.art, alt: '' }),
      el('div', { className: 'meta' },
        el('div', { className: 'title', textContent: name, title: t.title }),
        el('div', { className: 'sub', textContent: [who, t.playing ? 'playing' : 'paused'].filter(Boolean).join(' · ') }),
        el('div', { className: 'hint', textContent: lyricsLine(t) }),
        t.flag && el('div', { className: 'hint flagged', textContent: `Flagged in lirik: ${PROBLEMS[t.flag.problem] ?? t.flag.problem}${t.flag.note ? ` (${t.flag.note})` : ''}` })))
    const tools = el('div', { className: 'tools' })
    if (t.lyrics?.synced || t.lirik?.synced) {
      tools.append(el('span', { className: 'nudge' },
        el('button', { textContent: '−', title: 'Lyrics half a second earlier', onclick: () => ask({ type: 'offset', videoId: t.videoId, deltaMs: -500 }).then(render) }),
        el('button', { className: 'offset', textContent: seconds(t.offsetMs), title: t.offsetMs ? 'Back to 0' : '', onclick: () => t.offsetMs && ask({ type: 'offset', videoId: t.videoId, reset: true }).then(render) }),
        el('button', { textContent: '+', title: 'Lyrics half a second later', onclick: () => ask({ type: 'offset', videoId: t.videoId, deltaMs: 500 }).then(render) })))
    }
    if (!t.looking && !t.ad && !t.finding) tools.append(el('button', { className: 'pill', textContent: 'Look again', onclick: () => ask({ type: 'again', videoId: t.videoId }).then(render) }))
    if (tools.childNodes.length) card.append(tools)
    list.append(card)
  }
  const last = view.lastPost
  const status = $('status')
  status.textContent = !last ? 'Not reported yet' : last.ok ? `In lirik · ${new Date(last.at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' })}` : last.error
  status.className = !last ? '' : last.ok ? 'ok' : 'bad'
}

$('options').onclick = e => { e.preventDefault(); chrome.runtime.openOptionsPage() }
render(await ask({ type: 'popup' }))
setInterval(async () => render(await ask({ type: 'popup' })), 2000)
