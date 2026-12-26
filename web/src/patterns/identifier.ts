// Compact opaque platform IDs only in display strings. Routing, lookups,
// copy actions and accessibility details keep their original values.
export const shortID = (id: string) =>
  /^[A-Za-z0-9_-]{20,}$/.test(id) ? id.slice(0, 4) + '…' + id.slice(-6) : id
