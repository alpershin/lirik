export class ApiError extends Error {
  constructor(public status: number, message: string) {
    super(message)
  }
}

export async function req<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    headers: body === undefined ? {} : { 'content-type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
    credentials: 'same-origin',
  })
  if (!res.ok) {
    const msg = await res.json().then((j) => j.error as string).catch(() => res.statusText)
    throw new ApiError(res.status, msg || res.statusText)
  }
  return res.status === 204 ? (undefined as T) : ((await res.json()) as T)
}

export type MediaOp = 'play' | 'pause' | 'next' | 'previous' | 'seek' | 'volume' | 'shuffle' | 'repeat'
export type Repeat = 'off' | 'all' | 'one'

export interface LyricLine {
  at: number
  text: string
  lang?: string
  translation?: string
  ipa?: string
  respell?: string
  note?: string
  section?: string
}

// LyricsExtras are what lirik made of a song's words (or was given): the
// song as a whole here, each line's translation, reading and note on its
// line. state is 'making' until they are made.
export interface LyricsExtras {
  state: 'making' | 'ready' | 'failed'
  lang?: string
  language?: string
  languages?: string[]
  title?: string
  about?: string
  background?: string
  themes?: string[]
  mood?: string
  explicit?: boolean
  original?: { title: string; artist?: string; language?: string; note?: string }
  by?: string
  own?: boolean
  error?: string
  at?: string
}

export interface Lyrics {
  synced: boolean
  instrumental?: boolean
  lines: LyricLine[]
  source?: string
  origin?: 'player' | 'lookup' | 'manual'
  url?: string
  record?: string
  match?: string
  note?: string
  at?: string
  extras?: LyricsExtras
}

// MakeExtras asks lirik to make the extras of what a session shows.
export type MakeExtras = (key: string) => Promise<void>

export type LyricsProblem = 'missing' | 'words' | 'timing' | 'other'

// LyricsFlag is the user's mark that a track's lyrics are missing or wrong,
// open until an agent fixes them or someone resolves it.
export interface LyricsFlag {
  id: number
  title: string
  artist?: string
  problem: LyricsProblem
  note?: string
  atMs?: number
  by?: string
  at: string
}

// FlagLyrics marks the lyrics of the session key names, or clears its flag
// when problem is null.
export type FlagLyrics = (key: string, f: { title: string; problem: LyricsProblem; note?: string; atMs?: number } | null) => Promise<void>

export interface Track {
  id?: string
  kind?: 'track' | 'episode' | 'ad' | 'talk'
  title: string
  artists?: string[]
  album?: string
  durationMs?: number
  audioMs?: number
  link?: string
}

export interface Playing {
  key: string
  sourceId: number
  source: string
  id: string
  player: string
  device?: string
  deviceKind?: string
  track: Track
  playing: boolean
  positionMs: number
  at: string
  volume?: number
  shuffle?: boolean
  repeat?: Repeat
  from?: { kind: string; name?: string; link?: string }
  can: MediaOp[]
  art?: string
  artColor?: string
  lyrics?: Lyrics
  lyricsState: 'found' | 'none' | 'looking'
  lyricsFlag?: LyricsFlag
}

export interface PlayerView {
  sessions: Playing[]
  now: string
  extras?: boolean
  queue?: boolean
  webPlay?: boolean
}

export interface SearchTrack {
  uri: string
  id: string
  title: string
  artists: string[]
  album?: string
  durationMs: number
  art?: string
  explicit?: boolean
  hasLyrics?: boolean
  synced?: boolean
}

export interface MediaCommand {
  op: MediaOp
  positionMs?: number
  volume?: number
  shuffle?: boolean
  repeat?: Repeat
}

// NOW_PLAYING is where lirik serves the public page of what plays.
export const NOW_PLAYING = '/nowplaying'

export interface PlayerShare {
  on: boolean
  passcode: boolean
  controls: boolean
  screen: boolean
}

// PlayerPage is what that page gets: the player when open, else that it
// asks for the passcode or that it is off; controls is 'on' while it holds
// the controls, 'ask' while they wait behind a passcode.
export interface PlayerPage {
  state: 'open' | 'locked' | 'off'
  view?: PlayerView
  controls?: 'on' | 'ask'
}

export interface Field {
  name: string
  label: string
  type: 'text' | 'secret'
  required?: boolean
  placeholder?: string
  help?: string
}

export interface Kind {
  name: string
  label: string
  description: string
  setup?: { message: string; fields: Field[] }
}

export interface Source {
  id: number
  kind: string
  label: string
  enabled: boolean
  createdAt: string
  name: string
  state: 'connected' | 'waiting' | 'failed' | 'off'
  detail?: string
  setup?: { message: string; fields: Field[] }
  hook?: boolean
}

