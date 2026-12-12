// artColors reads a picture (same origin) and answers its mood: a deep base
// for the backdrop and a lively accent bright enough to read on it.
export interface ArtColors {
  base: string
  accent: string
}

const cache = new Map<string, Promise<ArtColors | undefined>>()

export function artColors(src: string): Promise<ArtColors | undefined> {
  let p = cache.get(src)
  if (!p) {
    p = read(src).then((res) => {
      if (!res) cache.delete(src)
      return res
    })
    cache.set(src, p)
    if (cache.size > 12) cache.delete(cache.keys().next().value!)
  }
  return p
}

function read(src: string): Promise<ArtColors | undefined> {
  return new Promise((resolve) => {
    const img = new Image()
    img.decoding = 'async'
    const cleanup = () => {
      img.onload = null
      img.onerror = null
      img.src = ''
    }
    img.onload = () => {
      const c = document.createElement('canvas')
      try {
        const n = 24
        c.width = c.height = n
        const g = c.getContext('2d', { willReadFrequently: true })
        if (!g) return resolve(undefined)
        g.drawImage(img, 0, 0, n, n)
        resolve(pick(g.getImageData(0, 0, n, n).data))
      } catch {
        resolve(undefined)
      } finally {
        c.width = c.height = 0
        cleanup()
      }
    }
    img.onerror = () => {
      cleanup()
      resolve(undefined)
    }
    img.src = src
  })
}

function pick(d: Uint8ClampedArray): ArtColors {
  let r = 0
  let g = 0
  let b = 0
  let best = { s: -1, h: 0, l: 0.6 }
  const px = d.length / 4
  for (let i = 0; i < d.length; i += 4) {
    r += d[i]
    g += d[i + 1]
    b += d[i + 2]
    const [h, s, l] = hsl(d[i], d[i + 1], d[i + 2])
    const score = s * (1 - Math.abs(l - 0.55) * 1.6)
    if (score > best.s) best = { s: score, h, l }
  }
  const [h, s] = hsl(r / px, g / px, b / px)
  const vivid = best.s > 0.12
  return {
    base: `hsl(${Math.round(h)} ${Math.round(Math.min(s, 0.55) * 100)}% 14%)`,
    accent: vivid ? `hsl(${Math.round(best.h)} ${Math.round(Math.max(best.s, 0.55) * 100)}% 68%)` : 'hsl(0 0% 92%)',
  }
}

function hsl(r: number, g: number, b: number): [number, number, number] {
  r /= 255
  g /= 255
  b /= 255
  const max = Math.max(r, g, b)
  const min = Math.min(r, g, b)
  const l = (max + min) / 2
  if (max === min) return [0, 0, l]
  const d = max - min
  const s = l > 0.5 ? d / (2 - max - min) : d / (max + min)
  const h = max === r ? (g - b) / d + (g < b ? 6 : 0) : max === g ? (b - r) / d + 2 : (r - g) / d + 4
  return [h * 60, s, l]
}
