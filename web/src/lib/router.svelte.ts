export type Route = 'now' | 'history' | 'lyrics' | 'own' | 'translations' | 'sources' | 'share' | 'settings'

const routes: Route[] = ['now', 'history', 'lyrics', 'own', 'translations', 'sources', 'share', 'settings']

// A page's address is #/route, and #/route/item for one thing on it (a
// song, an entry) so it can be linked to.
function parse(): { route: Route; item: string } {
  const [r, ...rest] = location.hash.replace(/^#\/?/, '').split('/')
  const item = rest.length ? decodeURIComponent(rest.join('/')) : ''
  return routes.includes(r as Route) ? { route: r as Route, item } : { route: 'now', item: '' }
}

export const router = $state(parse())

addEventListener('hashchange', () => Object.assign(router, parse()))

export const href = (r: Route, item?: string) => '#/' + r + (item ? '/' + encodeURIComponent(item) : '')

export function go(r: Route, item?: string) {
  location.hash = href(r, item).slice(1)
}
