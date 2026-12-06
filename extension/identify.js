// Title parsing follows Web Scrobbler's YouTube connector and metadata-filter
// (MIT, https://github.com/web-scrobbler/web-scrobbler).

const separators = [' -- ', '--', ' ~ ', ' - ', ' \u2013 ', ' \u2014 ', ' // ', ' -', ' \u2013', ' \u2014', '- ', '\u2013 ', '\u2014 ', ':', '|', '///', '/', '~']

const titlePatterns = [
  { re: /(.+?)([\s:\u2014-])+\s*"(.+?)"/, artist: 1, track: 3 },
  { re: /(.+?)[『｢「](.+?)[」｣』]/, artist: 1, track: 2 },
  { re: /(\w[\s\w]*?)\s+\([^)]*\s*by\s*([^)]+)+\)/, artist: 2, track: 1 },
]

const youtubeJunk = [
  [/\*+\s?\S+\s?\*+$/, ''],
  [/\[[^\]]+\]/g, ''],
  [/【[^】]+】/g, ''],
  [/（[^）]+）/g, ''],
  [/\([^)]*version\)$/i, ''],
  [/\.(avi|wmv|mpg|mpeg|flv|mp4)$/i, ''],
  [/\(.*lyrics?\s*(video)?\)/i, ''],
  [/\((of+icial\s*)?(track\s*)?stream\)/i, ''],
  [/\((of+icial\s*)?(track\s*)?visuali[sz]er\)/i, ''],
  [/\((of+icial\s*)?((music|hd|4k|lyric)\s*)?(video|audio)\)/i, ''],
  [/-\s(of+icial\s*)?(music\s*)?(video|audio)$/i, ''],
  [/\(.*?original\s*(video|song)\)/i, ''],
  [/\(.*Album\sTrack\)/i, ''],
  [/\(\s*of+icial\s*\)/i, ''],
  [/\(\s*[0-9]{4}\s*\)/i, ''],
  [/\(\s*(HD|HQ|4K)\s*\)$/, ''],
  [/\s(HD|HQ|4K)\s?$/, ''],
  [/(vid[\u00E9e]o)?\s?clip\sof+ici[ae]l/i, ''],
  [/of+iziel+es\s*video/i, ''],
  [/vid[\u00E9e]o\s?clip/i, ''],
  [/\((resmi|official)\s*(klip|video)\)/i, ''],
  [/\s(resmi\s*)?klip$/i, ''],
  [/\(\s*(sözleri|lyrics|letra)\s*\)/i, ''],
  [/full\s*album/i, ''],
  [/\|.*$/, ''],
  [/^(|.*\s)"(.{5,})"(\s.*|)$/, '$2'],
  [/^(|.*\s)'(.{5,})'(\s.*|)$/, '$2'],
  [/\(\s*\)/g, ''],
  [/^[/,:;~\s"-]+/, ''],
  [/[/,:;~\s"-]+$/, ''],
  [/\s{2,}/g, ' '],
]

const edition = [
  /\s[([](feat\.?|ft\.?|with)\s[^)\]]*[)\]]/gi,
  /\s[([][^)\]]*\bremaster(ed)?\b[^)\]]*[)\]]$/i,
  /\s-\s[^-]*\bremaster(ed)?\b.*$/i,
  /\s[([](album|lp|single|radio|video|original|mono|stereo|deluxe|extended)\s(version|edit|mix|edition)[)\]]$/i,
  /\s-\s(\d{4}\s)?(remaster(ed)?|single version|radio edit|mono|stereo)(\s\d{4})?$/i,
  /\s[([]\d+"\s(mix|version)[)\]]$/i,
]

function filterTrack(s) {
  for (const [re, to] of youtubeJunk) s = s.replace(re, to)
  return s.trim()
}

/** A song title without the edition or featured artists, as lyrics sites file it. */
export function cleanTitle(s) {
  let t = s
  for (const re of edition) t = t.replace(re, '')
  return t.trim() || s
}

function split(s) {
  for (const sep of separators) {
    const i = s.indexOf(sep)
    if (i > 0) return { artist: s.slice(0, i).trim(), track: s.slice(i + sep.length).trim(), either: true }
  }
  return null
}

/** The channel as an artist: "Name - Topic" and "NameVEVO" are the artist's own. */
export function channelArtist(channel) {
  if (!channel) return ''
  const topic = channel.match(/^(.+?)\s+-\s+Topic$/)
  if (topic) return topic[1]
  return channel.replace(/\s*(VEVO|Official|Resmi)$/i, '').trim()
}

/**
 * Artist and track out of a video title, falling back to the channel for the artist.
 * `either` is set when a bare separator split it: "A - B" is as often track - artist.
 */
export function parseTitle(videoTitle, channel = '') {
  const t = videoTitle
    .replace(/^((\[[^\]]+\])|(【[^】]+】))\s*-*\s*/i, '')
    .replace(/^\s*([a-zA-Z]{1,2}|[0-9]{1,2})[1-9]?\.\s+/i, '')
    .replace(/-\s*([「【『])/, '$1')
    .replace(/[(［【][^(［【]*?((Music Video)|(MV)|(PV)).*?[】］)]/i, '')
    .replace(/((?:Music Video)|MV|PV)([「［【『』】］」])/i, '$2')
    .replace(/\s+(MV|PV)$/i, '')
  let found = null
  for (const p of titlePatterns) {
    const m = p.re.exec(t)
    if (m) { found = { artist: m[p.artist], track: m[p.track] }; break }
  }
  found ??= split(t)
  if (!found) {
    const m = /(.+?)【(.+?)】/.exec(t)
    if (m) found = { artist: m[1], track: m[2] }
  }
  const artist = found ? filterTrack(found.artist) : ''
  const track = filterTrack(found ? found.track : t)
  const p = { artist: artist || channelArtist(channel), track: track || videoTitle }
  if (found?.either && artist && track) p.either = true
  return p
}

const namedIn = (lines, re, side) => lines.some(l => { const m = l.match(re); return m && sameArtist([side], m[1]) })
const artistLine = /^\s*(?:artist|singer|vocals?|performed by|sung by|song by|music by|by)\s*:?\s+(.+)$/i
const trackLine = /^\s*(?:song|track|title|song title)\s*:\s*(.+)$/i

/**
 * Which of a title's two sides is the artist: 0, 1, or -1 when nothing tells.
 * The channel naming one side, then YouTube Music having one side as a song by
 * the other, then the description naming one side as the artist or the song.
 */
export function artistSide(sides, { channel = '', description = '', results = [] } = {}) {
  const decide = hits => hits[0] === hits[1] ? -1 : hits.indexOf(true)
  const ch = channelArtist(channel)
  const byChannel = decide(sides.map(s => sameArtist([s], ch)))
  if (byChannel >= 0) return byChannel
  const bySearch = decide(sides.map((s, i) => results.some(r => sameArtist(r.artists, s) && sameTitle(r.title, sides[1 - i]))))
  if (bySearch >= 0) return bySearch
  const lines = description.split('\n')
  const byArtist = decide(sides.map(s => namedIn(lines, artistLine, s)))
  if (byArtist >= 0) return byArtist
  const byTrack = decide(sides.map(s => namedIn(lines, trackLine, s)))
  return byTrack >= 0 ? 1 - byTrack : -1
}

/**
 * The song out of the title's two sides once one is known to be the artist; while
 * neither is, the title stays whole with no artist rather than a guess.
 */
export function fromSides(song, i) {
  const { sides, ...rest } = song
  if (i < 0) return { ...rest, title: sides.join(' - '), artists: [], sides }
  return { ...rest, title: cleanTitle(sides[1 - i]), artists: [sides[i]] }
}

/** "Provided to YouTube by ..." descriptions of auto-generated (Topic) videos. */
export function parseDescription(desc) {
  if (!desc || !(desc.startsWith('Provided to YouTube') || desc.trimEnd().endsWith('Auto-generated by YouTube.'))) return null
  const lines = desc.split('\n').filter(l => l && !l.startsWith('Provided to YouTube'))
  const [track, ...artists] = (lines[0] ?? '').split(' · ')
  if (!track) return null
  return { title: track.trim(), artists: artists.map(a => a.trim()).filter(Boolean), album: lines[1]?.trim() || '' }
}

const text = r => (r?.runs ?? []).map(x => x.text).join('')
const pageType = run => run.navigationEndpoint?.browseEndpoint?.browseEndpointContextSupportedConfigs?.browseEndpointContextMusicConfig?.pageType

function bylineParts(runs = []) {
  const artists = runs.filter(r => pageType(r) === 'MUSIC_PAGE_TYPE_ARTIST').map(r => r.text)
  const album = runs.find(r => pageType(r) === 'MUSIC_PAGE_TYPE_ALBUM')?.text ?? ''
  if (!artists.length) {
    const first = runs.map(r => r.text).join('').split(' • ')[0]
    if (first) artists.push(...first.split(/\s*(?:,|&)\s*/).filter(Boolean))
  }
  return { artists, album }
}

const clock = s => s?.split(':').reduce((a, n) => a * 60 + Number(n), 0) * 1000 || 0

/** What YouTube Music knows of a video: its music type, song, artists, album and lyrics id. */
export function parseMusicNext(json, videoId) {
  const tabs = json?.contents?.singleColumnMusicWatchNextResultsRenderer?.tabbedRenderer?.watchNextTabbedResultsRenderer?.tabs ?? []
  const items = tabs[0]?.tabRenderer?.content?.musicQueueRenderer?.content?.playlistPanelRenderer?.contents ?? []
  const rows = items.map(i => i.playlistPanelVideoRenderer ?? i.playlistPanelVideoWrapperRenderer?.primaryRenderer?.playlistPanelVideoRenderer).filter(Boolean)
  const v = rows.find(r => r.videoId === videoId) ?? rows[0]
  if (!v) return null
  const lyricsTab = tabs.map(t => t.tabRenderer?.endpoint?.browseEndpoint).find(e => e?.browseEndpointContextSupportedConfigs?.browseEndpointContextMusicConfig?.pageType === 'MUSIC_PAGE_TYPE_TRACK_LYRICS')
  return {
    type: v.navigationEndpoint?.watchEndpoint?.watchEndpointMusicSupportedConfigs?.watchEndpointMusicConfig?.musicVideoType ?? '',
    title: text(v.title),
    ...bylineParts(v.longBylineText?.runs),
    durationMs: clock(text(v.lengthText)),
    lyricsId: lyricsTab?.browseId ?? '',
  }
}

function collect(json, key) {
  const out = []
  const walk = o => {
    if (!o || typeof o !== 'object') return
    if (o[key]) return void out.push(o[key])
    for (const v of Object.values(o)) walk(v)
  }
  walk(json)
  return out
}

/** YouTube Music's song search results: the audio tracks with album, length and square art. */
export function parseSongSearch(json) {
  return collect(json, 'musicResponsiveListItemRenderer').map(r => {
    const cols = r.flexColumns?.map(c => c.musicResponsiveListItemFlexColumnRenderer?.text?.runs ?? []) ?? []
    const runs = cols[1] ?? []
    return {
      videoId: r.playlistItemData?.videoId ?? '',
      title: (cols[0] ?? []).map(x => x.text).join(''),
      ...bylineParts(runs),
      durationMs: clock(runs.at(-1)?.text?.match(/^\d+(:\d+)+$/)?.[0]),
      art: bigArt(r.thumbnail?.musicThumbnailRenderer?.thumbnail?.thumbnails?.at(-1)?.url ?? ''),
    }
  }).filter(s => s.title)
}

/** The "Music" card YouTube puts in a video's description: song, artist, album and the album's art. */
export function parseMusicCard(json) {
  const music = collect(json, 'horizontalCardListRenderer').filter(s => s.header?.richListHeaderRenderer?.title?.simpleText === 'Music')
  const cards = music.flatMap(s => collect(s, 'videoAttributeViewModel')).filter(c => c.title && c.subtitle)
  const songs = [...new Map(cards.map(c => [c.title + '\x1f' + c.subtitle, c])).values()]
  if (songs.length !== 1) return null
  const c = songs[0]
  return {
    title: c.title,
    artists: c.subtitle.split(/\s*(?:,|&)\s*/).filter(Boolean),
    album: c.secondarySubtitle?.content ?? '',
    art: bigArt(c.image?.sources?.at(-1)?.url ?? ''),
  }
}

/** The lines of YouTube Music's own (untimed) lyrics. */
export function parseMusicLyrics(json) {
  const shelf = collect(json, 'musicDescriptionShelfRenderer')[0]
  const body = text(shelf?.description)
  if (!body) return null
  return { lines: body.split('\n').map(t => t.trim()), source: text(shelf.footer) }
}

function bigArt(url) {
  if (!/googleusercontent\.com/.test(url)) return url
  return url.replace(/=[a-z]\d+.*$/, '') + '=w544-h544'
}

export function fold(s) {
  return (s ?? '').toLocaleLowerCase('en').replace(/ı/g, 'i').normalize('NFKD').replace(/\p{M}/gu, '').replace(/[^\p{L}\p{N}]+/gu, ' ').trim()
}

const within = (part, whole) => ` ${whole} `.includes(` ${part} `)

export function sameTitle(a, b) {
  const x = fold(cleanTitle(a)), y = fold(cleanTitle(b))
  if (!x || !y) return false
  const [s, l] = x.length < y.length ? [x, y] : [y, x]
  return within(s, l) && s.length / l.length >= 0.6
}

export function sameArtist(artists, name) {
  const n = fold(name)
  return Boolean(n) && artists.some(a => { const f = fold(a); return f && (within(f, n) || within(n, f)) })
}

const musicTypes = ['MUSIC_VIDEO_TYPE_OMV', 'MUSIC_VIDEO_TYPE_ATV', 'MUSIC_VIDEO_TYPE_OFFICIAL_SOURCE_MUSIC']

/** Whether YouTube Music files the video as a song (an official video or an audio track). */
export const isMusic = music => musicTypes.includes(music?.type)

/**
 * The song a video plays, from the strongest signal down: YouTube Music's own
 * entry for it, the description's Music card, an auto-generated description,
 * and last the title and channel, but only when YouTube files it under Music.
 * Answers null when the video is not a song.
 */
export function songOf({ video, music, card }) {
  let song = null
  if (isMusic(music) && music.title) song = { title: music.title, artists: music.artists, album: music.album, via: 'YouTube Music' }
  if (card) {
    song ??= { title: card.title, artists: card.artists, album: card.album, via: 'Music card' }
    song.album ||= card.album
    song.art = card.art
  }
  if (!song) {
    const d = parseDescription(video.description)
    if (d) song = { ...d, via: 'description' }
  }
  if (!song && (video.category === 'Music' || video.site === 'music')) {
    const p = parseTitle(video.title, video.author)
    if (p.either) {
      const sides = [p.artist, p.track]
      return fromSides({ album: '', via: 'title', sides }, artistSide(sides, { channel: video.author, description: video.description }))
    }
    song = { title: p.track, artists: p.artist ? [p.artist] : [], album: '', via: 'title' }
  }
  if (!song) return null
  song.title = cleanTitle(song.title)
  if (music?.type === 'MUSIC_VIDEO_TYPE_ATV') song.audioMs = music.durationMs
  return song
}

/** The song's audio track among YouTube Music's song results, for the album, the album's length and the cover. */
export function withAudio(song, results) {
  const audio = results.find(s => sameTitle(s.title, song.title) && (!song.artists.length || s.artists.some(a => sameArtist(song.artists, a))))
  if (!audio) return song
  return {
    ...song,
    artists: song.artists.length ? song.artists : audio.artists,
    album: song.album || audio.album,
    art: song.art || audio.art,
    audioMs: song.audioMs || audio.durationMs,
  }
}
