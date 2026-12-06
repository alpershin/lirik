import assert from 'node:assert/strict'
import { test } from 'node:test'
import { stageView } from '../stage-view.js'
import '../stage-lines.js'

const { lineAt } = globalThis.lirikLines

const tab = { videoId: 'v1', site: 'web', ad: false, can: ['seek'] }
const found = { song: { title: 'Song', artists: ['Band'], album: 'LP', via: 'YouTube Music', art: '' } }
const ours = { synced: true, lines: [{ at: 1000, text: 'ours' }], source: 'LRCLIB' }

test('not a song shows nothing', () => {
  assert.equal(stageView({ s: tab, r: { song: null }, local: null }), null)
  assert.equal(stageView({ s: tab, r: undefined, local: null }), null)
})

test("lirik's own lyrics win over the extension's, and the offset moves them on the page", () => {
  const echo = { id: 'tab-1', trackId: 'v1', lyricsState: 'found', artColor: '#123456', lyrics: { synced: true, lines: [{ at: 2000, text: 'given' }], origin: 'manual' } }
  const v = stageView({ s: tab, r: found, local: ours, offsetMs: 500, echo, lirik: { ok: true }, overlay: true })
  assert.equal(v.lyrics.lines[0].text, 'given')
  assert.equal(v.lyrics.lines[0].at, 2500)
  assert.equal(v.lyrics.origin, 'manual')

  assert.equal(v.artColor, '#123456')
  assert.equal(v.song.art, 'https://i.ytimg.com/vi/v1/hqdefault.jpg')
})

test("lirik echoing the extension's own lyrics shows the extension's", () => {
  const echo = { id: 'tab-1', trackId: 'v1', lyricsState: 'found', lyrics: { ...ours, origin: 'player' } }
  const v = stageView({ s: tab, r: found, local: ours, offsetMs: 0, echo, lirik: null, overlay: true })
  assert.equal(v.lyrics.origin, 'extension')

})

test("the song's flag in lirik shows, never the one for the video before", () => {
  const flag = { id: 3, problem: 'timing', at: '2026-01-01T00:00:00Z' }
  assert.deepEqual(stageView({ s: tab, r: found, local: ours, echo: { trackId: 'v1', lyricsFlag: flag } }).flag, flag)
  assert.equal(stageView({ s: tab, r: found, local: ours, echo: { trackId: 'v0', lyricsFlag: flag } }).flag, null)
  assert.equal(stageView({ s: tab, r: found, local: ours }).flag, null)
})

test('an echo for the video before is ignored', () => {
  const echo = { id: 'tab-1', trackId: 'v0', lyricsState: 'found', artColor: '#000000', lyrics: { synced: false, lines: [{ at: 0, text: 'old' }], origin: 'manual' } }
  const v = stageView({ s: tab, r: found, local: null, offsetMs: 0, echo, lirik: null, overlay: true })
  assert.equal(v.lyrics, null)
  assert.equal(v.lyricsState, 'none')
  assert.equal(v.artColor, null)
})

test('lyrics with no words are none, instrumental stays', () => {
  assert.equal(stageView({ s: tab, r: found, local: { synced: true, lines: [{ at: 0, text: ' ' }] } }).lyricsState, 'none')
  assert.equal(stageView({ s: tab, r: found, local: { synced: false, instrumental: true, lines: [] } }).lyricsState, 'found')
})

test('a Music video being identified shows as it is, waiting; another shows nothing', () => {
  const video = { ...tab, title: 'Some Video', author: 'Some Channel', category: 'Music' }
  const v = stageView({ s: video, r: undefined, looking: true })
  assert.equal(v.song.title, 'Some Video')
  assert.deepEqual(v.song.artists, ['Some Channel'])
  assert.equal(v.lyricsState, 'looking')
  assert.equal(v.finding, true)
  assert.equal(stageView({ s: { ...video, category: 'Gaming' }, r: undefined, looking: true }), null)
  assert.equal(stageView({ s: video, r: { song: null }, looking: false }), null)
})

test('looking again keeps what was found on show', () => {
  const v = stageView({ s: tab, r: found, local: ours, looking: true })
  assert.equal(v.lyrics.lines[0].text, 'ours')
  assert.equal(v.finding, true)
})

test('the line at a position', () => {
  const lines = [{ at: 1000 }, { at: 3000 }, { at: 3000 }, { at: 9000 }]
  assert.equal(lineAt(lines, 0), -1)
  assert.equal(lineAt(lines, 1000), 0)
  assert.equal(lineAt(lines, 3500), 2)
  assert.equal(lineAt(lines, 99999), 3)
})

test("lirik's extras of the extension's own lyrics carry over to them by their words", () => {
  const echoed = { synced: true, origin: 'player', extras: { state: 'ready', by: 'm' }, lines: [{ at: 1000, text: 'ours', translation: 'mine', ipa: 'aʊɚz' }] }
  const echo = { id: 'tab-1', trackId: 'v1', lyricsState: 'found', lyrics: echoed }
  const v = stageView({ s: tab, r: found, local: ours, offsetMs: 0, echo, lirik: null, overlay: true, extras: { translation: true }, extrasOn: true })
  assert.equal(v.lyrics.origin, 'extension')
  assert.equal(v.lyrics.extras.state, 'ready')
  assert.equal(v.lyrics.lines[0].translation, 'mine')
  assert.equal(v.lyrics.lines[0].at, 1000)
  assert.deepEqual(v.extras, { translation: true })
  assert.equal(v.extrasOn, true)
})
