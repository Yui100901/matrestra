// An absent target allows a normal first visit. A malformed or repeated
// target must not silently select an unrelated record.
export function targetParam(params: URLSearchParams, name: string): string | null | undefined {
  const values = params.getAll(name)
  if (!values.length) return undefined
  const id = values[0] ?? ''
  return values.length === 1 && /^[A-Za-z0-9_.:-]{1,128}$/.test(id) ? id : null
}
