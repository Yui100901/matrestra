import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'

// Vite emits a flat, hashed assets directory (see vite.config.ts). A previous
// build can leave chunks on disk even when the new entry no longer imports
// them. Never publish a module inventory or checksum for a mixed directory.
export function checkedAssets(base) {
  const dir = join(base, 'assets')
  const files = new Set(readdirSync(dir))
  const pending = [join(base, 'index.html')]
  const found = new Set()
  while (pending.length) {
    const content = readFileSync(pending.pop(), 'utf8')
    for (const [name] of content.matchAll(/\b(?:chunk|index|resource)-[\w-]{8}\.[a-z0-9]+/g)) {
      if (found.has(name)) continue
      if (!files.has(name)) throw new Error(base + ' missing asset ' + name)
      found.add(name)
      if (name.endsWith('.js') || name.endsWith('.css')) pending.push(join(dir, name))
    }
  }
  if (!found.size) throw new Error(base + ' has no entry assets')
  for (const name of files) {
    if (!found.has(name)) throw new Error(base + ' unreferenced asset ' + name + ', rebuild in an empty directory')
  }
  return [...found].sort()
}
