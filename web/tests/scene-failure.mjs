import assert from 'node:assert/strict'
import { button, field, noOverflow, settledDialog, text, verifyCopy } from './live.mjs'

// Separate from the normal replay. Change one field in transit on a disposable
// host so the UI receives the real status, error and server request ID.
const path = '**/api/v1/scenes/preview'
async function reject(page, action, recheck, previous = null) {
  const writes = await page.evaluateHandle(() => {
    const counter = { n: 0 }
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true, value: { writeText: async () => { counter.n++ } },
    })
    return counter
  })
  await page.route(path, async route => {
    const data = route.request().postDataJSON()
    if (data.instance) {
      if (recheck) data.instance.revision--
      else data.instance.bindings = []
    } else {
      if (recheck) data.operation.ref.version--
      else data.operation.entry = ''
    }
    const response = await route.fetch({ postData: data, maxRedirects: 0 })
    await route.fulfill({ response })
  }, { times: 1 })
  const [response] = await Promise.all([page.waitForResponse(path), action()])
  const status = recheck ? 409 : 400
  assert.equal(response.status(), status)
  const id = response.headers()['x-request-id']
  assert.ok(/^[A-Z2-7]{26}$/.test(id) && (await response.json()).requestId === id)
  const scope = recheck ? page.getByRole('dialog') : page.getByRole('region', { name: '场景配置' })
  const panel = scope.locator('details').filter({ hasText: '查看预览排查信息' })
  await panel.waitFor()
  assert.equal(await panel.getAttribute('open'), null)
  await text(panel, '查看预览排查信息').click()
  const raw = await panel.locator('pre').innerText()
  const info = JSON.parse(raw)
  assert.ok(info.requestId === id)
  assert.equal(info.requestIdSource, 'matched')
  assert.ok(info.previewRequestId === previous)
  assert.equal(info.status, status)
  assert.equal(info.code, recheck ? 'conflict' : 'invalid_input')
  assert.equal(info.sequence, recheck ? 3 : 1)
  assert.equal(info.phase, recheck ? 'recheck' : 'initial')
  assert.deepEqual({ width: info.width, height: info.height }, page.viewportSize())
  assert.deepEqual([info.templateVersion, info.instanceRevision], [1, 1])
  // The summary describes the browser draft, not our edited copy in transit.
  const { instance, operation } = response.request().postDataJSON()
  const check = recheck ? null : instance ? 'binding' : 'flow_target'
  assert.equal(response.headers()['x-matrestra-scene-check'] ?? null, check)
  assert.equal(info.validation, check)
  if (!recheck) await panel.getByText(instance ? /核对实例信息/ : /重新选择流程、版本和固定入口/).waitFor()
  if (instance) {
    assert.deepEqual([info.bindingCount, info.distinctTargets], [2, 2])
    assert.ok(!raw.includes(instance.id) && !raw.includes(instance.name) && !raw.includes(instance.bindings[0].target))
  } else {
    assert.deepEqual([info.graphVersion, info.hasEntry, info.operationVersion, info.bindingRevision], [2, true, 1, 1])
    assert.deepEqual([info.inputCount, info.outputCount], [0, 0])
    assert.ok(!raw.includes(operation.graphId) && !raw.includes(operation.name) && !raw.includes(operation.ref.instanceId))
  }
  assert.equal((await writes.jsonValue()).n, 0)
  await writes.dispose()
  await verifyCopy(page, '复制排查信息', raw, panel)
  await noOverflow(page)
  if (!recheck) {
    const name = field(page, instance ? '实例名称' : '操作名称')
    await name.fill((await name.inputValue()) + '更新')
    await text(page, '上次失败对应修改前的内容，请按当前内容重新预览。').waitFor()
    assert.ok(await panel.locator('pre').innerText() === raw)
  }
  if (recheck) {
    // Stress the unbroken ID even when this run happened to get narrow letters.
    const warning = scope.locator('.ant-alert-error')
    await warning.evaluate(el => { el.style.letterSpacing = '5px' })
    await noOverflow(page)
    await warning.evaluate(el => { el.style.removeProperty('letter-spacing') })
  }
}

export async function previewFailures(page) {
  const preview = () => button(page, '预览变更').click()
  await reject(page, preview, false)
  assert.equal(await page.getByRole('dialog').count(), 0)
  const [accepted] = await Promise.all([page.waitForResponse(path), preview()])
  const id = accepted.headers()['x-request-id']
  assert.ok(accepted.ok() && /^[A-Z2-7]{26}$/.test(id))
  assert.equal(accepted.headers()['x-matrestra-scene-check'], undefined)
  const dialog = await settledDialog(page)
  const confirm = button(dialog, '确认执行')
  assert.equal(await text(page, '查看预览排查信息').count(), 0)
  const [review, cancel] = await Promise.all([
    page.waitForResponse('**/api/v1/scenes/review'),
    page.waitForResponse('**/api/v1/me/confirmations/cancel'),
    reject(page, () => confirm.click(), true, id),
  ])
  const ticket = await review.json()
  assert.equal(cancel.status(), 200)
  assert.ok(ticket.token && cancel.request().postDataJSON().token === ticket.token, 'wrong confirmation canceled')
  assert.ok(await confirm.isDisabled())
  await button(dialog, '取消').click()
  await dialog.waitFor({ state: 'hidden' })
  assert.equal(await text(page, '查看预览排查信息').count(), 0)
}

// Proxy failure controls only. The preceding real-service failures verify
// the status, error code and IDs returned by the application itself.
export async function proxyFailures(page) {
  const header = 'A'.repeat(26), other = 'B'.repeat(26), hidden = 'proxy-detail-must-not-appear'
  const scope = page.getByRole('region', { name: '场景配置' })
  for (const [body, source] of [
    ['<p>' + hidden + '</p>', 'header'],
    [JSON.stringify({ code: 'invalid_input', requestId: other, detail: hidden }), 'mismatch'],
    [JSON.stringify({ code: 'invalid_input', requestId: [hidden] }), 'header'],
  ]) {
    await page.route(path, route => route.fulfill({ status: 400, body,
      headers: { 'X-Request-ID': header, 'X-Matrestra-Scene-Check': 'template_inputs' },
    }), { times: 1 })
    const [response] = await Promise.all([page.waitForResponse(path), button(page, '预览变更').click()])
    assert.equal(response.status(), 400)
    const panel = scope.locator('details').filter({ hasText: '查看预览排查信息' })
    await text(panel, '查看预览排查信息').click()
    const raw = await panel.locator('pre').innerText()
    const info = JSON.parse(raw)
    const message = await scope.locator('.ant-alert-error').innerText()
    const match = source === 'header'
    assert.ok(info.requestId === (match ? header : null), 'proxy request ID was misattributed or lost')
    assert.equal(info.requestIdSource, source)
    assert.equal(info.previewRequestId, null)
    assert.equal(info.validation, null)
    assert.ok(message.includes(header) === match)
    if (!match) await panel.getByText(/请求编号不一致/).waitFor()
    assert.ok([raw, message].every(s => !s.includes(hidden) && !s.includes(other)))
    assert.equal(await page.getByRole('dialog').count(), 0)
    await verifyCopy(page, '复制排查信息', raw, panel)
  }
}
