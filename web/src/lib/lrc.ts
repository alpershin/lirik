import type { Lyrics } from './api'

// StudioLine is a line of lyrics being synced: its words and, once tagged,
// when it starts, in ms.
export interface StudioLine {
  text: string
  at?: number
}

const STAMP = /^\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]/
const META = /^\[[a-z#]+:.*\]$/i

// stamp is ms as an LRC time stamp, [mm:ss.xx].
export function stamp(ms: number): string {
  const cs = Math.max(0, Math.round(ms / 10))
  const m = Math.floor(cs / 6000)
  const s = Math.floor((cs % 6000) / 100)
  return `[${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}.${String(cs % 100).padStart(2, '0')}]`
}

// readText splits what was pasted or typed into lines to sync: blank lines
// and LRC tags ([ar:], [ti:]…) go, and a line's leading time stamp becomes
// its time, so synced lyrics can be fine-tuned rather than tapped again.
export function readText(text: string): StudioLine[] {
  const out: StudioLine[] = []
  for (const raw of text.split(/\r?\n/)) {
    let line = raw.trim()
    if (!line || META.test(line)) continue
    let at: number | undefined
    for (let m = STAMP.exec(line); m; m = STAMP.exec(line)) {
      const frac = m[3] ?? '0'
      at ??= Number(m[1]) * 60_000 + Number(m[2]) * 1000 + Number(frac.padEnd(3, '0'))
      line = line.slice(m[0].length).trimStart()
    }
    if (line || at !== undefined) out.push({ text: line, at })
  }
  return out
}

// writeLRC is the lines as LRC; untagged lines are left out.
export function writeLRC(lines: StudioLine[]): string {
  return lines
    .filter((l) => l.at !== undefined)
    .map((l) => stamp(l.at!) + l.text)
    .join('\n')
}

// textOf is lyrics as text to edit: LRC when they are synced.
export function textOf(l?: Lyrics): string {
  if (!l || l.instrumental) return ''
  return l.lines.map((x) => (l.synced ? stamp(x.at) + x.text : x.text)).join('\n')
}
