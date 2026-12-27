import { useNavigation } from '../../patterns/Navigation'

export function useInstancePath(key: 'role' | 'group') {
  const { params, navigate, replaceQuery, returnPath } = useNavigation()
  const path = key === 'role' ? '/console/roles' : '/console/grant-groups'
  const creating = !params.has(key) && params.getAll('create').length === 1 && params.get('create') === '1'
  const target = params.getAll(key)
  const id = target.length === 1 && !params.has('create') ? target[0] : undefined
  const targeted = params.has(key) || params.has('create') && !creating
  // Switching rows or finishing a create replaces only the current detail.
  // The previous visit still owns the list's filters, page and focused row.
  function open(value: string) {
    if (targeted || creating) replaceQuery(p => { p.delete('create'); p.set(key, value) })
    else navigate(path + '?' + new URLSearchParams({ [key]: value }))
  }
  function list() {
    if (returnPath === path) history.back()
    else replaceQuery(p => { p.delete(key); p.delete('create') })
  }
  return { id, targeted, creating, list, open, start: () => navigate(path + '?create=1') }
}
