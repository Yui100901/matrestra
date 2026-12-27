import assert from 'node:assert/strict'
import { api, button, choose, field, noOverflow, text } from './live.mjs'
import { copyProfile, moveProduct, productIssues, productLabel, productPort } from '../src/api/productPorts.ts'
import { outputChoices, referencedProfiles } from '../src/features/engine/products.ts'
import { append } from '../src/features/engine/model.ts'
import { fragment } from '../src/features/delivery/templates.ts'

const products = [
  { name: 'app', kind: 'file', path: 'bin/app' },
  { name: 'site', kind: 'directory', path: 'public' },
  { name: 'migrate', kind: 'file', path: 'tools/migrate' },
  { name: 'notes', kind: 'file', path: 'notes.txt' },
]
const id = 'A'.repeat(26)
const pin = id + '@1'
const aliases = { artifact: 'app', secondary: 'site' }
const draft = fragment({ recipe: 'BUILD_DISTRIBUTE', profile: pin, product: productPort('migrate') })
const catalog = [{ type: 'delivery.shell', version: 1, outputs: [{ name: 'artifact', kind: 'artifact' }] }]
const target = { kind: 'artifact' }
const binding = draft.nodes[2].inputs[0]
assert.equal(binding.port, 'product_migrate_id')
assert.equal(append(draft, draft).nodes[6].inputs[0].port, binding.port)
assert.equal(fragment({ recipe: 'BUILD_DISTRIBUTE', product: '' }).nodes[2].inputs.length, 0)
assert.deepEqual(referencedProfiles([...draft.nodes, ...draft.nodes], catalog), [pin])
const select = (items, port) => outputChoices(draft.nodes, catalog, target, { ...binding, port }, [{ profile: pin, aliases, products: items }])
assert.deepEqual(select([], 'artifact'), [])
assert.deepEqual(select(products.slice(1), 'artifact').map(v => v.port), products.slice(1).map(p => productPort(p.name)))
assert.equal(select(products.toReversed(), 'secondary').at(-1).label, 'build → site（原绑定 secondary）')
assert.deepEqual(select(products, binding.port).map(v => v.port), products.map(p => productPort(p.name)))
assert.deepEqual(outputChoices(draft.nodes, catalog, target, binding, []), [])

const copy = copyProfile({ id, revision: 1, name: '四项', products, aliases })
assert.equal(copy.id, '')
assert.equal(copy.aliases, undefined)
copy.products[0].name = 'other'
assert.equal(products[0].name, 'app')
assert.deepEqual(moveProduct(products, 3, -1).map(v => v.name), ['app', 'site', 'notes', 'migrate'])
assert.deepEqual(productIssues(products), [{}, {}, {}, {}])
for (const path of ['.git/foo', 'a/../b', 'a/.lfsconfig', '/app', 'app/', 'a//b', 'a\\b', 'a:123']) {
  assert.ok(productIssues([{ name: 'a', path }])[0].path)
}
for (const order of [products, products.toReversed()]) {
  const [first, second, third, last] = order
  const found = productIssues([first, second, { ...third, path: second.path.toUpperCase() + '/sub' }, { ...last, name: first.name }])
  assert.ok(found[0].name && found[3].name && found[1].path && found[2].path)
}

