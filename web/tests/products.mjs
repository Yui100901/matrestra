import assert from 'node:assert/strict'
import { setTimeout as delay } from 'node:timers/promises'
import { generateKeyPairSync } from 'node:crypto'
import { commands } from './commerce.mjs'
import { productSaves } from './product-saves.mjs'
import { launch, withHost } from './runtime.mjs'
import { acknowledge, api, apply, assign, bootstrap, button, check, choose, enable, field, member, noOverflow, settledDialog, text, verifyCopy } from './live.mjs'

const browser = await launch()
try {
  await productSaves(browser)
  await withHost('dist-license', async (url, code) => {
    const admin = await browser.newPage()
    const editor = await browser.newPage({ viewport: { width: 320, height: 830 } })
    const readers = await browser.newContext()
    const reader = await readers.newPage()
    const errors = []
    for (const page of [reader, editor]) page.on('pageerror', e => errors.push(e.name))
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'identity', 'products')
    const author = await member(admin, editor, url, 'publisher', '产品运营')
    const observer = await member(admin, reader, url, 'viewer', '单产品读者')
    await assign(admin, url, author.id, '产品发布', ['products.create', 'products.read', 'products.install',
      'products.publish', 'products.policy', 'identity.read', 'identity.enroll', 'nodes.types', 'nodes.define', 'nodes.create'])
    const save = commands(editor, url, author.password)
    const definition = await api(editor, url, 'nodes/types/publish', {
      definition: { name: '桌面端', kind: 'software', schema: { properties: [], events: [], actions: [] } },
    })
    const node = await api(editor, url, 'nodes/save', {
      change: { action: 'create', name: '工作站甲', typeId: definition.id, version: 1, endpoints: [] },
    })
    const pub = generateKeyPairSync('ed25519').publicKey.export({ format: 'jwk' }).x
    const { device } = await save('devices', { action: 'enroll', nodeId: node.id, nodeRevision: node.revision,
      publicKey: pub, minutes: 10 })
    const twin = await api(editor, url, 'nodes/save', {
      change: { action: 'create', name: '工作站甲', typeId: definition.id, version: 1, endpoints: [] },
    })
    await save('devices', { action: 'enroll', nodeId: twin.id, nodeRevision: twin.revision,
      publicKey: generateKeyPairSync('ed25519').publicKey.export({ format: 'jwk' }).x, minutes: 10 })
    const hidden = await save('products', { action: 'create', name: '隐藏产品' })
    const confirm = async (identity = false) => {
      await button(editor, '预览变更').click()
      if (identity) await apply(editor, author.password)
      else await acknowledge(editor, '/products/review')
    }
    await editor.goto(url + '/console/products')
    await button(editor, '新建产品').click()
    await field(editor, '产品名称').fill('绘图套件')
    await button(editor, '保存').click()
    await button(editor, '新建版本').click()
    await field(editor, '版本名称').fill('2.0')
    await button(editor, '保存').click()
    await button(editor, '立即发布').click()
    await acknowledge(editor, '/products/review')
    await text(editor, '准入可用').waitFor()
    await button(editor, '设置最低版本').click()
    await choose(editor, '目标版本', '2.0')
    await confirm()
    await button(editor, '设置功能权益').click()
    await button(editor, '添加功能').click()
    await field(editor, '功能名称').fill('绘制')
    await field(editor, '功能标识').fill('edit')
    assert.ok(await button(editor, '预览变更').isDisabled())
    await field(editor, '权益标识').fill('pro')
    await check(editor, '高风险，在线复核').check()
    assert.ok(await check(editor, '本地功能').isDisabled())
    await check(editor, '高风险，在线复核').uncheck()
    await check(editor, '本地功能').check()
    await noOverflow(editor)
    await confirm(true)
    await button(editor, '登记安装').click()
    await choose(editor, '接入设备', '工作站甲 · ' + device.id)
    await noOverflow(editor)
    await choose(editor, '目标版本', '2.0')
    const [installation] = await Promise.all([editor.waitForRequest('**/api/v1/products/preview'), button(editor, '预览变更').click()])
    const selected = installation.postDataJSON()
    assert.equal(selected.deviceId, device.id)
    const installReview = await settledDialog(editor)
    await installReview.getByText('工作站甲', { exact: false }).waitFor()
    await verifyCopy(editor, '复制产品编号', selected.id, installReview)
    await verifyCopy(editor, '复制版本编号', selected.releaseId, installReview)
    await verifyCopy(editor, '复制设备编号', device.id, installReview)
    await noOverflow(editor)
    await acknowledge(editor, '/products/review')
    await text(editor, '已安装').waitFor()
    assert.equal(await button(editor, '节点详情').count(), 0)
    await api(editor, url, 'nodes/detail', { id: node.id }, 403)
    await noOverflow(editor)
    const p = (await api(editor, url, 'products')).find(item => item.name === '绘图套件')
    assert.equal(p.features[0].seatMode, 'seat')
    assert.equal(p.grace, false)
    const detail = () => api(editor, url, 'products/detail', { id: p.id })
    const installed = await detail()
    await button(editor, '卸载实例').click()
    const uninstall = editor.getByRole('dialog')
    await text(uninstall, '影响安装').waitFor()
    await text(uninstall, installed.installations[0].id).first().waitFor()
    await button(uninstall, '取消').click()
    await uninstall.waitFor({ state: 'hidden' })
    // The user must see a different impact before authorizing it. Change
    // only the re-read response and leave the actual server state intact.
    await button(editor, '卸载实例').click()
    await button(uninstall, '确认执行').waitFor()
    await editor.route('**/api/v1/products/preview', async route => {
      const response = await route.fetch()
      const impact = await response.json()
      await route.fulfill({ response, json: { ...impact, deviceRevision: impact.deviceRevision + 1 } })
    }, { times: 1 })
    const [cancelled] = await Promise.all([
      editor.waitForResponse('**/api/v1/me/confirmations/cancel'),
      button(uninstall, '确认执行').click(),
    ])
    assert.ok(cancelled.ok())
    await text(uninstall, '影响已变化，请取消并重新预览。').waitFor()
    assert.ok(await button(uninstall, '确认执行').isDisabled())
    await button(uninstall, '取消').click()
    await uninstall.waitFor({ state: 'hidden' })
    await api(editor, url, 'products/apply', { change: {
      action: 'uninstall', id: p.id, revision: p.revision, installationId: installed.installations[0].id,
    } }, 403)
    assert.deepEqual(await detail(), installed)
    await assign(admin, url, observer.id, '单产品只读', ['products.read'],
      { project: 'software', environment: 'product', node: p.id, object: p.id })
    await reader.goto(url + '/console/products')
    await text(reader, '最新发布 2.0').waitFor()
    await reader.getByText(/已安装 1 · 功能/).waitFor()
    assert.equal(await button(reader, '新建产品').count(), 0)
    await field(reader, '搜索产品').fill('绘图')
    await reader.getByRole('link', { name: p.name, exact: true }).press('Enter')
    await text(reader, '已安装').waitFor()
    assert.equal(await button(reader, '节点详情').count(), 0)
    assert.equal(await button(reader, '新建版本').count(), 0)
    const shown = await reader.locator('body').innerText()
    for (const privateValue of [device.id, node.id, hidden.name]) assert.ok(!shown.includes(privateValue))
    const productUrl = url + '/console/products?product=' + p.id
    const versionUrl = productUrl + '&version=' + installed.releases[0].id
    await button(reader, '版本记录').click()
    await reader.getByRole('link', { name: '版本详情' }).click()
    await text(reader, '指定版本').waitFor()
    assert.equal(reader.url(), versionUrl)
    await reader.goBack()
    await reader.getByRole('link', { name: '版本详情' }).waitFor()
    assert.equal(new URL(reader.url()).searchParams.get('section'), 'releases')
    await button(reader, '查看安装').click()
    await reader.getByRole('link', { name: '安装详情' }).click()
    await text(reader, '指定安装').waitFor()
    assert.equal(new URL(reader.url()).searchParams.get('installation'), installed.installations[0].id)
    // A copied link can be refreshed independently. Source filters are
    // deliberately private to the original, still-mounted workspace.
    const copied = await readers.newPage()
    await copied.goto(reader.url())
    await text(copied, '指定安装').waitFor()
    await copied.reload()
    await text(copied, '指定安装').waitFor()
    assert.equal(await button(copied, '节点详情').count(), 0)
    await copied.close()
    await reader.goBack()
    await reader.getByRole('link', { name: '安装详情' }).waitFor()
    await reader.goBack()
    await reader.waitForFunction(id => document.activeElement?.dataset.listRow === id, p.id)
    assert.equal(await field(reader, '搜索产品').inputValue(), '绘图')
    await reader.goto(productUrl + '&installation=missing')
    await text(reader, '当前安装不可用，请核对所属产品。').waitFor()
    assert.equal(await text(reader, '已安装').count(), 0)
    await reader.goto(versionUrl)
    await text(reader, '指定版本').waitFor()
    await button(reader, '全部版本').click()
    assert.equal(reader.url(), productUrl)
    await reader.goto(productUrl + '&version=missing')
    await text(reader, '当前版本不可用，请核对所属产品。').waitFor()
    await reader.goto(versionUrl + '&version=other')
    await text(reader, '产品或版本链接不明确，请重新选择产品。').waitFor()
    await reader.goto(url + '/console/products?product=' + hidden.id)
    await reader.getByText(/当前账号无权执行此操作/).waitFor()
    assert.ok(!(await reader.locator('body').innerText()).includes(hidden.name))
    await api(reader, url, 'products/detail', { id: hidden.id }, 403)
    const draft = { action: 'draft', id: p.id, revision: p.revision, label: '3.0' }
    await api(reader, url, 'products/preview', draft, 403)
    for (const change of [draft, { action: 'create', name: '未授权' }, { action: 'rename', id: p.id, revision: p.revision, name: '未授权' }]) {
      await api(reader, url, 'products/apply', { change }, 403)
    }
    assert.equal(new URL(editor.url()).searchParams.get('product'), p.id)
    await editor.reload()
    await button(editor, '新建版本').click()
    await field(editor, '版本名称').fill('1.9')
    await save('products', { action: 'rename', id: p.id, revision: p.revision, name: '绘图套件新版' })
    await button(editor, '保存').click()
    await editor.getByText(/标识已占用或内容已被修改/).waitFor()
    await button(editor, '核对最新修订').click()
    await button(editor, '核对后使用新修订').click()
    assert.equal(await field(editor, '版本名称').inputValue(), '1.9')
    await button(editor, '保存').click()
    await button(editor, '立即发布').click()
    await acknowledge(editor, '/products/review')
    await text(editor, '准入可用').nth(1).waitFor()
    await button(editor, '设置安装版本').click()
    await choose(editor, '目标版本', '1.9')
    await confirm()
    await text(editor, '版本 1.9').waitFor()
    await noOverflow(editor)
    // Exercise the compiled worker registration, including a real due time.
    const current = (await detail()).product
    const next = await save('products', { id: p.id, action: 'draft', label: '2.1', revision: current.revision })
    const v = (await detail()).releases.find(row => row.label === '2.1')
    const scheduledAt = Date.now() + 5000
    await save('products', { id: p.id, action: 'schedule', revision: next.revision, releaseId: v.id, scheduledAt })
    let release
    while (Date.now() < scheduledAt + 15000) {
      release = (await detail()).releases.find(row => row.id === v.id)
      if (release.state === 'published') break
      await delay(200)
    }
    assert.equal(release?.state, 'published')
    assert.ok(release.publishedAt >= scheduledAt && release.order === 3)
    // A single confirmation retires precisely the installation shown.
    await button(editor, '刷新状态').click()
    await text(editor, '2.1').first().waitFor()
    const before = await detail()
    const writes = []
    editor.on('request', r => { if (r.url().endsWith('/products/apply')) writes.push(r.method()) })
    await button(editor, '卸载实例').click()
    await acknowledge(editor, '/products/review')
    const after = await detail()
    assert.equal(after.product.revision, before.product.revision + 1)
    assert.equal(after.installations[0].id, installed.installations[0].id)
    assert.equal(after.installations[0].state, 'disabled')
    assert.deepEqual(writes, ['POST'])
    assert.deepEqual(errors, [])
    console.log('Product policy, scheduled publication, installation, scoped denial and 320 px conflict recovery passed')
  }, run => run('setup-code'), 'license')
} finally {
  await browser.close()
}
