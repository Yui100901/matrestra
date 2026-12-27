import assert from 'node:assert/strict'
import { button, noOverflow } from './live.mjs'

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

const path = '**/api/v1/iam/authorization'
export const recheck = page => page.evaluate(() => window.recheckAuthorization())

export async function checkWhileReading(page, review, action, name, fail = false) {
  const submit = button(review, action)
  const blocked = Promise.withResolvers()
  const writes = []
  function record(r) {
    if (r.method() === 'POST' && r.url().includes('/api/v1/iam/')) writes.push(new URL(r.url()).pathname)
  }
  async function masked() {
    assert.ok(await submit.isDisabled())
    assert.ok(!(await review.innerText()).includes(name))
  }
  page.on('request', record)
  try {
    assert.ok((await review.innerText()).includes(name))
    await page.route(path, async route => {
      const response = await route.fetch()
      await blocked.promise
      await route.fulfill({ response })
    }, { times: 1 })
    const reading = page.waitForRequest(path)
    await recheck(page)
    await reading
    await review.getByText(/正在核对权限目录/).waitFor()
    await masked()
    await submit.click({ force: true })
    await page.keyboard.press('Enter')
    await noOverflow(page)
    if (fail) {
      // Fail the later check first, then release the earlier labelled result.
      await page.route(path, route => route.fulfill({ status: 503, json: { code: 'unavailable' } }), { times: 1 })
      await recheck(page)
      const retry = button(review, '重试核对')
      await retry.waitFor()
      const stale = page.waitForResponse(path)
      blocked.resolve()
      await (await stale).finished()
      await page.evaluate(() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))))
      await masked()
      await retry.click()
    } else blocked.resolve()
    await review.getByText(name, { exact: false }).first().waitFor()
    assert.ok(await submit.isEnabled())
    assert.deepEqual(writes, [])
  } finally {
    blocked.resolve()
    page.off('request', record)
  }
}

export async function changedTarget(page, review, id, action = '确认提交') {
  await page.route(path, async route => {
    const response = await route.fetch()
    const json = await response.json()
    for (const target of json.targets) if (target.id === id) target.revision++
    await route.fulfill({ response, json })
  }, { times: 1 })
  await recheck(page)
  await review.getByText(/授权记录(?:已更新|、范围或有效期已变化)/).waitFor()
  assert.ok(await button(review, action).isDisabled())
  await button(review, '取消').click()
  await review.waitFor({ state: 'hidden' })
}
