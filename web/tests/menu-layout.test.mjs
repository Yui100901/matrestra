import assert from 'node:assert/strict'
import { findMenu, groups, workspaceMenu } from '../src/features/account/menuLayout.ts'

const rows = groups.flatMap(g => g.rows)
assert.equal(groups.length, 7)
assert.equal(rows.length, 21)
const pinned = ['home', 'tasks', 'calendar']
const personal = ['security', 'notifications', 'capabilities', 'references']
const entries = [...pinned, ...rows.flat(), ...personal.filter(id => id !== 'notifications')].map(id => ({
  id, label: id, href: '/console/' + id + '?node=selected',
  section: id === 'references' ? '应用与许可' : personal.includes(id) ? '个人' : '',
}))
const ids = items => items.map(v => v.id)
const hrefs = items => items.map(v => v.href).sort()
assert.equal(entries.length, 41)
assert.equal(new Set(ids(entries)).size, entries.length)

function verify(items, current = '') {
  const menu = workspaceMenu(items, current)
  assert.deepEqual(hrefs(menu.links), hrefs(items), 'search set')
  const visible = menu.links.filter(v => !v.searchOnly)
  const reachable = [...visible.flatMap(v => v.domain?.pages ?? [v]), ...menu.personal.filter(v => v.id !== 'notifications')]
  assert.deepEqual(hrefs(reachable), hrefs(items), 'authorized destinations')
  assert.deepEqual(ids(menu.personal), ids(items).filter(id => personal.includes(id)))
  assert.deepEqual(ids(visible.filter(v => v.pinned)), pinned.filter(id => items.some(v => v.id === id)))
  return visible
}

const full = verify(entries, 'home')
assert.equal(full.length, 24)
assert.deepEqual(ids(full), [...pinned, ...rows.map(row => row[0])])

assert.deepEqual(full.filter(v => v.domain).map(v => v.domain.label),
  ['节点管理', '设备管理', '容器与镜像', '通知与告警', '产品与许可', '成员与空间', '角色与权限', '系统设置'])

// The grants determine which groups exist. Missing groups have no placeholders.
for (let mask = 0; mask < 2 ** groups.length; ++mask) {
  const allowed = groups.filter((_, i) => mask & 1 << i)
  const pages = allowed.flatMap(g => g.rows.flat())
  const visible = verify(entries.filter(v => pages.includes(v.id)))
  assert.deepEqual([...new Set(visible.map(v => v.section))], allowed.map(g => g.title))
}
for (const row of rows) {
  for (let mask = 1; mask < 2 ** row.length; ++mask) {
    const allowed = row.filter((_, i) => mask & 1 << i)
    const items = entries.filter(v => allowed.includes(v.id))
    // A stale URL cannot bring a revoked peer back into the row.
    for (const id of ['', ...row]) {
      const visible = verify(items, id)
      assert.deepEqual(ids(visible), [allowed[0]])
      if (row.length > 1) {
        const domain = visible[0].domain
        assert.equal(domain.label, full.find(v => v.id === row[0]).domain.label)
        assert.equal(domain.current, allowed.includes(id))
        assert.deepEqual(ids(domain.pages), allowed)
        assert.ok(visible[0].keywords.includes(domain.label))
      } else assert.equal(visible[0].domain, undefined)
    }
  }
}
for (let mask = 0; mask < 2 ** personal.length; ++mask) {
  const allowed = personal.filter((_, i) => mask & 1 << i)
  // The mailbox shortcut points into the shared notification workspace.
  assert.deepEqual(ids(verify(entries.filter(v => allowed.includes(v.id)))), allowed.filter(id => id === 'notifications'))
}
const members = verify([{ id: 'members', section: '空间与权限', label: '成员管理' }])[0]
assert.equal(members.section, '空间管理')
assert.equal(members.searchSection, '')
assert.ok(members.keywords.includes('空间与权限'))
assert.deepEqual(ids(verify([{ id: 'future', section: '其他', href: '/console/future' }])), ['future'])
console.log('Fixed 24-entry menu, authorized groups, independent grants and exact destinations passed')

for (const row of rows) {
  for (const id of row) {
    const current = workspaceMenu(entries.filter(v => v.id === id), '').links
    const page = current[0]
    const display = page.domain?.label ?? page.label
    const [hit] = findMenu(current, display)
    assert.equal(hit.title, display)
    assert.equal(hit.href, page.domain ? page.href.split('?')[0] : page.href)
    assert.equal(findMenu(current, page.label)[0].href, hit.href)
    assert.equal(findMenu(current, page.label)[0].title, page.label)
  }
}
const named = workspaceMenu([{ id: 'nodes', section: '资源', label: '节点清单', href: '/console/nodes?node=selected' }], '').links
for (const term of ['节点管理', '节 点 管 理', '节点清单']) {
  assert.deepEqual(findMenu([...named, ...named], term).map(hit => hit.href), ['/console/nodes'])
}
assert.equal(findMenu(named, '角色与权限').length, 0)

const productTabs = workspaceMenu(entries, 'licenses', entry => ({ ...entry, href: '/test/' + entry.id }))
const product = productTabs.links.find(v => v.id === 'products')
assert.deepEqual(hrefs(product.domain.pages), ['/test/licenses', '/test/products'])
assert.equal(product.href, '/console/products?node=selected')
assert.ok(productTabs.links.filter(v => v.domain && !v.domain.current)
  .every(v => v.domain.pages.every(page => page.href.startsWith('/console/'))))