export interface Play {
  id: number
  sourceId: number
  sourceKind: string
  player: string
  device?: string
  deviceKind?: string
  kind: string
  title: string
  artists: string[]
  album?: string
  durationMs?: number
  link?: string
  art?: string
  fromKind?: string
  fromName?: string
  startedAt: string
  endedAt?: string
  listenedMs: number
}

export interface Top {
  title?: string
  artists?: string[]
  artist?: string
  art?: string
  plays: number
  listenedMs: number
}

export interface ListEntry extends LyricsFlag {
  album?: string
  durationMs?: number
  audioMs?: number
  link?: string
  player?: string
  shown?: Lyrics
  resolvedAt?: string
  resolvedBy?: string
  resolution?: string
}

// Listening is a song lirik listens to (the Spotify app on its machine
// plays it muted and Whisper writes the words down), or the last one.
export interface Listening {
  id: number
  title: string
  artist?: string
  album?: string
  durationMs?: number
  track: string
  stage: 'starting' | 'recording' | 'separating' | 'recognizing' | 'done' | 'failed' | 'stopped'
  done: number
  error?: string
  result?: { lrc: string; lines: number; matched?: number; given?: boolean }
  started: string
  ended?: string
}

export interface ListenSong {
  title: string
  artist?: string
  album?: string
  durationMs?: number
  link?: string
  text?: string
}

// ExtrasSong is a song lirik made (or was given) extras for; key names
// its words.
export interface ExtrasSong {
  key: string
  title: string
  artist?: string
  lines: number
  song: LyricsExtras
}

export type LineExtras = Omit<LyricLine, 'at' | 'text'>

// ExtrasMade is one song's extras whole: each distinct line's by its text,
// order the texts as first sung.
export interface ExtrasMade {
  song: LyricsExtras
  lines: Record<string, LineExtras>
  order?: string[]
}

export interface OwnSong {
  title: string
  artist?: string
  album?: string
  durationMs?: number
  audioMs?: number
  link?: string
  player?: string
  lyrics: Lyrics
}

export interface Token {
  id: number
  name: string
  createdAt: string
  usedAt?: string
}

const q = (o: Record<string, string | undefined>) => {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(o)) if (v) p.set(k, v)
  const s = p.toString()
  return s ? '?' + s : ''
}

export const api = {
  me: () => req<{ owner: boolean }>('GET', '/api/v1/me'),
  login: (token: string) => req<void>('POST', '/api/v1/login', { token }),
  logout: () => req<void>('POST', '/api/v1/logout', {}),
  kinds: () => req<Kind[]>('GET', '/api/v1/kinds'),
  sources: () => req<Source[]>('GET', '/api/v1/sources'),
  addSource: (kind: string, label?: string) => req<{ id: number }>('POST', '/api/v1/sources', { kind, label }),
  updateSource: (id: number, p: { label?: string; enabled?: boolean }) => req<void>('PATCH', `/api/v1/sources/${id}`, p),
  removeSource: (id: number) => req<void>('DELETE', `/api/v1/sources/${id}`),
  setup: (id: number, input: Record<string, string>) => req<void>('POST', `/api/v1/sources/${id}/setup`, input),
  hook: (id: number) => req<{ path: string; secret: string }>('GET', `/api/v1/sources/${id}/hook`),
  history: (since?: string, until?: string) => req<{ plays: Play[] }>('GET', '/api/v1/history' + q({ since, until })),
  top: (since?: string, until?: string) => req<{ songs: Top[]; artists: Top[] }>('GET', '/api/v1/history/top' + q({ since, until })),
  list: (all = false) => req<{ flags: ListEntry[] }>('GET', '/api/v1/lyrics/list' + (all ? '?all=true' : '')),
  resolve: (id: number, resolution: string) => req<void>('POST', `/api/v1/lyrics/list/${id}/resolve`, { resolution }),
  own: () => req<{ songs: OwnSong[] }>('GET', '/api/v1/lyrics/own'),
  extrasSongs: () => req<{ songs: ExtrasSong[] }>('GET', '/api/v1/lyrics/extras'),
  extras: (key: string) => req<ExtrasMade>('GET', `/api/v1/lyrics/extras/${key}`),
  dropExtras: (key: string) => req<void>('DELETE', `/api/v1/lyrics/extras/${key}`),
  setLyrics: (g: { session?: string; title: string; artist?: string; album?: string; durationMs?: number; text: string; source?: string; note?: string }) =>
    req<{ lyrics: Lyrics }>('PUT', '/api/v1/lyrics', g),
  retryLyrics: (s: { session?: string; title: string; artist?: string; album?: string; durationMs?: number }) =>
    req<{ lyrics?: Lyrics | null; state: 'found' | 'none' }>('POST', '/api/v1/lyrics/retry', s),
  listening: () => req<{ available: boolean; job?: Listening | null }>('GET', '/api/v1/lyrics/listen'),
  listen: (s: ListenSong) => req<{ job: Listening }>('POST', '/api/v1/lyrics/listen', s),
  stopListening: () => req<void>('DELETE', '/api/v1/lyrics/listen'),
  dropOwn: (s: OwnSong) => req<void>('DELETE', '/api/v1/lyrics', { title: s.title, artist: s.artist, durationMs: s.durationMs }),
  tokens: () => req<Token[]>('GET', '/api/v1/tokens'),
  newToken: (name: string) => req<{ token: string }>('POST', '/api/v1/tokens', { name }),
  removeToken: (id: number) => req<void>('DELETE', `/api/v1/tokens/${id}`),
}

