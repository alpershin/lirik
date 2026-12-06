import { shift } from './report.js'

/**
 * What the YouTube page shows for a tab, or null when its video is not a
 * song. While a video YouTube files under Music is being identified it shows
 * the video as it is, waiting; once known, the song. lirik's lyrics win when
 * lirik has its own for the video (given by hand, or its own lookup);
 * otherwise the extension's. The user's offset for the video (set in the
 * popup) moves either. flag is the user's open flag on the song's lyrics in
 * lirik, null without one.
 */
export function stageView({ s, r, local, offsetMs = 0, echo, lirik, overlay, looking = false }) {
  const fresh = echo?.trackId === s.videoId ? echo : null
  const base = { videoId: s.videoId, site: s.site, ad: Boolean(s.ad), can: s.can ?? [], offsetMs, lirik, overlay, finding: looking, flag: null }
  const thumb = `https://i.ytimg.com/vi/${s.videoId}/hqdefault.jpg`
  if (!r?.song) {
    if (!looking || (s.site !== 'music' && s.category !== 'Music')) return null
    return {
      ...base,
      song: { title: s.title, artists: s.author ? [s.author] : [], album: '', via: '', art: thumb },
      lyrics: null, lyricsState: 'looking', artColor: null,
    }
  }
  const fromlirik = Boolean(fresh?.lyrics && fresh.lyrics.origin !== 'player')
  let lyrics = fromlirik ? shift(fresh.lyrics, offsetMs) : local
  if (lyrics && !lyrics.instrumental && !lyrics.lines?.some(l => l.text.trim())) lyrics = null
  const { title, artists, album, via } = r.song
  return {
    ...base,
    song: { title, artists, album: album || '', via, art: r.song.art || thumb },
    lyrics: lyrics && { ...lyrics, origin: fromlirik ? lyrics.origin : 'extension' },
    lyricsState: lyrics ? 'found' : looking || fresh?.lyricsState === 'looking' ? 'looking' : 'none',
    artColor: fresh?.artColor || null,
    flag: fresh?.lyricsFlag ?? null,
  }
}
