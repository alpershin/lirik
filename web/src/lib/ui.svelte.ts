import { load, save } from './local'

export type Theme = 'system' | 'light' | 'dark'

export interface Toast {
  id: number
  text: string
  bad?: boolean
}

export const ui = $state({ toasts: [] as Toast[], theme: load<Theme>('theme', 'system') })

let next = 1

export function toast(text: string, o: { bad?: boolean; ms?: number } = {}) {
  const id = next++
  ui.toasts.push({ id, text, bad: o.bad })
  setTimeout(() => dismiss(id), o.ms ?? 3500)
}

export function dismiss(id: number) {
  ui.toasts = ui.toasts.filter((t) => t.id !== id)
}

export function toastError(e: unknown, what: string) {
  const msg = e instanceof Error ? e.message : String(e)
  toast(`${what}: ${msg}`, { bad: true, ms: 6000 })
}

export function setTheme(t: Theme) {
  ui.theme = t
  save('theme', t === 'system' ? undefined : t)
  applyTheme()
}

export function applyTheme() {
  const dark = ui.theme === 'dark' || (ui.theme === 'system' && matchMedia('(prefers-color-scheme: dark)').matches)
  document.documentElement.dataset.theme = dark ? 'dark' : 'light'
}
