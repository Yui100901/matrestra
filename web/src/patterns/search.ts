// Multiple terms may match the name, the purpose and an alias independently.
export function matchesSearch(query: string, ...fields: string[]) {
  const text = fields.join(' ').toLowerCase()
  return query.trim().toLowerCase().split(/\s+/).every(word => text.includes(word))
}

// Treat "101 室" and "101室" alike only inside a visible display name.
// Never join adjacent search terms, IDs or authorization sources.
export function nameTerms(name?: string) {
  if (!name) return []
  const compact = name.replace(/(\p{Nd})\s+(?=\p{Script=Han})|(\p{Script=Han})\s+(?=\p{Nd})/gu, '$1$2')
  return compact === name ? [name] : [name, compact]
}
