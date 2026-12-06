import { parseMusicCard, parseMusicLyrics, parseMusicNext, parseSongSearch } from './identify.js'

const songsOnly = 'EgWKAQIIAWoMEA4QChADEAQQCRAF'

export const clients = {
  music: { host: 'https://music.youtube.com', clientName: 'WEB_REMIX', clientVersion: '1.20241127.01.00' },
  web: { host: 'https://www.youtube.com', clientName: 'WEB', clientVersion: '2.20241126.01.00' },
}

async function call(client, endpoint, body, fetch) {
  const { host, clientName, clientVersion } = client
  const res = await fetch(`${host}/youtubei/v1/${endpoint}?prettyPrint=false`, {
    method: 'POST',
    credentials: 'omit',
    signal: AbortSignal.timeout(8000),
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ ...body, context: { client: { clientName, clientVersion, hl: 'en', gl: client.gl || 'US' } } }),
  })
  if (!res.ok) throw new Error(`YouTube ${endpoint} answered ${res.status}`)
  return res.json()
}

export function youtube(versions = {}, fetch = globalThis.fetch) {
  const music = { ...clients.music, ...versions.music }
  const web = { ...clients.web, ...versions.web }
  return {
    musicNext: async videoId => parseMusicNext(await call(music, 'next', { videoId }, fetch), videoId),
    musicCard: async videoId => parseMusicCard(await call(web, 'next', { videoId }, fetch)),
    songs: async query => parseSongSearch(await call(music, 'search', { query, params: songsOnly }, fetch)),
    musicLyrics: async browseId => parseMusicLyrics(await call(music, 'browse', { browseId }, fetch)),
  }
}
