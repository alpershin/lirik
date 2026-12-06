import { report, shift } from './report.js'
import { resolve } from './resolve.js'
import { youtube } from './youtube.js'
import { stageView } from './stage-view.js'

const keepMs = 30 * 86400e3
const identifyVersion = 2
const retryMs = 2 * 60e3
const staleMs = 3 * 60e3
const waitS = 25
const acceptedMs = 2000

const tabs = new Map()
const resolved = new Map()
const pending = new Map()
const clients = {}
const echoes = new Map()
const shown = new Map()
let lastPost = null
let flagNext = null
let extrasOn = false

async function extrasWanted() {
  const { extras = {} } = await chrome.storage.local.get('extras')
  return { extras, wanted: Boolean(extras.translation || (extras.reading && extras.reading !== 'off') || extras.notes) }
}

const ready = (async () => {
  await chrome.declarativeNetRequest.updateSessionRules({
    removeRuleIds: [1],
    addRules: [{
      id: 1,
      priority: 1,
      action: { type: 'modifyHeaders', requestHeaders: [{ header: 'origin', operation: 'set', value: 'https://www.youtube.com' }] },
      condition: { requestDomains: ['youtube.com'], urlFilter: '/youtubei/', tabIds: [chrome.tabs.TAB_ID_NONE], resourceTypes: ['xmlhttprequest'] },
    }],
  })
  const kept = await chrome.storage.session.get(['tabs', 'clients', 'lastPost'])
  for (const [id, s] of Object.entries(kept.tabs ?? {})) if (!tabs.has(Number(id))) tabs.set(Number(id), s)
  Object.assign(clients, kept.clients)
  lastPost = kept.lastPost ?? null
})()

async function config() {
  const c = await chrome.storage.local.get(['hook', 'secret', 'device', 'reporter'])
  if (!c.reporter) {
    c.reporter = 'youtube-' + crypto.randomUUID().slice(0, 8)
    await chrome.storage.local.set({ reporter: c.reporter })
  }
  if (!c.device) {
    const { os } = await chrome.runtime.getPlatformInfo()
    c.device = 'Chrome on ' + ({ mac: 'Mac', win: 'Windows', linux: 'Linux', cros: 'ChromeOS' }[os] ?? os)
  }
  return c
}

function lookUp(s, again = false) {
  if (pending.has(s.videoId) || (!again && resolved.has(s.videoId))) return
  const job = (async () => {
    const key = 'v:' + s.videoId
    const kept = !again && (await chrome.storage.local.get(key))[key]
    if (kept?.v === identifyVersion && Date.now() - kept.at < (kept.retry ? retryMs : keepMs)) return kept
    await ready
    const r = { ...(await resolve(s, youtube(clients))), at: Date.now(), v: identifyVersion }
    await chrome.storage.local.set({ [key]: r })
    return r
  })().catch(e => ({ song: null, lyrics: null, retry: true, error: String(e), at: Date.now() }))
  pending.set(s.videoId, job)
  stage()
  job.then(r => {
    pending.delete(s.videoId)
    resolved.set(s.videoId, r)
    if (r.retry) setTimeout(() => resolved.delete(s.videoId), retryMs)
    post()
    stage()
  })
}

async function offsets() {
  const ids = [...new Set([...tabs.values()].map(s => 'o:' + s.videoId))]
  const got = await chrome.storage.local.get(ids)
  return id => got['o:' + id] ?? 0
}

let timer = null
function post() {
  clearTimeout(timer)
  timer = setTimeout(send, 250)
}

let latest = 0

