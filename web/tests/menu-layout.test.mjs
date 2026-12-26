import assert from 'node:assert/strict'
import { allGroups, defaultGroups, groups, readGroups, workspaceMenu } from '../src/features/account/menuLayout.ts'

const rows = groups.flatMap(g => g.rows)
assert.equal(allGroups.length, 7)
assert.deepEqual(defaultGroups, allGroups)
assert.equal(rows.length, 22)
const peers = rows.flat()
assert.equal(new Set(peers).size, peers.length)
const pinned = ['home', 'tasks', 'calendar']
const personal = ['security', 'notifications', 'capabilities']
const entries = [...pinned, ...peers, ...personal, 'references'].map(id => ({
  id, label: id, href: '/console/' + id + '?node=selected',
  searchOnly: id === 'device-overview', section: personal.includes(id) ? '个人' : '',
}))
assert.equal(entries.length, 41)
const primary = links => links.filter(v => !v.searchOnly)
const ids = items => items.map(v => v.id)
function verify(items, compact, current) {
  const menu = workspaceMenu(items, compact, current)
  assert.deepEqual(ids(menu.links).sort(), ids(items).sort(), 'search set')
  const visible = primary(menu.links)
  const reachable = [...visible.flatMap(v => [v, ...(v.related ?? [])]), ...menu.personal]
  const expected = items.filter(v => !v.searchOnly || compact.includes('devices'))
  assert.deepEqual(reachable.map(v => v.href).sort(), expected.map(v => v.href).sort(), 'authorized destinations')
  return visible
}
for (let mask = 0; mask < 2 ** allGroups.length; ++mask) {
  const compact = allGroups.filter((_, i) => mask & 1 << i)
  assert.deepEqual(readGroups(JSON.stringify(compact)), compact)
  const visible = verify(entries, compact, 'home')
  assert.deepEqual(ids(visible.filter(v => v.pinned)), mask ? pinned : [])
  if (!mask) assert.equal(visible.length, 37)
  else assert.deepEqual(ids(visible.slice(0, 3)), pinned)
  if (compact.length === 7) assert.equal(visible.length, 25)
}
for (const row of rows) {
  for (let mask = 1; mask < 2 ** row.length; ++mask) {
    const allowed = row.filter((_, i) => mask & 1 << i)
    const items = entries.filter(v => allowed.includes(v.id))
    for (const id of allowed) {
      assert.deepEqual(ids(verify(items, allGroups, id)), [id])
    }
  }
}
const members = verify([{ id: 'members', section: '空间与权限', label: '成员管理' }], allGroups, '')[0]
assert.equal(members.section, '空间管理')
assert.equal(members.searchSection, '')
assert.ok(members.keywords.includes('空间与权限'))
for (const value of [null, 'true', 'oops', '["denied"]', '[{},0]']) {
  assert.deepEqual(readGroups(value), defaultGroups)
}
assert.deepEqual(ids(verify([{ id: 'future', section: '其他', href: '/console/future' }], allGroups, '')), ['future'])
console.log('All 128 group combinations, independent grants and exact destinations passed')
