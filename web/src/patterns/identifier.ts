// Compact opaque platform IDs only in display strings. Routing, lookups,
// copy actions and accessibility details keep their original values.
export function shortID(id: string) {
  const digest = /^((?:sha256:)?[a-f0-9]{8})[a-f0-9]{48}([a-f0-9]{8})$/i.exec(id)
  if (digest) return digest[1] + '…' + digest[2]
  return /^[A-Za-z0-9_-]{20,}$/.test(id) ? id.slice(0, 4) + '…' + id.slice(-6) : id
}
