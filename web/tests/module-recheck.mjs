import assert from 'node:assert/strict'
import { renameSync } from 'node:fs'
import { join } from 'node:path'
import { api, assign, button, field, noOverflow, text, verifyCopy } from './live.mjs'

const modules = '**/api/v1/modules'
const current = page => page.locator('main [role=group][aria-current=true]')

export async function visibleRecheck(page, row) {
  const recheck = button(row, '重新检查')
  const { width, height } = page.viewportSize()
  // Focus is set in the same navigation pass as the scroll. Read the
  // settled position without scrolling the page on the test's behalf.
  await recheck.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))))
  const bounds = await recheck.boundingBox()
  assert.ok(bounds && bounds.x >= 0 && bounds.y >= 0 && bounds.x + bounds.width <= width && bounds.y + bounds.height <= height,
    width + 'px: recheck outside the viewport ' + JSON.stringify(bounds))
  assert.ok(await recheck.evaluate(el => {
    const box = el.getBoundingClientRect()
    return el.contains(document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2))
  }))
  return Math.round(bounds.y)
}

export async function recheckInView(page, row) {
  await visibleRecheck(page, row)
  const recheck = button(row, '重新检查')
  const old = page.url()
  const [request] = await Promise.all([page.waitForRequest(modules), recheck.press('Enter')])
  assert.equal(request.method(), 'GET')
  await text(row, '加载状态无变化').waitFor()
  await recheck.and(page.locator(':focus')).waitFor()
  assert.ok(Date.parse(await row.locator('time').getAttribute('datetime')))
  assert.equal(page.url(), old)
  await noOverflow(page)
}

async function holdRead(page, start) {
  const ready = Promise.withResolvers()
  const release = Promise.withResolvers()
  const finished = Promise.withResolvers()
  await page.route(modules, async route => {
    const response = await route.fetch()
    ready.resolve()
    await release.promise
    try { await route.fulfill({ response }) } finally { finished.resolve() }
  }, { times: 1 })
  await start()
  await ready.promise
  return async () => { release.resolve(); await finished.promise }
}