// keyedArt makes the covers lirik serves the public page carry its keys,
// since an image is fetched without the page's script.
const keyedArt = (tracks: SearchTrack[], k: string, c: string) => {
  const keys = q({ k, c })
  return keys ? tracks.map((t) => (t.art?.startsWith(NOW_PLAYING + '/art/') ? { ...t, art: t.art + keys } : t)) : tracks
}

export const playerApi = {
  get: () => req<PlayerView>('GET', '/api/v1/player'),
  refresh: () => req<void>('POST', '/api/v1/player/refresh', {}),
  control: (session: string, c: MediaCommand) => req<void>('POST', '/api/v1/player/control', { session, ...c }),
  share: () => req<PlayerShare>('GET', '/api/v1/share'),
  setShare: (r: { passcode?: string; controlPasscode?: string; screenPasscode?: string }) => req<PlayerShare>('PUT', '/api/v1/share', r),
  stopShare: () => req<void>('DELETE', '/api/v1/share'),
  invite: () => req<{ key: string; publicUrl: string }>('GET', '/api/v1/share/invite'),
  unlockShared: (passcode: string) => req<{ key: string; control?: string }>('POST', `${NOW_PLAYING}/unlock`, { passcode }),
  controlShared: (control: string, c: MediaCommand) => req<void>('POST', `${NOW_PLAYING}/control`, { control, ...c }),
  flag: ((session, f) => (f ? req<void>('POST', '/api/v1/lyrics/list', { session, ...f }) : req<void>('DELETE', '/api/v1/lyrics/list', { session }))) as FlagLyrics,
  makeExtras: ((session) => req<void>('POST', '/api/v1/lyrics/extras', { session })) as MakeExtras,
  makeExtrasShared: (k: string, c: string): MakeExtras => () => req<void>('POST', `${NOW_PLAYING}/extras`, { k, c }),
  flagShared: (control: string): FlagLyrics => (_, f) => req<void>('POST', `${NOW_PLAYING}/flag`, f ? { control, ...f } : { control, clear: true }),
  search: (query: string, limit = 10) => req<{ tracks: SearchTrack[] }>('GET', '/api/v1/player/search' + q({ q: query, limit: String(limit) })).then((r) => r.tracks),
  queue: () => req<{ tracks: SearchTrack[] }>('GET', '/api/v1/player/queue').then((r) => r.tracks),
  enqueue: (uri: string) => req<void>('POST', '/api/v1/player/queue', { uri }),
  webToken: () => req<{ token: string; expires: string }>('GET', '/api/v1/player/web-token'),
  transfer: (deviceId: string, play = true) => req<void>('POST', '/api/v1/player/transfer', { deviceId, play }),
  searchShared: (k: string, c: string) => (query: string, limit = 10) =>
    req<{ tracks: SearchTrack[] }>('GET', `${NOW_PLAYING}/search` + q({ k, c, q: query, limit: String(limit) })).then((r) => keyedArt(r.tracks, k, c)),
  queueShared: (k: string, c: string) => () =>
    req<{ tracks: SearchTrack[] }>('GET', `${NOW_PLAYING}/queue` + q({ k, c })).then((r) => keyedArt(r.tracks, k, c)),
  webTokenShared: (c: string) => req<{ token: string; expires: string }>('POST', `${NOW_PLAYING}/web-token`, { c }),
  transferShared: (c: string, deviceId: string, play = true) => req<void>('POST', `${NOW_PLAYING}/transfer`, { c, deviceId, play }),
  enqueueShared: (k: string, c: string) => (uri: string) => req<void>('POST', `${NOW_PLAYING}/queue`, { k, c, uri }),
}