async function send({ wait = true } = {}) {
  const mine = ++latest
  await ready
  const now = Date.now()
  for (const [id, s] of tabs) if (now - s.seen > staleMs) tabs.delete(id)
  const c = await config()
  const offset = await offsets()
  const sessions = []
  for (const [tabId, s] of tabs) {
    const session = report(tabId, s, resolved.get(s.videoId), offset(s.videoId), c.device)
    if (session) sessions.push(session)
  }
  if (!c.hook || !c.secret) return setLast({ ok: false, error: 'Set the lirik hook in the options' })
  const flagLyrics = flagNext
  flagNext = null
  const { wanted } = await extrasWanted()
  const sentAt = Date.now()
  const reported = () => mine === latest && setLast({ ok: true, sessions: sessions.length }, sentAt)
  const held = setTimeout(reported, acceptedMs)
  try {
    const res = await fetch(c.hook, {
      method: 'POST',
      headers: { authorization: 'Bearer ' + c.secret, 'content-type': 'application/json' },
      body: JSON.stringify({ reporter: c.reporter, ttlS: 120, waitS: wait && sessions.length ? waitS : 0, sessions, ...(flagLyrics && { flagLyrics }), ...(wanted && sessions.length && { makeExtras: sessions.map(s => s.id) }) }),
      signal: AbortSignal.timeout((waitS + 15) * 1000),
    })
    clearTimeout(held)
    if (!res.ok) {
      const said = await res.text()
      let why = said.slice(0, 200)
      try { why = JSON.parse(said).error || why } catch {}
      throw new Error(`lirik refused the report (${res.status}): ${why}`)
    }
    reported()
    const answer = res.status === 200 ? await res.json().catch(() => null) : null
    if (answer && extrasOn !== Boolean(answer.extras)) {
      extrasOn = Boolean(answer.extras)
      stage()
    }
    for (const cmd of answer?.commands ?? []) run(cmd)
    if (answer?.sessions) heard(answer.sessions)
    if (mine === latest && sessions.length) post()
  } catch (e) {
    clearTimeout(held)
    if (mine === latest) setLast({ ok: false, error: e.name === 'TimeoutError' ? 'lirik did not answer' : e.message || String(e) })
    if (mine === latest && sessions.length) setTimeout(() => mine === latest && post(), 5000)
  }
}

function run(cmd) {
  const tabId = Number(cmd.session?.replace(/^tab-/, ''))
  if (!tabs.has(tabId)) return
  chrome.tabs.sendMessage(tabId, { type: 'command', command: cmd }).catch(() => {})
}

function setLast(v, at = Date.now()) {
  const was = lastPost?.ok
  lastPost = { ...v, at }
  chrome.storage.session.set({ lastPost })
  if (was !== lastPost.ok) stage()
}

function heard(sessions) {
  echoes.clear()
  for (const e of sessions) echoes.set(Number(e.id.replace(/^tab-/, '')), e)
  stage()
}

async function views() {
  await ready
  const offset = await offsets()
  const { overlay = true } = await chrome.storage.local.get('overlay')
  const { hook } = await chrome.storage.local.get('hook')
  const { extras } = await extrasWanted()
  let url = null
  try { url = new URL(hook).origin + '/playing' } catch {}
  const lirik = { ok: Boolean(lastPost?.ok), error: lastPost?.error ?? null, url }
  return tabId => {
    const s = tabs.get(tabId)
    if (!s) return null
    const r = resolved.get(s.videoId)
    const local = r?.lyrics ? shift(r.lyrics, offset(s.videoId)) : null
    return stageView({ s, r, local, offsetMs: offset(s.videoId), echo: echoes.get(tabId), lirik, overlay, looking: pending.has(s.videoId), extras, extrasOn })
  }
}

async function stage() {
  const view = await views()
  for (const tabId of tabs.keys()) {
    const v = view(tabId)
    const json = JSON.stringify(v)
    if (shown.get(tabId) === json) continue
    shown.set(tabId, json)
    chrome.tabs.sendMessage(tabId, { type: 'stage', view: v }).catch(() => {})
  }
}

function persist() {
  chrome.storage.session.set({ tabs: Object.fromEntries(tabs), clients })
}

