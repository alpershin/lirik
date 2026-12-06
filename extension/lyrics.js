import { cleanTitle, sameArtist, sameTitle } from './identify.js'

const stamp = /\[(\d+):(\d{1,2})(?:[.:](\d{1,3}))?\]/g

/** Timed lines out of LRC: several stamps per line, word stamps dropped, [offset:] applied. */
export function parseLRC(lrc) {
  const offset = Number(lrc.match(/^\[offset:\s*([+-]?\d+)\]/im)?.[1] ?? 0)
  const lines = []
  for (const raw of lrc.split(/\r?\n/)) {
    const stamps = [...raw.matchAll(stamp)]
    if (!stamps.length) continue
    const words = raw.replace(stamp, '').replace(/<\d+:\d{1,2}(?:[.:]\d{1,3})?>/g, '').trim()
    for (const [, m, s, f = '0'] of stamps) {
      const at = (Number(m) * 60 + Number(s)) * 1000 + Number(f.padEnd(3, '0')) - offset
      lines.push({ at: Math.max(at, 0), text: words })
    }
  }
  return lines.sort((a, b) => a.at - b.at)
}

const maxOffMs = 15000

/**
 * The best of LRCLIB's records for a song. A record timed to the video
 * itself (its length within 2 s of the video's) comes first, then one timed
 * to the album's audio, then the closest within 15 s; synced before plain.
 */
export function choose(records, song, videoMs) {
  const lengths = [videoMs, song.audioMs].filter(Boolean)
  const scored = []
  for (const r of records) {
    if (!sameTitle(r.trackName ?? r.name ?? '', song.title)) continue
    if (song.artists.length && !sameArtist(song.artists, r.artistName ?? '')) continue
    const lyrics = toLyrics(r)
    if (!lyrics) continue
    const offs = lengths.map(l => Math.abs((r.duration ?? 0) * 1000 - l))
    const off = offs.length ? Math.min(...offs) : 0
    if (lengths.length && off > maxOffMs) continue
    const tier = offs[0] <= 2000 ? 0 : off <= 2000 ? 1 : 2
    scored.push({ lyrics: { ...lyrics, ...provenance(r, lengths.length ? TIERS[tier] : 'any length') }, rank: (lyrics.synced ? 0 : 10) + tier, off })
  }
  scored.sort((a, b) => a.rank - b.rank || a.off - b.off)
  return scored[0]?.lyrics ?? null
}

const TIERS = ["the video's length", "the recording's length", 'the closest length within 15 s']

function provenance(r, length) {
  const out = { match: `search, ${length}` }
  if (r.id) {
    out.url = `https://lrclib.net/api/get/${r.id}`
    out.record = `#${r.id} · ${r.artistName ?? ''}, ${r.trackName ?? r.name ?? ''}` + (r.duration ? `, ${clock(r.duration)}` : '')
  }
  return out
}

function clock(s) {
  s = Math.round(s)
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
}

function toLyrics(r) {
  if (r.instrumental) return { synced: false, instrumental: true, lines: [], source: 'LRCLIB' }
  if (r.syncedLyrics) {
    const lines = parseLRC(r.syncedLyrics)
    if (lines.length) return { synced: true, lines, source: 'LRCLIB' }
  }
  if (r.plainLyrics) return { synced: false, lines: r.plainLyrics.split(/\r?\n/).map(text => ({ at: 0, text })), source: 'LRCLIB' }
  return null
}

const lrclib = 'https://lrclib.net/api/search'

/** A song's lyrics on LRCLIB: by title and artist first, then a free search. */
export async function findLyrics(song, videoMs, fetch = globalThis.fetch) {
  const title = cleanTitle(song.title)
  const queries = song.artists.length
    ? [{ track_name: title, artist_name: song.artists[0] }, { q: `${song.artists[0]} ${title}` }]
    : [{ q: title }]
  for (const q of queries) {
    const res = await fetch(`${lrclib}?${new URLSearchParams(q)}`, { headers: { 'Lrclib-Client': 'lirik YouTube now playing' }, signal: AbortSignal.timeout(8000) })
    if (!res.ok) throw new Error(`LRCLIB answered ${res.status}`)
    const found = choose(await res.json(), song, videoMs)
    if (found) return found
  }
  return null
}