export async function exerciseChecks(admin, viewer, url, observer, runtime) {
  const ai = url + '/console/modules?module=ai&check='
  const address = ai + 'agent_file'
  const row = current(admin)
  const recheck = button(row, '重新检查')
  const repeat = () => recheck.press('Enter')
  // Session startup, reconnect and revocation are separately exercised against
  // the real stream. Isolate the two deliberate, overlapping row reads here.
  const stream = '**/api/v1/me/events'
  await admin.route(stream, route => route.fulfill({ status: 204 }))
  try {
    await admin.goto(address)
    await row.and(admin.locator(':focus')).waitFor()
    await recheckInView(admin, row)
    const original = await row.locator('time').getAttribute('datetime')
    await admin.route(modules, route => route.fulfill({ status: 503, body: 'ignored proxy response' }), { times: 1 })
    await repeat()
    await row.getByText(/检查失败.*旧结果/).waitFor()
    await text(row, '已就绪').waitFor()
    assert.equal(await row.locator('time').getAttribute('datetime'), original)
    assert.ok(await recheck.evaluate(el => el === document.activeElement))
    assert.equal(await button(row, '复制处理清单').count(), 0)
    assert.ok(await button(admin.getByRole('group', { name: 'ai', exact: true }), '预检启用').isDisabled())
    await recheckInView(admin, row)
    assert.equal(await row.getByText(/旧结果/).count(), 0)

    // Only a synthetic, unexecuted fixture in the disposable test directory.
    const script = join(runtime.root, 'worker.mjs')
    const parked = join(runtime.root, 'not-loaded.mjs')
    const late = await holdRead(admin, repeat)
    await text(row, '正在重新检查…').waitFor()
    renameSync(script, parked)
    try {
      await repeat()
      await text(row, '加载状态有变化').waitFor()
      await text(row, '未就绪').waitFor()
    } finally {
      renameSync(parked, script)
      await late()
    }
    await text(row, '未就绪').waitFor()
    assert.ok(await recheck.evaluate(el => el === document.activeElement))
    await repeat()
    await text(row, '已就绪').waitFor()
    await text(row, '加载状态有变化').waitFor()
    const lateFocus = await holdRead(admin, repeat)
    await field(admin, '查找模块').focus()
    await lateFocus()
    await text(row, '加载状态无变化').waitFor()
    assert.ok(await field(admin, '查找模块').evaluate(el => el === document.activeElement))

    const lateTarget = await holdRead(admin, repeat)
    await field(admin, '查找模块').fill('catalog')
    await lateTarget()
    await admin.getByRole('group', { name: 'catalog', exact: true }).waitFor()
    assert.equal(await row.count(), 0)
    assert.equal(new URL(admin.url()).search, '')

    await admin.goto(ai + 'model_catalog')
    await row.and(admin.locator(':focus')).waitFor()
    const handoff = [
      '在线配置 · AI 模型目录',
      '当前空间与系统预设 · 1 项。已加载模型目录，尚未验证凭据及模型响应。',
      '进入 AI 助手 → 模型设置，登记模型、绑定凭据并测试连接。保存后在此重新检查。',
    ].join('\n')
    // Counts can change without the readiness boolean changing. Extra host
    // fields must not be serialized into the copied text or its fallback.
    await admin.route(modules, async route => {
      const list = await (await route.fetch()).json()
      const catalog = list.find(m => m.id === 'ai').checks.find(c => c.code === 'model_catalog')
      Object.assign(catalog, { count: 2, path: runtime.root, token: 'redacted-fixture', target: 'private-model.invalid' })
      await route.fulfill({ json: list })
    }, { times: 1 })
    await repeat()
    await text(row, '2 项').waitFor()
    await text(row, '加载状态有变化').waitFor()
    await verifyCopy(admin, '复制处理清单', handoff.replace('1 项', '2 项'), row)
    await repeat()
    await text(row, '1 项').waitFor()
    await text(row, '加载状态有变化').waitFor()
    await admin.evaluate(() => Object.defineProperty(navigator, 'clipboard', {
      configurable: true, value: { writeText: async () => { throw new Error('denied') } },
    }))
    await button(row, '复制处理清单').press('Enter')
    const manual = field(row, '处理清单')
    await manual.waitFor()
    assert.equal(await manual.inputValue(), handoff)
    assert.ok(await manual.evaluate(el => el.readOnly))
    await noOverflow(admin)
    // A denial cannot fall back to a stale snapshot or leave a copy dialog.
    await admin.route(modules, route => route.fulfill({ status: 403, json: { code: 'permission_denied' } }), { times: 1 })
    await repeat()
    await admin.getByText(/当前无权查看模块/).waitFor()
    assert.equal(await field(admin, '处理清单').count(), 0)
    assert.equal(await admin.getByText(/MATRESTRA_AI_MODELS/).count(), 0)
    await admin.goto(address)
    await row.and(admin.locator(':focus')).waitFor()
    await admin.route(modules, route => route.fulfill({ json: [] }), { times: 1 })
    await repeat()
    await text(admin, '当前安装包未提供该自检项，请联系部署管理员核对。').waitFor()
    assert.equal(await row.count(), 0)
    assert.equal(await button(admin, '复制处理清单').count(), 0)
  } finally {
    await admin.unroute(stream)
  }

  // A delayed success from the old grant cannot restore a removed page.
  const grant = await assign(admin, url, observer.id, '临时查看模块', ['platform.modules'])
  const gateway = Promise.withResolvers()
  await viewer.route(stream, async route => { await gateway.promise; await route.continue() }, { times: 1 })
  const focused = current(viewer).and(viewer.locator(':focus'))
  try {
    await viewer.goto(address)
    await focused.waitFor()
    const checked = viewer.waitForResponse(modules)
    gateway.resolve()
    await (await checked).finished()
    await focused.waitFor()
  } finally { gateway.resolve() }
  const release = await holdRead(viewer, () => button(current(viewer), '重新检查').click())
  try {
    await api(admin, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
    await text(viewer, '没有访问权限').waitFor()
  } finally { await release() }
  assert.equal(await current(viewer).count(), 0)
  assert.equal(await button(viewer, '复制处理清单').count(), 0)
  await api(viewer, url, 'modules', undefined, 403)
  console.log('Host check ordering, changed readiness, stale retry, handoff and revocation passed')
}
