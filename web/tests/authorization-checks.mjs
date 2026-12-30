import assert from 'node:assert/strict'
import { shortID } from '../src/patterns/identifier.ts'
import { box, button, noOverflow, settledDialog } from './live.mjs'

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

// Delay one parsed response unless the test explicitly needs multiple
// in-flight reads. Keep their complete bodies inside the browser.
export async function pauseResponse(page, suffix, { all = false } = {}) {
  await page.evaluate(({ path, all }) => {
    const json = Response.prototype.json
    const held = []
    function finish(keep = 0) {
      if (Response.prototype.json === intercept) Response.prototype.json = json
      for (const release of held.splice(keep)) release()
      finish.count = held.length
      if (!held.length) delete window.finishInspection
    }
    async function intercept() {
      // A newer failure must reach the app while earlier successes are held.
      if (!this.url.endsWith(path) || (all && !this.ok)) return json.call(this)
      if (!all) Response.prototype.json = json
      const result = await json.call(this)
      if (all && Response.prototype.json !== intercept) return result
      await new Promise(done => {
        held.push(done)
        finish.count = held.length
        window.finishInspection = finish
      })
      return result
    }
    Response.prototype.json = intercept
  }, { path: suffix, all })
}

// A change notification can overlap a connection ready event. Exercise
// the overlap even when the real connection needs only one check.
export async function holdDirectoryChecks(page) {
  await pauseResponse(page, '/iam/authorization', { all: true })
  for (const count of [1, 2]) {
    await recheck(page)
    await page.waitForFunction(n => window.finishInspection?.count >= n, count)
  }
}

export async function resumeResponse(page, keep = 0) {
  await page.evaluate(count => {
    window.finishInspection(count)
    return new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done)))
  }, keep)
}

// A real directory check can start between any two reads of the dialog.
// Require all labels and an enabled submit button in the same render.
export async function checkReviewLabels(review, action, names) {
  const enabled = review.page().getByRole('button', { name: action, exact: true, disabled: false })
  let ready = review.filter({ has: enabled })
  for (const name of names) ready = ready.filter({ hasText: name })
  const summary = await ready.innerText()
  for (const name of names) assert.ok(summary.includes(name))
}

// A second directory read can mask names with IDs after the first one
// has finished. Match and read all selected members in the same render.
export async function checkGroupMembers(page, names) {
  let label = page.locator('label').filter({ has: box(page, '组成员') })
  for (const name of names) label = label.filter({ hasText: name })
  const tags = await label.evaluate(el =>
    Array.from(el.querySelectorAll('.ant-select-selection-item-content'), tag => tag.textContent))
  assert.deepEqual(tags.sort(), names.toSorted())
}

export async function checkWhileReading(page, review, action, target, fail = false) {
  const names = Array.isArray(target) ? target : [target]
  const submit = button(review, action)
  const writes = []
  function record(r) {
    if (r.method() === 'POST' && r.url().includes('/api/v1/iam/')) writes.push(new URL(r.url()).pathname)
  }
  async function masked() {
    assert.ok(await submit.isDisabled())
    const summary = await review.innerText()
    for (const name of names) assert.ok(!summary.includes(name))
    assert.equal(await review.locator('details').count(), 0)
    assert.equal(await button(review, '复制完整范围').count(), 0)
  }
  async function checkBlockedInput() {
    await masked()
    // A forced click does not wait for animation. A moving footer can
    // put Cancel at the disabled button's old coordinates. Exercise Enter
    // on the dialog, not on whichever other action previously had focus.
    await settledDialog(page)
    await submit.click({ force: true })
    await review.press('Enter')
    await noOverflow(page)
    assert.deepEqual(writes, [])
    await masked()
  }
  page.on('request', record)
  try {
    await checkReviewLabels(review, action, names)
    // A newer success would legitimately enable the actual submit button.
    // Keep every success pending while testing pointer and keyboard input.
    await holdDirectoryChecks(page)
    await review.getByText(/正在核对权限目录/).waitFor()
    await checkBlockedInput()
    if (fail) {
      // If a notification succeeds between locating the retry button and
      // pressing Enter, the button legitimately disappears. Keep the outage
      // until the actual activation, even if a new read replaces the button.
      const outage = await review.evaluateHandle(dialog => {
        const state = { retries: 0, events: new AbortController() }
        dialog.addEventListener('click', event => {
          if (event.target.closest('button')?.textContent === '重试核对') state.retries++
        }, { capture: true, signal: state.events.signal })
        return state
      })
      const retries = () => outage.evaluate(state => state.retries)
      const unavailable = async route => await retries() ? route.fallback() :
        route.fulfill({ status: 503, json: { code: 'unavailable' } })
      await page.route(path, unavailable)
      const retry = button(review, '重试核对')
      try {
        await recheck(page)
        await retry.waitFor()
        await resumeResponse(page)
        await checkBlockedInput()
        assert.equal(await retries(), 0)
        await retry.press('Enter')
        await checkReviewLabels(review, action, names)
        assert.equal(await retries(), 1)
      } finally {
        // This outage owns the page routes. A background read may still
        // need the retry counter before it can fulfill or pass through.
        await page.unrouteAll({ behavior: 'wait' })
        await outage.evaluate(state => state.events.abort())
        await outage.dispose()
      }
      assert.ok(await review.evaluate(el => el === document.activeElement))
      await page.keyboard.press('Enter')
    } else await resumeResponse(page)
    await checkReviewLabels(review, action, names)
    assert.deepEqual(writes, [])
  } finally {
    await page.evaluate(() => window.finishInspection?.())
    page.off('request', record)
  }
}

export async function changedTarget(page, review, id, action = '确认提交') {
  // The review can include retained whole-space grants alongside the target.
  const summary = review.locator('summary').filter({ hasText: shortID(id) })
  await summary.click()
  const coordinates = summary.locator('..')
  await button(coordinates, '复制完整范围').waitFor()
  assert.ok((await coordinates.locator('code').allTextContents()).includes(id))
  await page.route(path, async route => {
    const response = await route.fetch()
    const json = await response.json()
    for (const target of json.targets) if (target.id === id) target.revision++
    await route.fulfill({ response, json })
  }, { times: 1 })
  await recheck(page)
  await review.getByText(/授权记录(?:已更新|、范围或有效期已变化)/).waitFor()
  assert.ok(await button(review, action).isDisabled())
  assert.equal(await review.locator('details[open]').count(), 0)
  await button(review, '取消').click()
  await review.waitFor({ state: 'hidden' })
}
