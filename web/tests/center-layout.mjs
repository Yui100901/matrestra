import assert from 'node:assert/strict'
import { request } from 'playwright-core'
import { withHost, withZoom } from './runtime.mjs'
import { api, button, field, noOverflow, settledDialog, text } from './live.mjs'
import { center } from './center-fixture.mjs'
import { product } from './commerce.mjs'
import { licenseLink } from './center-check.mjs'
import { register, withTerminals } from './client-process.mjs'

async function visibleControls(page, zoom, width, stage) {
  await page.setViewportSize({ width, height: 920 })
  await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
  await noOverflow(page)
  const result = await page.evaluate(review => {
    const root = document.querySelector(review ? '[role=dialog]' : 'main')
    if (!root) throw new Error('Layout target missing')
    const clipped = []
    for (const el of root.querySelectorAll('button, .ant-select, .ant-input-number, input:not([type=hidden])')) {
      const rect = el.getBoundingClientRect()
      if (rect.width <= 1 || !rect.height || el.closest('[aria-hidden=true]')) continue
      if (rect.left < -1 || rect.right > innerWidth + 1 || (el.tagName === 'BUTTON' && el.scrollWidth > el.clientWidth + 1)) {
        clipped.push(el.getAttribute('aria-label') || el.textContent || el.tagName)
      }
    }
    return { width: innerWidth, zoom: devicePixelRatio, clipped, transform: getComputedStyle(root).transform }
  }, stage === 'review')
  const label = [stage, zoom, width].join(' ')
  if (stage === 'review') assert.equal(result.transform, 'none', label + ' review in motion')
  assert.equal(result.zoom, zoom, label)
  assert.ok(Math.abs(result.width - width / zoom) < 1, label)
  assert.deepEqual(result.clipped, [], label + ' controls ' + JSON.stringify(result.clipped))
}

async function exercise(page, ctx, zoom) {
  const { url, fixture, key, empty } = ctx
  const link = licenseLink(url, fixture.productId, key.id)
  const errors = []
  page.on('pageerror', e => errors.push(e.name))
  page.setDefaultTimeout(20000)
  await api(page, url, 'login', { space: 'east', handle: 'registrar', password: fixture.operator.password })
  await page.goto(link)
  await button(page, '续期').waitFor()
  await page.reload()
  await text(page, '1 / 2 席').waitFor()
  const widths = [390, 568, 1280, 1440, 1920]
  if (zoom === 1) widths.unshift(320)
  const check = async stage => {
    for (const width of widths) await visibleControls(page, zoom, width, stage)
  }
  await check('detail')
  await button(page, '续期').press('Enter')
  await field(page, '时长').fill('3')
  await check('editor')
  await button(page, '预览变更').press('Enter')
  const dialog = await settledDialog(page)
  await text(dialog, '预计截止时间').waitFor()
  await text(dialog, '1 小时 → 4 小时').waitFor()
  await check('review')
  await button(dialog, '取消').press('Enter')
  await dialog.waitFor({ state: 'hidden' })
  assert.equal(await field(page, '时长').inputValue(), '3')
  await button(page, '取消').press('Enter')
  await text(page, '占位中').waitFor()

  // Cause an actual network failure. Never synthesize an API response.
  await page.route('**/api/v1/licenses/detail', route => route.abort('connectionreset'), { times: 1 })
  await page.reload()
  await page.getByText(/连接失败/).waitFor()
  assert.equal(await button(page, '续期').count(), 0)
  await button(page, '刷新状态').click()
  await text(page, '占位中').waitFor()
  await page.goto(url + '/console/licenses?product=' + empty.id)
  await text(page, '暂无数据').filter({ visible: true }).waitFor()
  await text(page, '共 0 份').waitFor()
  await noOverflow(page)
  assert.deepEqual(errors, [])
  return widths.length
}

async function run(tag) {
  const owner = { request: await request.newContext() }
  const editor = { request: await request.newContext() }
  try {
    await withHost('dist-' + tag, async (url, code, runtime) => {
      const fixture = await center(owner, editor, url, code)
      const empty = await product(fixture.save, '空产品')
      const key = await fixture.issue(3600)
      await withTerminals(runtime, async start => {
        const { call } = await register(start, fixture, '实测设备')
        await call('activate', { key: key.key, requestId: crypto.randomUUID() })
        let count = 0
        const before = (await fixture.detail(key.id)).license
        for (const zoom of [1, 1.25, 1.5]) {
          await call('heartbeat')
          await withZoom(zoom, async page => { count += await exercise(page, { url, fixture, key, empty }, zoom) })
          assert.deepEqual((await fixture.detail(key.id)).license, before)
        }
        await call('disconnect')
        assert.equal(count, 16)
        console.log(tag, count, 'real renewal layouts passed for detail, editor and review, keyboard, failed load and empty state')
      })
    }, run => run('setup-code'), tag, { devices: true })
  } finally {
    await owner.request.dispose()
    await editor.request.dispose()
  }
}

const selected = process.argv.slice(2)
for (const tag of selected.length ? selected : ['license', 'complete']) {
  assert.ok(['license', 'complete'].includes(tag))
  await run(tag)
}
