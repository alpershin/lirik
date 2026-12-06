/**
 * One tab as a session of lirik's report hook, or null when the video
 * is not a song (or not known yet): Now playing is for music. A song carries
 * its lyrics, shifted by the user's offset for this video, or an empty list
 * for none; an ad before a song goes as an ad.
 */
export function report(tabId, s, r, offsetMs, device) {
  const music = s.site === 'music'
  const link = `https://${music ? 'music' : 'www'}.youtube.com/watch?v=${s.videoId}`
  const base = {
    id: `tab-${tabId}`,
    player: music ? 'YouTube Music' : 'YouTube',
    device,
    deviceKind: 'computer',
    playing: s.playing,
    positionMs: s.positionMs,
    at: new Date(s.at).toISOString(),
    can: s.can ?? [],
    ...(s.volume != null && { volume: s.volume }),
  }
  if (!r?.song) return null
  if (s.ad) return { ...base, track: { id: `ad-${s.videoId}`, kind: 'ad', title: 'Ad', durationMs: s.durationMs } }
  const art = r.song.art || `https://i.ytimg.com/vi/${s.videoId}/hqdefault.jpg`
  const { title, artists, album } = r.song
  return {
    ...base,
    track: { id: s.videoId, title, artists, album, durationMs: s.durationMs, art, link },
    lyrics: r.lyrics ? shift(r.lyrics, offsetMs) : { synced: false, lines: [] },
  }
}

export function shift(lyrics, offsetMs) {
  if (!offsetMs || !lyrics.synced) return lyrics
  return { ...lyrics, lines: lyrics.lines.map(l => ({ ...l, at: Math.max(0, l.at + offsetMs) })) }
}
