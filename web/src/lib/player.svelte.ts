import { playerApi, type MediaCommand, type Playing, type PlayerView } from './api'
import { load, save } from './local'
import { toastError } from './ui.svelte'

// player holds what plays on every source as the server last said; skew is
// this device's clock minus the server's, so positions extrapolate right.
// extras says whether lirik can make translations and readings.
export const player = $state({ sessions: [] as Playing[], skew: 0, loaded: false, pick: '', extras: false, queue: false, webPlay: false })

// A player says nothing for a moment between songs, so what played stays
// up for EMPTY_GRACE before the page says nothing plays.
const EMPTY_GRACE = 6000

// lyricsDelay is how much later than the player reports this screen shows
// the lyrics, in ms: what a Bluetooth speaker, a cast or a TV adds to the
// sound on its way out. Kept per device, since each has its own.
export const lyricsDelay = $state({ ms: load('player.lyricsDelay', 0) })
export const DELAY_STEP = 100
export const DELAY_MAX = 5000

export function setLyricsDelay(ms: number) {
  lyricsDelay.ms = Math.max(-DELAY_MAX, Math.min(DELAY_MAX, Math.round(ms / DELAY_STEP) * DELAY_STEP))
  save('player.lyricsDelay', lyricsDelay.ms || undefined)
}

// sungAt is where the lyrics of s are at now: its position, less the delay.
export function sungAt(s: Playing, now = Date.now()): number {
  return positionOf(s, now) - lyricsDelay.ms
}
let emptying: ReturnType<typeof setTimeout> | undefined

export function setPlayer(v: PlayerView) {
  player.skew = Date.now() - Date.parse(v.now)
  player.extras = !!v.extras
  player.queue = !!v.queue
  player.webPlay = !!v.webPlay
  clearTimeout(emptying)
  if (!v.sessions.length && player.sessions.length) {
    emptying = setTimeout(() => (player.sessions = []), EMPTY_GRACE)
    return
  }
  player.sessions = v.sessions
  player.loaded = true
}

export async function loadPlayer() {
  const v = await playerApi.get().catch(() => undefined)
  if (v) setPlayer(v)
}

// current is the session the user picked, else the one the server ranks
// first (playing, most recent).
export function current(): Playing | undefined {
  return player.sessions.find((s) => s.key === player.pick) ?? player.sessions[0]
}

export function positionOf(s: Playing, now = Date.now()): number {
  const dur = s.track.durationMs ?? Infinity
  if (!s.playing) return Math.min(s.positionMs, dur)
  return Math.max(0, Math.min(s.positionMs + (now - player.skew - Date.parse(s.at)), dur))
}

const can = (s: Playing, op: MediaCommand['op']) => s.can.includes(op)
export { can as canDo }

type Send = (key: string, c: MediaCommand) => Promise<void>
let send: Send | undefined

// controlThrough sends commands another way than the owner's API, as the
// public page does.
export function controlThrough(f: Send) {
  send = f
}

// control applies the command here at once and sends it; the next report
// from the player corrects whatever it did differently.
export async function control(s: Playing, c: MediaCommand) {
  const live = player.sessions.find((x) => x.key === s.key)
  if (live) {
    const now = Date.now()
    const pos = positionOf(live, now)
    const at = new Date(now - player.skew).toISOString()
    switch (c.op) {
      case 'play':
      case 'pause':
        Object.assign(live, { playing: c.op === 'play', positionMs: pos, at })
        break
      case 'seek':
        Object.assign(live, { positionMs: c.positionMs ?? 0, at })
        break
      case 'volume':
        live.volume = c.volume
        break
      case 'shuffle':
        live.shuffle = c.shuffle
        break
      case 'repeat':
        live.repeat = c.repeat
        break
    }
  }
  try {
    await (send ?? playerApi.control)(s.key, c)
  } catch (e) {
    toastError(e, "Couldn't control the player")
    if (!send) loadPlayer()
  }
}

export const togglePlay = (s: Playing) => control(s, { op: s.playing ? 'pause' : 'play' })

export function artists(s: Playing): string {
  return (s.track.artists ?? []).join(', ')
}

export function fmtTime(ms: number): string {
  const t = Math.max(0, Math.floor(ms / 1000))
  const h = Math.floor(t / 3600)
  const m = Math.floor((t % 3600) / 60)
  const sec = String(t % 60).padStart(2, '0')
  return h ? `${h}:${String(m).padStart(2, '0')}:${sec}` : `${m}:${sec}`
}

// lineAt is the index of the lyric line sung at ms, -1 before the first.
export function lineAt(lines: { at: number }[], ms: number): number {
  let lo = 0
  let hi = lines.length
  while (lo < hi) {
    const mid = (lo + hi) >> 1
    if (lines[mid].at <= ms) lo = mid + 1
    else hi = mid
  }
  return lo - 1
}

// ticking runs fn on every frame while the page is visible, until the
// returned stop is called.
export function ticking(fn: (now: number) => void): () => void {
  let id = 0
  const step = () => {
    fn(Date.now())
    id = requestAnimationFrame(step)
  }
  id = requestAnimationFrame(step)
  return () => cancelAnimationFrame(id)
}
