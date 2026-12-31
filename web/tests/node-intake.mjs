import assert from 'node:assert/strict'
import { withHost } from './runtime.mjs'
import { discardAndReturn } from './intake-history.mjs'
import { api, assign, bootstrap, box, button, choose, enable, field, member, noOverflow, settledDialog, text } from './live.mjs'

const directory = '/console/nodes'
const viewports = [{ width: 1440, height: 900 }, { width: 390, height: 844 }]

async function checkWidth(browser, viewport) {
  await withHost('dist-complete', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport })
    const limited = await browser.newPage({ viewport })
    const errors = [], published = [], saves = [], keys = [], unexpected = []
    for (const p of [page, limited]) {
      p.on('pageerror', e => errors.push(e.name))
      p.on('request', r => {
        if (r.url().endsWith('/nodes/types/publish')) published.push(r.postDataJSON().definition)
        const path = new URL(r.url()).pathname
        if (path.endsWith('/nodes/save')) {
          const input = r.postDataJSON()
          if (input.token || 'proof' in input) unexpected.push(path)
          saves.push(input.change)
          keys.push(input.requestId)
        }
        if (/\/(nodes\/(review|preview)|me\/authenticator)$/.test(path)) unexpected.push(path)
      })
    }
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'identity', 'vault', 'ssh')
    const creator = await member(admin, page, url, 'builder', '登记员')
    const reader = await member(admin, limited, url, 'limited', '仅登记')
    const register = ['nodes.create', 'nodes.types']
    await assign(admin, url, creator.id, '维护', [...register, 'nodes.read', 'nodes.define', 'identity.read', 'identity.enroll', 'ssh.read'])
    await assign(admin, url, reader.id, '按类型登记', register)

    const click = name => button(page, name).click()
    const fill = (name, value) => field(page, name).fill(value)
    const confirm = async (name, title) => {
      const dialog = await settledDialog(page, { name: title, exact: true })
      await noOverflow(page)
      await button(dialog, name).click()
      await dialog.waitFor({ state: 'hidden' })
    }
    const empty = async () => {
      assert.equal(await field(page, '节点名称').inputValue(), '')
      assert.equal(await field(page, '端点1主机').count(), 0)
      assert.ok(await button(page, '保存节点').isDisabled())
      await noOverflow(page)
    }

    // With only the built-in type a registration-only user can refresh after
    // another operator publishes one. No protected list or editor is exposed.
    const forbidden = []
    limited.on('request', r => {
      if (/\/api\/v1\/nodes(\/detail|\/types\/(compare|publish))?$/.test(r.url())) forbidden.push(r.method())
    })
    await limited.goto(url + directory)
    await button(limited, '登记节点').click()
    await limited.waitForURL(url + directory + '?register=1')
    await limited.reload()
    await field(limited, '节点名称').waitFor()
    await limited.goBack()
    await button(limited, '登记节点').waitFor()
    await button(limited, '登记节点').click()
    await field(limited, '节点名称').fill('暂不提交')
    await limited.goBack()
    await button(limited, '继续编辑').click()
    assert.equal(await field(limited, '节点名称').inputValue(), '暂不提交')
    await field(limited, '节点名称').fill('')
    await limited.getByText(/没有发布类型权限/).waitFor()
    assert.equal(await button(limited, '新建类型').count(), 0)
    const [builtin] = await api(limited, url, 'nodes/types')
    assert.equal(builtin.builtin, true)
    assert.equal(builtin.kind, 'server')
    await box(limited, '选择节点类型').waitFor()
    assert.ok(await button(limited, '保存节点').isDisabled())

    // Open from device onboarding in a genuinely empty space. Keep the node
    // draft alive through a local type definition and an interrupted save.
    await page.goto(url + '/console/devices')
    await page.getByRole('link', { name: '登记设备节点' }).click()
    await text(page, '还没有已发布的设备类型').waitFor()
    await fill('节点名称', '一号表')
    await click('添加端点')
    await fill('端点1名称', '主连接')
    await fill('端点1主机', 'one.example.org')
    await click('创建设备类型')
    assert.ok(await box(page, '节点类别').isDisabled())
    await fill('类型名称', '流量表')
    await click('添加属性')
    await fill('属性1字段键', 'FLOW!')
    await click('比较并预览')
    await page.getByText(/请检查输入内容和长度/).waitFor()
    assert.equal(published.length, 0)
    await fill('属性1字段键', 'flow')
    await click('比较并预览')
    await confirm('确认发布', '发布版本 1')
    await text(page, '设备 · 流量表 · 版本 1').waitFor()
    assert.equal(await field(page, '节点名称').inputValue(), '一号表')
    assert.equal(await field(page, '端点1主机').inputValue(), 'one.example.org')
    await choose(page, '端点1绑定能力', '属性 · flow')
    await page.keyboard.press('Escape')
    await fill('端点1主机', 'https://one.example.org/path')
    const [invalid] = await Promise.all([page.waitForResponse('**/api/v1/nodes/save'), click('保存节点')])
    assert.equal(invalid.status(), 400)
    await page.getByText(/请检查输入内容和长度/).waitFor()
    assert.equal(published.length, 1)
    assert.equal(saves.length, 1)
    assert.deepEqual(await api(page, url, 'nodes'), [])
    await fill('端点1主机', 'one.example.org')
    for (let i = 2; i <= 14; i++) {
      await click('添加端点')
      await fill('端点' + i + '名称', '备用连接' + i)
      await fill('端点' + i + '主机', 'endpoint-' + i + '.' + 'l'.repeat(40) + '.example.org')
    }
    // Even a long endpoint list stays on the form, without a second
    // modal masking corrections or the two available save actions.
    assert.equal(await page.getByRole('dialog').count(), 0)
    for (const name of ['取消', '登记并继续', '保存节点']) {
      await button(page, name).scrollIntoViewIfNeeded()
      const rect = await button(page, name).boundingBox()
      assert.ok(rect.y >= 0 && rect.y + rect.height <= viewport.height)
    }
    await noOverflow(page)
    await page.route('**/api/v1/nodes/save', r => r.abort('failed'), { times: 1 })
    await click('登记并继续')
    const warning = page.getByText(/登记结果未确认/)
    await warning.waitFor()
    const bounds = await warning.boundingBox()
    assert.ok(bounds.y >= 0 && bounds.y + bounds.height <= viewport.height)
    assert.equal(await field(page, '节点名称').inputValue(), '一号表')
    assert.deepEqual(await api(page, url, 'nodes'), [])
    assert.ok(await button(page, '保存节点').isDisabled())
    await click('已核实未登记')
    await click('登记并继续')
    await page.getByText(/已登记「一号表」/).waitFor()
    await empty()
    await fill('节点名称', '二号表')
    await click('保存节点')
    await text(page, '已保存 二号表 · 修订 1').waitFor()
    assert.equal(new URL(page.url()).searchParams.has('register'), false)
    assert.equal(published.length, 1)
    assert.equal(saves.length, 4)
    assert.deepEqual(saves[1], saves[2])
    assert.equal(saves[2].endpoints.length, 14)
    assert.match(keys[1], /^[0-9a-f-]{36}$/)
    assert.equal(keys[1], keys[2], 'network retry changed the creation key')
    assert.notEqual(keys[2], keys[3], 'next node reused the key')
    const [meter] = await api(page, url, 'nodes/types')
    assert.equal(meter.version, 1)
    assert.deepEqual(saves[3], { action: 'create', id: '', revision: 0, name: '二号表', typeId: meter.id, version: 1, endpoints: [] })
    const nodes = await api(page, url, 'nodes')
    assert.equal(nodes.length, 2)
    assert.notEqual(nodes[0].id, nodes[1].id)
    const created = page.getByRole('link', { name: '查看新节点' })
    await created.waitFor()
    assert.equal(await created.getAttribute('href'), directory + '?node=' + nodes.find(n => n.name === '二号表').id)
    await noOverflow(page)
    for (const node of nodes) {
      assert.equal(node.typeId, meter.id)
      assert.equal(node.version, 1)
      await page.goto(url + directory + '?node=' + node.id)
      await page.getByRole('link', { name: '核对接入' }).click()
      await text(page, '待签发注册码').waitFor()
      assert.equal(new URL(page.url()).searchParams.get('node'), node.id)
    }

    // A registration-only principal may choose a released type without
    // reading nodes or reaching either publication endpoint.
    const [types] = await Promise.all([
      limited.waitForResponse('**/api/v1/nodes/types'), button(limited, '刷新类型').click(),
    ])
    assert.ok((await types.json()).some(t => t.id === meter.id && t.version === meter.version))
    // The built-in option keeps the picker mounted during refresh. Wait for
    // the form to accept keyboard input before opening the new catalogue.
    await limited.waitForFunction(() => {
      const picker = document.querySelector('[aria-label="选择节点类型"]')
      return picker && !picker.closest('[inert]')
    })
    await choose(limited, '选择节点类型', '流量表 · 版本 1')
    await field(limited, '节点名称').fill('受限登记')
    await limited.route('**/api/v1/nodes/save', r => r.abort('failed'), { times: 1 })
    await button(limited, '保存节点').click()
    await limited.getByText(/请联系有查看权限的成员/).waitFor()
    await noOverflow(limited)
    assert.equal(await button(limited, '返回核对').count(), 0)
    await button(limited, '已核实未登记').click()
    await button(limited, '保存节点').click()
    await text(limited, '已保存 受限登记 · 修订 1').waitFor()
    assert.equal(await limited.getByRole('link', { name: '查看新节点' }).count(), 0)
    assert.deepEqual(forbidden, [])

    // A type publication committed, but its response was lost. Never replay it.
    await page.goto(url + '/console/devices')
    await button(page, '添加新设备').click()
    await page.getByRole('link', { name: '登记设备节点' }).click()
    await fill('节点名称', '一号机')
    await click('创建设备类型')
    assert.ok(await box(page, '节点类别').isDisabled())
    await fill('类型名称', '采集机')
    await click('比较并预览')
    await page.route('**/api/v1/nodes/types/publish', async r => {
      const response = await r.fetch()
      assert.equal(response.status(), 200)
      await r.abort('failed')
    }, { times: 1 })
    await confirm('确认发布', '发布版本 1')
    await page.getByText(/发布结果未确认/).waitFor()
    await noOverflow(page)
    assert.ok(await button(page, '比较并预览').isDisabled())
    await click('返回核对已发布类型')
    assert.equal(await field(page, '节点名称').inputValue(), '一号机')
    await choose(page, '选择节点类型', '采集机 · 版本 1')
    await click('添加端点')
    await fill('端点1端口', '443')
    await fill('端点1名称', '状态接口')
    await fill('端点1主机', 'status.example.org')
    await click('保存节点')
    await text(page, '已保存 一号机 · 修订 1').waitFor()
    assert.equal(published.length, 2)
    assert.equal(saves.at(-1).endpoints[0].port, 443)

    // New releases cannot silently replace the selected contract, even if
    // they appear after selection. Preserve historical pins only after review.
    const row = page.locator('[data-list-row]').filter({ has: text(page, '一号表') })
    await button(row, '按同类新增').click()
    await text(page, '设备 · 流量表 · 版本 1').waitFor()
    await empty()
    await fill('节点名称', '三号表')
    const before = saves.length
    await api(page, url, 'nodes/types/publish', { definition: { ...meter, name: '新流量表' } })
    await click('保存节点')
    await page.getByText(/原选版本 1，最新版本 2/).waitFor()
    assert.equal(saves.length, before)
    assert.ok(await button(page, '保存节点').isDisabled())
    await click('沿用版本 1')
    await click('保存节点')
    await text(page, '已保存 三号表 · 修订 1').waitFor()
    assert.equal(saves.at(-1).version, 1)
    await page.route('**/api/v1/nodes/types/version', r => r.fulfill({
      status: 403, json: { code: 'permission_denied', requestId: '' },
    }), { times: 1 })
    await button(row, '按同类新增').click()
    await page.getByText(/无法核对原版本/).waitFor()
    await fill('节点名称', '准备切换')
    assert.equal(await button(page, '沿用版本 1').count(), 0)
    assert.ok(await button(page, '保存节点').isDisabled())
    await click('改用版本 2')
    await text(page, '设备 · 新流量表 · 版本 2').waitFor()
    await click('添加端点')
    await fill('端点1主机', 'old.example.org')
    await choose(page, '端点1绑定能力', '属性 · flow')
    await page.keyboard.press('Escape')
    await choose(page, '选择节点类型', '采集机 · 版本 1')
    await confirm('取消', '核对类型变化')
    assert.equal(await field(page, '端点1主机').inputValue(), 'old.example.org')
    await choose(page, '选择节点类型', '采集机 · 版本 1')
    await confirm('确认切换', '核对类型变化')
    await text(page, '设备 · 采集机 · 版本 1').waitFor()
    assert.equal(await field(page, '端点1主机').inputValue(), 'old.example.org')
    await text(page, '属性 · flow').filter({ visible: true }).first().waitFor({ state: 'hidden' })
    assert.equal(await page.locator('.ant-select-selection-item[title="属性 · flow"]').count(), 0)
    await click('取消')

    // An acknowledged HTTP write with a lost response must become visible
    // after returning to the list, without replaying the same registration.
    await button(row, '按同类新增').click()
    await click('改用版本 2')
    await fill('节点名称', '回执丢失')
    await page.route('**/api/v1/nodes/save', async r => {
      const response = await r.fetch()
      assert.equal(response.status(), 200)
      await r.abort('failed')
    }, { times: 1 })
    await click('保存节点')
    await page.getByText(/登记结果未确认/).waitFor()
    assert.ok(await button(page, '保存节点').isDisabled())
    await click('返回核对')
    await text(page, '回执丢失').waitFor()
    assert.equal(saves.filter(v => v.name === '回执丢失').length, 1)
    assert.equal((await api(page, url, 'nodes')).filter(v => v.name === '回执丢失').length, 1)

    // Verify both the list position and the restored keyword.
    for (let i = 0; i < 15; i++) await api(page, url, 'nodes/save', {
      change: { action: 'create', name: '备机' + i, typeId: meter.id, version: 2, endpoints: [] },
    })
    await page.goto(url + directory)
    await fill('搜索节点', '备机')
    const last = page.locator('[data-list-row]').last()
    await last.scrollIntoViewIfNeeded()
    const id = await last.getAttribute('data-list-row')
    const top = await page.evaluate(() => scrollY)
    assert.ok(top > 0)
    await button(last, '按同类新增').click()
    await text(page, '设备 · 新流量表 · 版本 2').waitFor()
    await empty()
    await click('取消')
    const restored = async () => {
      await page.waitForFunction(id => document.activeElement.dataset.listRow === id, id)
      assert.equal(await field(page, '搜索节点').inputValue(), '备机')
      assert.ok(Math.abs(await page.evaluate(() => scrollY) - top) < 2)
      await noOverflow(page)
    }
    await restored()
    await button(last, '按同类新增').click()
    await fill('节点名称', '未提交的草稿')
    const mobile = await button(page, '打开导航').isVisible()
    if (mobile) await click('打开导航')
    await page.getByRole('link', { name: '工作台', exact: true }).filter({ visible: true }).click()
    if (mobile) await discardAndReturn(page, url, restored)
    else {
      await click('放弃并离开')
      await page.waitForURL(url + '/console/home')
      await page.goBack()
      await restored()
    }
    assert.deepEqual(unexpected, [])
    assert.deepEqual(errors, [])
    await Promise.all([admin, page, limited].map(p => p.close()))
    console.log('Node intake at ' + viewport.width + ' px passed with two devices, SSH, retries, restrictions, pinned versions and list return')
  }, run => run('setup-code'), 'complete')
}

export async function checkIntake(browser) {
  for (const viewport of viewports) await checkWidth(browser, viewport)
}
