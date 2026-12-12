import type { SearchTrack } from '../api'

// TvSetup is what the party screen needs from its page: the queue to show
// what comes next, the address its QR code sends guests to, and (for the
// owner) a way to turn the public page on from the screen.
export interface TvSetup {
  queue?: () => Promise<SearchTrack[]>
  link: () => Promise<string>
  share?: () => Promise<void>
}

export const LOOPBACK = /^(localhost|127(?:\.\d+){3}|\[::1\])$|\.localhost$/

// guestLink is the public page as guests in the room open it: from this
// screen's address unless that only works on this machine, with the view
// key when the page asks for a PIN, and order=1 to open the song search.
export function guestLink(publicUrl: string | undefined, key: string | undefined): string {
  const base = !LOOPBACK.test(location.hostname) ? location.origin : publicUrl || location.origin
  return `${base}/nowplaying?order=1${key ? `#k=${encodeURIComponent(key)}` : ''}`
}
