// Project links from tasks, modules, search and copied bookmarks share the
// same destination. Never infer a project from a previous visit or a row ID.
export function projectRoute(href: string) {
  const at = href.indexOf('?')
  const path = at < 0 ? href : href.slice(0, at)
  if (path !== '/console/delivery' && path !== '/console/settings') return href
  const query = new URLSearchParams(at < 0 ? '' : href.slice(at + 1))
  if (path === '/console/settings') {
    if (!query.has('project') && !query.has('environment')) return href
    query.set('tab', 'settings')
  } else {
    if (!query.size) return '/console/projects'
    query.set('tab', 'delivery')
  }
  return '/console/projects?' + query
}
