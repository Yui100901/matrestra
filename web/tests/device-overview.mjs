import assert from 'node:assert/strict'
import { api, button, field, noOverflow, text } from './live.mjs'

async function openOverview(operator, url, count) {
  const page = await operator.context().newPage()
  page.setDefaultTimeout(10000)
  await page.setViewportSize({ width: 320, height: 840 })
  const reads = []
  page.on('request', req => {
    const path = new URL(req.url()).pathname
    if (/^\/api\/v1\/(devices|telemetry|notices|events|nodes)(\/|$)/.test(path)) reads.push(path)
  })
  await page.goto(url + '/console/device-overview')
  await text(page, '符合条件 ' + count + ' 台').waitFor()
  await noOverflow(page)
  assert.deepEqual(reads, ['/api/v1/devices/overview'])
  return page
}

export async function unreadDevice(operator, url, id) {
  const page = await openOverview(operator, url, 1)
  const alerts = page.getByRole('button', { name: /未读告警与恢复/ })
  assert.match(await alerts.innerText(), /1 条 · 1 台/)
  await alerts.click()
  const row = page.locator('[data-list-row]').filter({ hasText: id })
  await row.getByRole('link', { name: '节点详情' }).click()
  await page.getByRole('region', { name: '接入进度' }).waitFor()
  assert.equal(page.url(), url + '/console/nodes?node=' + id)
  await button(page, '返回设备总览').click()
  await row.waitFor()
  assert.equal(await alerts.getAttribute('aria-pressed'), 'true')
  await row.getByRole('link', { name: /未读 1/ }).click()
  await text(page, '本节点通知').waitFor()
  assert.equal(new URL(page.url()).searchParams.get('node'), id)
  await button(page, '返回设备总览').click()
  await row.waitFor()
  assert.equal(await alerts.getAttribute('aria-pressed'), 'true')
  await row.getByRole('link', { name: '读数过期' }).click()
  await button(page, '实际与期望').waitFor()
  assert.equal(new URL(page.url()).searchParams.get('panel'), 'actual')
  await page.goBack()
  await row.waitFor()
  assert.equal(await alerts.getAttribute('aria-pressed'), 'true')
  await page.close()
}

export async function pendingDevices(operator, url, typeId) {
  for (let i = 0; i < 31; i++) {
    await api(operator, url, 'nodes/save', {
      change: { action: 'create', name: '候选设备' + String(i).padStart(2, '0'), typeId, version: 1, endpoints: [] },
    })
  }
  const page = await openOverview(operator, url, 34)
  const pending = page.getByRole('button', { name: /待接入/ })
  await pending.click()
  await text(page, '符合条件 31 台').waitFor()
  const keyword = field(page, '查找设备')
  await keyword.fill('候选设备')
  await keyword.press('Enter')
  await button(page, '下一页').click()
  await text(page, '候选设备30').waitFor()
  const row = page.locator('[data-list-row]')
  const id = await row.getAttribute('data-list-row')
  await row.getByRole('link', { name: '未登记' }).click()
  await button(page, '签发注册码').waitFor()
  assert.equal(new URL(page.url()).searchParams.get('node'), id)
  await page.goBack()
  await text(page, '候选设备30').waitFor()
  assert.equal(await pending.getAttribute('aria-pressed'), 'true')
  assert.equal(await keyword.inputValue(), '候选设备')
  assert.equal(await row.evaluate(v => v === document.activeElement), true)
  await noOverflow(page)
  await page.close()
}
