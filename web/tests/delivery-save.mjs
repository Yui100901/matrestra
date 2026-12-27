import assert from 'node:assert/strict'
import { button, settledDialog } from './live.mjs'

// Observe only the save, never setup or authenticator enrollment.
export async function saveOnce(page, label, endpoint, double = false) {
  const path = '/api/v1/' + endpoint
  const unexpected = [], writes = []
  const watch = req => {
    const route = new URL(req.url()).pathname
    if (!route.startsWith('/api/v1/')) return
    if (/\/(review|authenticator|confirmations|password|login)(\/|$)/.test(route) ||
        /"(password|current|proof|code|token)"\s*:/i.test(req.postData() ?? '')) unexpected.push(route)
    if (/\/(apply|poll|prune|reconcile|lock|save|publish|run|start)$/.test(route)) writes.push(route)
  }
  page.on('request', watch)
  try {
    const target = button(page, label)
    const [response] = await Promise.all([page.waitForResponse('**' + path), double ?
      target.evaluate(el => { el.click(); el.click() }) : target.click()])
    assert.equal(response.status(), 200, endpoint)
    if (endpoint === 'engine/save') {
      const input = response.request().postDataJSON()
      if (input.id) assert.equal(input.requestId, undefined)
      else assert.match(input.requestId, /^[0-9a-f-]{36}$/)
    }
    assert.deepEqual(writes, [path])
    assert.deepEqual(unexpected, [])
    assert.equal(await page.locator('input[type="password"], input[autocomplete="one-time-code"]').count(), 0)
    return response.json()
  } finally { page.off('request', watch) }
}

export async function cancelImpact(page, expected, options) {
  const popup = await settledDialog(page, options)
  assert.equal(await popup.locator('input[type="password"], input[autocomplete="one-time-code"]').count(), 0)
  for (const value of expected) assert.ok((await popup.innerText()).includes(value), 'missing impact ' + value)
  await button(popup, '取消').click()
  await popup.waitFor({ state: 'hidden' })
}