// Only the SSH machine and build declarations are fixtures. Persist and reopen
// real graph drafts. The matching SSH rehearsal exercises the server mutations.
export async function namedProducts(page, url, project) {
  const rules = []
  const intercept = async (path, handle) => {
    const pattern = '**/api/v1/' + path
    await page.route(pattern, handle)
    rules.push([pattern, handle])
  }
  const profiles = []
  let visible = []
  const builds = url + '/console/delivery?project=' + project.id + '&panel='
  try {
    await intercept('projects/detail', async route => {
      const response = await route.fetch()
      const data = await response.json()
      data.references.push({ id: 'use', entry: 'ssh', purposes: ['AUTOMATE'], fields: ['summary'],
        resource: { owner: 'nodes', kind: 'server', revision: 1, name: '构建机', id: 'builder' } })
      await route.fulfill({ response, json: data })
    })
    await intercept('delivery/builds', route => route.fulfill({ json: { canConfigure: true, canBuild: true, profiles, recent: [] } }))
    await intercept('delivery/builds/apply', route => {
      const profile = { ...route.request().postDataJSON().profile, id, revision: 1, aliases }
      profiles.push(profile)
      visible = profile.products
      return route.fulfill({ json: profile })
    })
    await intercept('delivery/builds/products', route => {
      assert.deepEqual(route.request().postDataJSON().profiles, [pin])
      return route.fulfill({ json: [{ profile: pin, aliases, products: visible }] })
    })
    await page.setViewportSize({ width: 320, height: 840 })
    await page.goto(builds + 'builds')
    await button(page, '新建构建配置').click()
    await field(page, '构建配置名').fill('四项')
    await field(page, '构建脚本').fill('./build.sh')
    const save = button(page, '保存构建配置')
    assert.ok(await save.isEnabled())
    for (const [i, item] of products.entries()) {
      await button(page, '登记构建产物').click()
      assert.ok(await save.isDisabled())
      await field(page, '产物名称 ' + (i + 1)).fill(item.name)
      await field(page, '产物路径 ' + (i + 1)).fill(item.path)
    }
    await choose(page, '产物类型 2', '目录')
    await field(page, '产物名称 4').fill('app')
    await field(page, '产物路径 3').fill('PUBLIC/sub')
    await page.getByText(/与第 1 项重名/).waitFor()
    await page.getByText(/与第 2 项路径相同/).waitFor()
    assert.ok(await save.isDisabled())
    await field(page, '产物名称 4').fill('notes')
    await field(page, '产物路径 3').fill('tools/migrate')
    await text(page, '试算交付容量').click()
    await field(page, '产物 4 字节数').fill('17')
    await button(page, '上移产物 4').click()
    assert.equal(await field(page, '产物 3 字节数').inputValue(), '17')
    assert.equal(await field(page, '产物名称 3').inputValue(), 'notes')
    await button(page, '下移产物 3').click()
    await noOverflow(page)
    await save.click()
    await button(page, '复制配置').waitFor()
    assert.deepEqual(profiles[0].products, products)
    await page.reload()
    await button(page, '复制配置').click()
    assert.equal(await field(page, '构建配置名').inputValue(), '四项（副本）')
    assert.equal(await field(page, '产物路径 4').inputValue(), 'notes.txt')
    await button(page, '移除产物 3').click()
    assert.equal(await field(page, '产物名称 3').inputValue(), 'notes')
    await button(page, '取消').click()
    await button(page, '编辑配置').click()
    await field(page, '产物名称 3').fill('renamed')
    await text(page, '保存后需要检查引用').waitFor()
    await button(page, '取消').click()
    await page.goto(builds + 'wizard')
    await button(page, '生成交付草稿').click()
    await choose(page, '流程模板', '构建并分发')
    await choose(page, '选择构建配置', '四项 · 修订 1')
    await choose(page, '输出产物', productLabel(products[2]), 'migrate')
    await field(page, '草稿名称').fill('分发迁移工具')
    await noOverflow(page)
    await button(page, '仅保存草稿').click()
    await text(page, '继续编辑执行图').waitFor()
    const graph = (await api(page, url, 'engine')).find(g => g.name === '分发迁移工具')
    const selected = async () => (await api(page, url, 'engine/detail', { id: graph.id, version: 0 })).draft.nodes.find(n => n.id === 'deploy').inputs[0]
    assert.deepEqual(await selected(), binding)
    await page.setViewportSize({ width: 1440, height: 900 })
    visible = products.toReversed()
    await page.goto(url + '/console/engine?graph=' + graph.id)
    await button(page, '节点 deploy').click()
    const option = i => 'build → ' + productLabel(products[i])
    await text(page, option(2)).waitFor()
    visible = visible.filter(p => p.name !== 'migrate')
    await button(page, '刷新可见产物').click()
    await page.getByText(/产物 migrate 已失效或不可见/).waitFor()
    assert.deepEqual(await selected(), binding)
    await choose(page, '绑定 artifact', option(3), 'notes')
    const [saved] = await Promise.all([page.waitForResponse('**/api/v1/engine/save'), button(page, '保存草稿').click()])
    assert.equal(saved.status(), 200)
    assert.deepEqual(await selected(), { ...binding, port: 'product_notes_id' })
    await page.reload()
    await button(page, '节点 deploy').click()
    await text(page, option(3)).waitFor()
    await noOverflow(page)
    console.log('Named product editing, estimates, wizard, reorder, stale binding and graph repair passed')
  } finally {
    for (const [pattern, handle] of rules) await page.unroute(pattern, handle)
  }
}
