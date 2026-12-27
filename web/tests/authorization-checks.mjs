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

// Delay just one parsed response. A subsequent request can fail while the
// older successful response, including its display names, is still pending.
export async function pauseResponse(page, suffix) {
  await page.evaluate(path => {
    const json = Response.prototype.json
    Response.prototype.json = async function () {
      if (!this.url.endsWith(path)) return json.call(this)
      Response.prototype.json = json
      const result = await json.call(this)
      await new Promise(done => { window.finishInspection = done })
      delete window.finishInspection
      return result
    }
  }, suffix)
}

export async function resumeResponse(page) {
  await page.evaluate(() => {
    window.finishInspection()
    return new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done)))
  })
}

export async function checkWhileReading(page, review, action, name, fail = false) {
  const submit = button(review, action)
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
    await pauseResponse(page, '/iam/authorization')
    await recheck(page)
    await page.waitForFunction(() => !!window.finishInspection)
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
      await resumeResponse(page)
      await masked()
      await retry.click()
    } else await resumeResponse(page)
    await review.getByText(name, { exact: false }).first().waitFor()
    assert.ok(await submit.isEnabled())
    assert.deepEqual(writes, [])
  } finally {
    await page.evaluate(() => window.finishInspection?.())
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
