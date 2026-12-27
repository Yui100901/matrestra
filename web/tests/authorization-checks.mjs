import assert from 'node:assert/strict'
import { button } from './live.mjs'

// Keep the real connection and repeat its ready notification only on demand.
// This exercises a normal identity recheck without changing the target itself.
export async function observeDirectory(page) {
  await page.addInitScript(() => {
    const on = EventSource.prototype.addEventListener
    EventSource.prototype.addEventListener = function (type, ...args) {
      if (type === 'ready' && this.url.endsWith('/me/events')) {
        window.recheckAuthorization = () => this.dispatchEvent(new Event(type))
      }
      return on.call(this, type, ...args)
    }
  })
}

export async function checkWhileReading(page, review, action, name, fail = false) {
  const submit = button(review, action)
  const path = '**/api/v1/iam/authorization'
  const blocked = Promise.withResolvers()
  const writes = []
  function record(r) {
    if (r.method() === 'POST' && r.url().includes('/api/v1/iam/')) writes.push(new URL(r.url()).pathname)
  }
  page.on('request', record)
  try {
    assert.ok((await review.innerText()).includes(name))
    await page.route(path, async route => {
      await blocked.promise
      if (fail) await route.fulfill({ status: 503, json: { code: 'unavailable' } })
      else await route.continue()
    }, { times: 1 })
    await page.evaluate(() => window.recheckAuthorization())
    await review.getByText(/正在核对权限目录/).waitFor()
    assert.ok(await submit.isDisabled())
    assert.ok(!(await review.innerText()).includes(name))
    await submit.click({ force: true })
    blocked.resolve()
    if (fail) {
      const retry = button(review, '重试核对')
      await retry.waitFor()
      assert.ok(await submit.isDisabled())
      assert.ok(!(await review.innerText()).includes(name))
      await retry.click()
    }
    await review.getByText(name, { exact: false }).first().waitFor()
    assert.ok(await submit.isEnabled())
    assert.deepEqual(writes, [])
  } finally {
    blocked.resolve()
    page.off('request', record)
  }
}
