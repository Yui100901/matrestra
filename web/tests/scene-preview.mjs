import assert from 'node:assert/strict'
import { box, button, field, noOverflow, text } from './live.mjs'

export async function selectSceneOption(page, name, value) {
  const el = box(page,name)
  await el.scrollIntoViewIfNeeded()
  if (await el.getAttribute('aria-expanded') !== 'true') await el.press('Enter')
  const list = await el.getAttribute('aria-controls')
  assert.ok(list, name)
  const menu = page.locator('.ant-select-dropdown:visible').filter({ has: page.locator('[id=' + JSON.stringify(list) + ']') })
  const item = menu.locator('.ant-select-item-option:visible').getByText(value, { exact: true })
  await item.waitFor()
  // A portal can already be hit-tested near the top of the viewport
  // while it is moving to the field. A down/up across that move is a
  // click on neither the item nor the field, even if both are visible.
  await page.waitForFunction(id => {
    const picker = document.querySelector('[aria-controls="' + CSS.escape(id) + '"]')?.closest('.ant-select')
    const popup = document.getElementById(id)?.closest('.ant-select-dropdown')
    if (!picker || !popup || popup.getAnimations().some(a => a.pending || a.playState === 'running')) return false
    const a = picker.getBoundingClientRect(), b = popup.getBoundingClientRect()
    return b.width > 0 && b.height > 0 && b.left < a.right && b.right > a.left &&
      Math.min(Math.abs(a.bottom - b.top), Math.abs(a.top - b.bottom)) < 16
  }, list)
  await item.click()
  // The popup can close before the form renders its new value. Verify
  // the selection in this control, never the virtual accessibility list.
  await page.locator('.ant-select').filter({ has: el }).getByText(value, { exact: true }).waitFor()
  if (await el.getAttribute('aria-expanded') === 'true') await el.press('Escape')
}

// Hold a real reply until the next UI step has completed. No mock responses.
async function hold(page, path, start, whilePending) {
  const unlock = Promise.withResolvers()
  const pattern = '**/api/v1/' + path
  await page.route(pattern, async route => {
    const response = await route.fetch()
    await unlock.promise
    await route.fulfill({ response })
  }, { times: 1 })
  try {
    const [request] = await Promise.all([page.waitForRequest(pattern), start()])
    try {
      await whilePending()
    } finally {
      unlock.resolve()
    }
    assert.equal((await request.response())?.status(), 200, path)
  } finally {
    unlock.resolve()
  }
}

export async function requireSelection(page, hint) {
  const submit = button(page, '预览变更')
  await text(page, hint).waitFor()
  assert.ok(await submit.isDisabled())
  await submit.click({ force: true })
  await noOverflow(page)
}

export async function delayedPreview(page, label, next) {
  const submit = button(page, '预览变更')
  assert.ok(await submit.isEnabled())
  // When the spinner leaves, its click wave can outlive the button's
  // old dimensions for one frame. Sampling only after the reply misses it.
  const toolbar = await submit.evaluateHandle(button => {
    const bar = button.closest('header')
    let frame, extra = 0
    const sample = () => {
      extra = Math.max(extra, bar.scrollWidth - bar.clientWidth)
      frame = requestAnimationFrame(sample)
    }
    sample()
    return () => {
      cancelAnimationFrame(frame)
      return extra
    }
  })
  const requests = []
  const listen = req => {
    const path = new URL(req.url()).pathname
    if (path.endsWith('/scenes/review') || path.endsWith('/scenes/apply')) requests.push(path)
  }
  page.on('request', listen)
  try {
    await hold(page, 'scenes/preview', () => button(page, '预览变更').click(), () => field(page, label).fill(next))
    await text(page, '预览期间内容已修改，请按当前内容重新预览。').waitFor()
    assert.equal(await field(page, label).inputValue(), next)
    assert.equal(await field(page, '当前登录密码').count(), 0)
    assert.deepEqual(requests, [])
    await submit.locator('.ant-btn-loading-icon').waitFor({ state: 'detached' })
    await submit.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
    await noOverflow(page)
    const extra = await toolbar.evaluate(stop => stop())
    assert.ok(extra <= 1, 'scene toolbar overflow by ' + extra + ' px')
  } finally {
    page.off('request', listen)
    await toolbar.dispose()
  }
}

export async function pinnedEntry(page, select) {
  await requireSelection(page, '请选择固定流程和流程版本。')
  // Return the first graph after the second. It has no "start" entry.
  await hold(page, 'engine/version', () => select('固定流程', '较早选择 · 最新 v1'), async () => {
    await select('固定流程', '本地计算 · 最新 v1')
    await requireSelection(page, '请选择与调用来源匹配的固定入口。')
    await select('固定入口', 'start')
  })
  const entry = box(page, '固定入口')
  await entry.press('Enter')
  await page.locator('.ant-select-dropdown:visible .ant-select-item-option').getByText('start', { exact: true }).waitFor()
  await entry.press('Escape')
  await delayedPreview(page, '操作名称', '会议模式修订')
}
