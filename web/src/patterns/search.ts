// Multiple terms may match the name, the purpose and an alias independently.
export function matchesSearch(query: string, ...fields: string[]) {
  const text = fields.join(' ').toLowerCase()
  return query.trim().toLowerCase().split(/\s+/).every(word => text.includes(word))
}
