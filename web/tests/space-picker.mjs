import assert from 'node:assert/strict'
import { api, settledMenu } from './live.mjs'
import { pauseResponse, resumeResponse } from './authorization-checks.mjs'

// Use the real notification for the new space. Hold it until the user has
// highlighted a destination, after the local save already refreshed /me.
export async function observeSpaces(page) {
  await page.addInitScript(() => {
    const on = EventSource.prototype.addEventListener
    EventSource.prototype.addEventListener = function (type, callback, ...args) {
      if (type !== 'spaces' || !this.url.endsWith('/me/events')) return on.call(this, type, callback, ...args)
      window.recheckSpaces = () => this.dispatchEvent(new Event(type))
      on.call(this, 'ready', () => { window.spaceConnection = true }, { once: true })
      return on.call(this, type, event => {
        if (!window.holdSpaces) return callback.call(this, event)
        window.holdSpaces = false
        window.releaseSpaces = () => callback.call(this, event)
      }, ...args)
    }
  })
}

export async function switchAfterCheck(page, url, box) {
  const before = await api(page, url, 'me')
  assert.equal(before.space.slug, 'east')
  const west = before.spaces.find(space => space.slug === 'west')
  assert.ok(west)
  const match = r => r.method() === 'POST' && new URL(r.url()).pathname === '/api/v1/me/switch'
  let calls = 0
  function record(r) { if (match(r)) calls++ }
  page.on('request', record)
  try {
    // An explicit Escape during the first read must also survive a
    // delayed response. Then repeat the notification on the same stream.
    for (const cancel of [true, false]) {
      await box.press('Enter')
      const menu = await settledMenu(page, box, '切换空间')
      await page.keyboard.press('ArrowDown')
      const selected = menu.locator('.ant-select-item-option-active').getByText('西侧空间 · west', { exact: true })
      await selected.waitFor()
      await page.waitForFunction(() => !!window.releaseSpaces)
      await pauseResponse(page, '/api/v1/me')
      await page.evaluate(first => first ? window.releaseSpaces() : window.recheckSpaces(), cancel)
      await page.waitForFunction(() => !!window.finishInspection && !!document.querySelector('[inert] input[aria-label="切换空间"]'))
      await selected.waitFor({ state: 'hidden' })
      await page.keyboard.press(cancel ? 'Escape' : 'Enter')
      await resumeResponse(page)
      if (cancel) await box.and(page.locator('[aria-expanded=false]')).waitFor()
      else {
        await box.and(page.locator(':focus')).waitFor()
        await selected.waitFor()
      }
      assert.equal(calls, 0)
    }
    const [response] = await Promise.all([
      page.waitForResponse(r => match(r.request())),
      page.keyboard.press('Enter'),
    ])
    assert.equal(response.status(), 200)
    const command = response.request().postDataJSON()
    assert.deepEqual(Object.keys(command), ['id'])
    assert.ok(command.id === west.id)
    await page.waitForURL(url + '/console/home')
    const after = await api(page, url, 'me')
    assert.ok(after.space.id === west.id && after.viewKey !== before.viewKey)
    assert.equal(calls, 1)
  } finally {
    await page.evaluate(() => window.finishInspection?.())
    page.off('request', record)
  }
}
