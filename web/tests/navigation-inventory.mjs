import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { groups } from '../src/features/account/menuLayout.ts'
import { paths } from './navigation-cases.mjs'

// Keep the independent historical URL fixtures, the authorized menu and the
// migration checklist in sync. Use opaque targets without starting a server.
const target = { id: 'sample' }
const cases = paths({ node: target, server: target, endpoint: target, snapshot: target,
  graph: target, service: target, project: target, product: target, actor: target, grant: target })
const ids = cases.map(item => item.id).sort()
const visible = ['home', 'tasks', 'calendar', ...groups.flatMap(group => group.rows.flat()),
  ...cases.filter(item => item.personal).map(item => item.id)]
assert.deepEqual(visible.sort(), ids, 'Every legacy route needs exactly one menu destination')

const document = readFileSync(new URL('../../docs/console-journeys.md', import.meta.url), 'utf8')
const rows = document.split(/\r?\n/).filter(line => /^\| [a-z]/.test(line))
  .map(line => line.split('|').slice(1, -1).map(cell => cell.trim()))
assert.deepEqual(rows.map(row => row[0]).sort(), ids, 'Missing or duplicate migration checklist entries')
for (const { id, label, permissions } of cases) {
  const row = rows.find(item => item[0] === id)
  assert.equal(row.length, 8, id)
  assert.ok(row.every(Boolean), id + ' needs a destination, editor, return path and issue')
  assert.equal(row[1], label, id)
  assert.equal(row[6], permissions.join(' ') || '登录', id)
  assert.match(row[7], /^#\d+$/)
}
console.log('Verified', ids.length, 'menu destinations, bookmark fixtures and migration checklist rows')