function lirikLyrics(tabId, videoId) {
  const e = echoes.get(tabId)
  const l = e?.trackId === videoId && e.lyrics
  return l && l.origin !== 'player' ? { synced: l.synced, source: l.source || 'lirik', origin: l.origin } : null
}

async function popup() {
  await ready
  const offset = await offsets()
  return {
    lastPost,
    tabs: [...tabs].map(([tabId, s]) => {
      const r = resolved.get(s.videoId)
      return {
        tabId, videoId: s.videoId, title: s.title, author: s.author, playing: s.playing, ad: s.ad,
        looking: !r, finding: pending.has(s.videoId), song: r?.song ?? null, error: r?.error,
        art: r?.song?.art || `https://i.ytimg.com/vi/${s.videoId}/mqdefault.jpg`,
        artColor: echoes.get(tabId)?.trackId === s.videoId ? echoes.get(tabId).artColor ?? null : null,
        lyrics: r?.lyrics ? { synced: r.lyrics.synced, lines: r.lyrics.lines.length, source: r.lyrics.source } : null,
        lirik: lirikLyrics(tabId, s.videoId),
        flag: echoes.get(tabId)?.trackId === s.videoId ? echoes.get(tabId).lyricsFlag ?? null : null,
        offsetMs: offset(s.videoId),
      }
    }),
  }
}

async function handle(msg, sender) {
  await ready
  switch (msg.type) {
    case 'state': {
      const tabId = sender.tab?.id
      if (tabId == null) return
      const s = msg.state
      if (!s) tabs.delete(tabId)
      else {
        tabs.set(tabId, { ...s, seen: Date.now() })
        const versions = Object.fromEntries(Object.entries(s.client ?? {}).filter(([, v]) => v))
        clients[s.site] = { ...clients[s.site], ...versions }
        lookUp(s)
      }
      persist()
      post()
      stage()
      return
    }
    case 'popup':
      return popup()
    case 'offset': {
      const key = 'o:' + msg.videoId
      const cur = (await chrome.storage.local.get(key))[key] ?? 0
      const next = msg.reset ? 0 : cur + msg.deltaMs
      await (next ? chrome.storage.local.set({ [key]: next }) : chrome.storage.local.remove(key))
      post()
      stage()
      return popup()
    }
    case 'again':
      for (const s of tabs.values()) if (s.videoId === msg.videoId) { lookUp(s, true); break }
      return popup()
    case 'stage':
      shown.delete(sender.tab?.id)
      return (await views())(sender.tab?.id)
    case 'flag': {
      const tabId = msg.tabId ?? sender.tab?.id
      if (!tabs.has(tabId)) return { ok: false, error: 'That tab plays nothing' }
      flagNext = { session: `tab-${tabId}`, ...msg.flag }
      await send()
      return lastPost
    }
    case 'extras':
      await chrome.storage.local.set({ extras: msg.extras })
      stage()
      post()
      return
    case 'overlay':
      await chrome.storage.local.set({ overlay: msg.on })
      stage()
      return
    case 'saved':
      await send({ wait: false })
      post()
      return lastPost
  }
}

chrome.runtime.onMessage.addListener((msg, sender, reply) => {
  handle(msg, sender).then(reply, e => reply({ error: String(e) }))
  return true
})

chrome.runtime.onInstalled.addListener(async () => {
  const open = await chrome.tabs.query({ url: ['https://www.youtube.com/*', 'https://music.youtube.com/*'] })
  for (const t of open) {
    await chrome.scripting.executeScript({ target: { tabId: t.id }, files: ['page.js'], world: 'MAIN' }).catch(() => {})
    await chrome.scripting.executeScript({ target: { tabId: t.id }, files: ['relay.js', 'stage-lines.js', 'stage.js'] }).catch(() => {})
  }
})

chrome.tabs.onRemoved.addListener(async tabId => {
  await ready
  shown.delete(tabId)
  echoes.delete(tabId)
  if (tabs.delete(tabId)) {
    persist()
    post()
  }
})
