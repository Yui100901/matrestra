import assert from 'node:assert/strict'
import { button, noOverflow } from './live.mjs'

// Keep the real event stream. Repeat its ready notification on demand so
// the actual /me, permission and member reads run with no change of rights.
export async function enableRechecks(page) {
  await page.addInitScript(() => {
    const read = window.fetch
    window.fetch = async (...args) => {
      if (!window.delayDirectory || !String(args[0]).endsWith('/iam/authorization')) return read(...args)
      window.delayDirectory = false
      const response = await read(...args)
      await new Promise(resolve => { window.releaseDirectory = resolve })
      delete window.releaseDirectory
      return response
    }
    window.EventSource = class extends EventSource {
      constructor(...args) {
        super(...args)
        if (this.url.endsWith('/me/events')) window.recheck = () => this.dispatchEvent(new Event('ready'))
      }
    }
  })
}

const directory = '**/api/v1/iam/authorization'
const refresh = page => page.evaluate(() => window.recheck())

export async function checkDirectory(page, review, lamp, action, exerciseFailure = false) {
  const submit = button(review, action)
  const writes = []
  const record = request => {
    if (request.method() === 'POST' && request.url().includes('/api/v1/iam/')) writes.push(request.url())
  }
  page.on('request', record)
  const release = () => page.evaluate(() => window.releaseDirectory?.())
  try {
    await page.evaluate(() => { window.delayDirectory = true })
    await refresh(page)
    await page.waitForFunction(() => !!window.releaseDirectory)
    await review.getByText(/正在核对权限目录/).waitFor()
    assert.ok(await submit.isDisabled())
    assert.ok(!(await review.innerText()).includes(lamp.name))
    await submit.click({ force: true })
    await page.keyboard.press('Enter')
    await noOverflow(page)
    if (exerciseFailure) {
      // A newer failed read must win over an older labelled response.
      await page.route(directory, route => route.fulfill({ status: 503, json: { code: 'unavailable' } }), { times: 1 })
      await refresh(page)
      const retry = button(review, '重试核对')
      await retry.waitFor()
      await release()
      await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
      assert.ok(await submit.isDisabled())
      assert.ok(!(await review.innerText()).includes(lamp.name))
      await retry.click()
    } else await release()
    await review.getByText(lamp.name + ' / 设备', { exact: false }).first().waitFor()
    assert.ok(await submit.isEnabled())
    assert.deepEqual(writes, [])
  } finally {
    await release()
    page.off('request', record)
  }
}

export async function changedTarget(page, review, lamp) {
  await page.route(directory, async route => {
    const response = await route.fetch()
    const json = await response.json()
    for (const target of json.targets) if (target.id === lamp.id) target.revision++
    await route.fulfill({ response, json })
  }, { times: 1 })
  await refresh(page)
  await review.getByText(/授权记录已更新/).waitFor()
  assert.ok(await button(review, '确认提交').isDisabled())
  await button(review, '取消').click()
  await review.waitFor({ state: 'hidden' })
}
