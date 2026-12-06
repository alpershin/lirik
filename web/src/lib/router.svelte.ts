export type Route = 'now' | 'history' | 'lyrics' | 'own' | 'translations' | 'sources' | 'share' | 'settings'

const routes: Route[] = ['now', 'history', 'lyrics', 'own', 'translations', 'sources', 'share', 'settings']

function parse(): Route {
  const r = location.hash.replace(/^#\/?/, '').split('/')[0] as Route
  return routes.includes(r) ? r : 'now'
}

export const router = $state({ route: parse() })

addEventListener('hashchange', () => (router.route = parse()))

export const href = (r: Route) => '#/' + r

export function go(r: Route) {
  location.hash = '/' + r
}
