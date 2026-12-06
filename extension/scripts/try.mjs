// Resolves real videos against the live services: node scripts/try.mjs [videoId title author seconds category]...
import { resolve } from '../resolve.js'
import { youtube } from '../youtube.js'

const samples = [
  ['kJQP7kiw5Fk', 'Luis Fonsi - Despacito ft. Daddy Yankee', 'LuisFonsiVEVO', 282, 'Music'],
  ['dQw4w9WgXcQ', 'Rick Astley - Never Gonna Give You Up (Official Music Video)', 'Rick Astley', 213, 'Music'],
  ['fJ9rUzIMcZQ', 'Queen – Bohemian Rhapsody (Official Video Remastered)', 'Queen Official', 359, 'Music'],
  ['jNQXAC9IVRw', 'Me at the zoo', 'jawed', 19, 'Film & Animation'],
]
const args = process.argv.slice(2)
const videos = args.length ? [args] : samples
const yt = youtube()
for (const [videoId, title, author, s, category = 'Music'] of videos) {
  const t0 = Date.now()
  const { song, lyrics, retry } = await resolve({ videoId, title, author, durationMs: Number(s) * 1000, category }, yt)
  console.log(`${videoId} ${title} (${Date.now() - t0} ms)`)
  console.log('  song  ', JSON.stringify(song))
  console.log('  lyrics', lyrics ? `${lyrics.synced ? 'synced' : 'plain'} ${lyrics.lines.length} lines from ${lyrics.source}, first at ${lyrics.lines.find(l => l.text)?.at} ms` : 'none', retry ? '(retry)' : '')
}
