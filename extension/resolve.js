import { artistSide, fromSides, songOf, withAudio } from './identify.js'
import { findLyrics } from './lyrics.js'

/**
 * The song a video plays and its lyrics. `retry` is set when a lookup
 * failed rather than found nothing, so the answer is not worth keeping long.
 */
export async function resolve(video, yt, fetch = globalThis.fetch) {
  let retry = false
  const soft = p => p.catch(() => { retry = true; return null })
  const [music, card] = await Promise.all([
    soft(yt.musicNext(video.videoId)),
    video.site === 'music' ? null : soft(yt.musicCard(video.videoId)),
  ])
  let song = songOf({ video, music, card })
  if (!song) return { song: null, lyrics: null, retry }
  let results = null
  if (song.sides) {
    results = await soft(yt.songs(song.sides.join(' ')))
    song = fromSides(song, artistSide(song.sides, { results: results ?? [] }))
  }
  if (!song.audioMs || !song.art) {
    results ??= await soft(yt.songs([song.artists[0], song.title].filter(Boolean).join(' ')))
    song = withAudio(song, results ?? [])
  }
  let lyrics = await soft(findLyrics(song, video.durationMs, fetch))
  if (!lyrics && music?.lyricsId) {
    const plain = await soft(yt.musicLyrics(music.lyricsId))
    if (plain) lyrics = { synced: false, lines: plain.lines.map(text => ({ at: 0, text })), source: plain.source || 'YouTube Music' }
  }
  return { song, lyrics, retry }
}
