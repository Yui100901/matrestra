import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { groups } from '../src/features/account/menuLayout.ts'
import { paths } from './navigation-cases.mjs'

// Keep the independent historical URL fixtures, the authorized menu and the
// migration checklist in sync. Use opaque targets without starting a server.
const target = { id: 'sample' }
const cases = paths({ node: target, server: target, endpoint: target, snapshot: target,
  graph: target, service: target, project: target, product: target, actor: target, grant: target })
const ids = cases.map(item => item.id).sort()
const visible = ['home', 'tasks', 'calendar', ...groups.flatMap(group => group.rows.flat()),
  ...cases.filter(item => item.personal && item.id !== 'notifications').map(item => item.id)]
assert.deepEqual(visible.sort(), ids, 'Every legacy route needs exactly one menu destination')

const document = readFileSync(new URL('../../docs/console-journeys.md', import.meta.url), 'utf8')
const rows = document.split(/\r?\n/).filter(line => /^\| [a-z]/.test(line))
  .map(line => line.split('|').slice(1, -1).map(cell => cell.trim()))
assert.deepEqual(rows.map(row => row[0]).sort(), ids, 'Missing or duplicate migration checklist entries')
// A historical entry is useful only when its query and access probe still
// describe the route the browser is exercising.
const report = readFileSync(new URL('../../docs/navigation.md', import.meta.url), 'utf8')
const results = report.split(/\r?\n/).filter(line => /^\| \d+ /.test(line))
  .map(line => line.split('|').slice(1, -1).map(cell => cell.trim().replaceAll('`', '')))
assert.deepEqual(results.map(row => row[2]).sort(), ids, 'Missing or duplicate test records')
for (const { id, label, permissions, bookmark, body, endpoint } of cases) {
  const row = rows.find(item => item[0] === id)
  assert.equal(row.length, 10, id)
  assert.ok(row.every(Boolean), id + ' needs a destination, editor, return path and issue')
  assert.equal(row[1], label, id)
  assert.equal(row[6], permissions.join(' ') || '登录', id)
  assert.match(row[7], /^#\d+$/)
  assert.match(row[8], /^(通过|阻塞 #\d+ .+)$/, id)
  const test = row[9].match(/`([a-z-]+\.mjs)`/)
  if (test) assert.ok(existsSync(new URL(test[1], import.meta.url)), id + ' has no such test')
  else assert.ok(row[9].includes('待 ' + row[7]), id + ' needs a test or its pending issue')

  const result = results.find(item => item[2] === id)
  assert.equal(result.length, 11, id + ' needs a complete access and viewport report')
  assert.ok(result.every(Boolean), id + ' has a missing result')
  assert.equal(result[1], label, id)
  const keys = new URLSearchParams(bookmark.split('?')[1]).keys()
  assert.deepEqual(result[3].split('、').sort(), [...keys].sort(), id + ' bookmark keys')
  assert.equal(result[7], '✓ ' + (permissions.join(' ') || '已登录'), id + ' grant')
  assert.equal(result[8], (body === undefined ? 'GET ' : 'POST ') + endpoint, id + ' access probe')
}
console.log('Verified', ids.length, 'menu destinations, bookmark fixtures and migration checklist rows')
