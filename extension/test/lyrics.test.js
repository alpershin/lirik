import assert from 'node:assert/strict'
import { test } from 'node:test'
import { choose, findLyrics, parseLRC } from '../lyrics.js'
import { report, shift } from '../report.js'

test('LRC with several stamps, word stamps and an offset', () => {
  const lines = parseLRC('[offset:+500]\n[00:01.50][00:10.00]Hello <00:02.00>there\n[00:05.2]Next\nno stamp')
  assert.deepEqual(lines, [{ at: 1000, text: 'Hello there' }, { at: 4700, text: 'Next' }, { at: 9500, text: 'Hello there' }])
})

const rec = (duration, synced = true, extra = {}) => ({
  trackName: 'A Song', artistName: 'One', duration,
  syncedLyrics: synced ? `[00:0${duration % 10}.00]line` : null, plainLyrics: 'line', ...extra,
})

test('a record timed to the video wins over one timed to the album', () => {
  const song = { title: 'A Song', artists: ['One'], audioMs: 229000 }
  const got = choose([rec(229), rec(282), rec(240)], song, 282000)
  assert.equal(got.lines[0].at, 2000)
})

test('the album length is next, then the closest within 15 s, synced first', () => {
  const song = { title: 'A Song', artists: ['One'], audioMs: 229000 }
  assert.equal(choose([rec(240), rec(229)], song, 282000).lines[0].at, 9000)
  assert.equal(choose([rec(236, false), rec(240)], song, 282000).synced, true)
  assert.equal(choose([rec(300)], song, 282000), null)
})

test('other songs and other artists are not taken', () => {
  const song = { title: 'A Song', artists: ['One'] }
  assert.equal(choose([rec(200, true, { artistName: 'Two' })], song, 200000), null)
  assert.equal(choose([rec(200, true, { trackName: 'Different' })], song, 200000), null)
})

test('instrumentals say so', () => {
  const got = choose([rec(200, false, { instrumental: true, plainLyrics: null })], { title: 'A Song', artists: ['One'] }, 200000)
  assert.deepEqual(got, { synced: false, instrumental: true, lines: [], source: 'LRCLIB', match: "search, the video's length" })
})

test('the lyrics name the record they came from and the length it matched', () => {
  const got = choose([rec(229, true, { id: 42 })], { title: 'A Song', artists: ['One'], audioMs: 229000 }, 282000)
  assert.equal(got.url, 'https://lrclib.net/api/get/42')
  assert.equal(got.record, '#42 · One, A Song, 3:49')
  assert.equal(got.match, "search, the recording's length")
})

test('lookups fall back from title and artist to a free search', async () => {
  const asked = []
  const fetch = async url => {
    asked.push(new URL(url).searchParams.toString())
    return { ok: true, json: async () => (asked.length === 1 ? [] : [rec(200)]) }
  }
  const got = await findLyrics({ title: 'A Song (feat. Two)', artists: ['One'] }, 200000, fetch)
  assert.ok(got.synced)
  assert.deepEqual(asked, ['track_name=A+Song&artist_name=One', 'q=One+A+Song'])
})

const state = { site: 'web', videoId: 'vid1', title: 'One - A Song (Official Video)', author: 'OneVEVO', durationMs: 282000, positionMs: 1000, playing: true, ad: false, at: Date.UTC(2026, 0, 1) }

test('a song is reported with its lyrics, shifted by the offset', () => {
  const r = { song: { title: 'A Song', artists: ['One'], album: 'The Album', art: 'https://art.example.com/a' }, lyrics: { synced: true, lines: [{ at: 1000, text: 'x' }], source: 'LRCLIB' } }
  const s = report(3, state, r, 500, 'Chrome on Mac')
  assert.equal(s.id, 'tab-3')
  assert.equal(s.at, '2026-01-01T00:00:00.000Z')
  assert.deepEqual(s.track, { id: 'vid1', title: 'A Song', artists: ['One'], album: 'The Album', durationMs: 282000, art: 'https://art.example.com/a', link: 'https://www.youtube.com/watch?v=vid1' })
  assert.equal(s.lyrics.lines[0].at, 1500)
  assert.deepEqual(report(3, { ...state, can: ['play', 'pause'], volume: 0 }, r, 0, 'x'), { ...report(3, state, r, 0, 'x'), can: ['play', 'pause'], volume: 0 })
  assert.deepEqual(report(3, state, { ...r, lyrics: null }, 0, 'x').lyrics, { synced: false, lines: [] })
})

test('a video that is not a song is not reported, nor an ad before it', () => {
  assert.equal(report(3, state, { song: null }, 0, 'x'), null)
  assert.equal(report(3, state, undefined, 0, 'x'), null)
  assert.equal(report(3, { ...state, ad: true }, { song: null }, 0, 'x'), null)
  assert.equal(report(3, { ...state, ad: true }, { song: { title: 'A Song', artists: ['One'] } }, 0, 'x').track.kind, 'ad')
})

test('plain lyrics are never shifted', () => {
  const plain = { synced: false, lines: [{ at: 0, text: 'x' }] }
  assert.equal(shift(plain, 500), plain)
})
