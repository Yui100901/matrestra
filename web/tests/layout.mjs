import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { gzipSync } from 'node:zlib'
import { launch, withHost } from './runtime.mjs'
import { flows } from './flows.mjs'

const routes = { roles: '角色权限', licenses: '软件许可', graph: '执行图' }
const widths = [390, 568, 1280, 1440, 1920]
const builds = ['dist-lab-core', 'dist-lab-full']
const styles = new Map()
for (const dir of ['dist', ...builds]) {
  const files = readdirSync(dir + '/assets').filter(path => /\.(js|css)$/.test(path))
    .map(path => readFileSync(dir + '/assets/' + path))
  assert.equal(files.some(bytes => bytes.includes('LAB-LIC-')), dir !== 'dist')
  console.log(dir, 'bytes JS+CSS', files.reduce((n, b) => n + b.length, 0),
    'gzip', files.reduce((n, b) => n + gzipSync(b).length, 0))
}

// Calculate contrast of rendered text over flat, inherited surfaces. Skip
// hidden elements, disabled controls, decorative graphics and screen-reader hints.
function inspect() {
  const rgb = value => value.match(/[\d.]+/g).map(Number)
  const over = ([r, g, b, a = 1], base) => [r, g, b].map((v, i) => v * a + base[i] * (1 - a))
  function luminance(channels) {
    const [r, g, b] = channels.map(v => v / 255).map(v => v <= .04045 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4)
    return 0.2126 * r + 0.7152 * g + 0.0722 * b
  }
  function surface(el) {
    if (!el) return [255, 255, 255]
    const color = rgb(getComputedStyle(el).backgroundColor)
    return color.length === 3 ? color : over(color, surface(el.parentElement))
  }
  const issues = []
  for (const el of document.querySelectorAll('header *, main *, aside *')) {
    if (!Array.from(el.childNodes).some(node => node.nodeType === 3 && node.textContent.trim())) continue
    if (el.closest('[disabled], [aria-disabled=true], [aria-hidden=true], svg, style') || el.offsetWidth <= 1) continue
    const style = getComputedStyle(el)
    if (style.visibility !== 'visible' || style.opacity === '0') continue
    const bg = surface(el)
    const bright = luminance(bg)
    const ink = luminance(over(rgb(style.color), bg))
    const ratio = (Math.max(ink, bright) + .05) / (Math.min(ink, bright) + .05)
    if (ratio < 4.5) issues.push([el.innerText.slice(0, 28), ratio])
  }
  const button = document.querySelector('[data-probe=action]')
  const control = getComputedStyle(button)
  const heading = getComputedStyle(document.querySelector('h1'))
  const rect = button.getBoundingClientRect()
  if (rect.left < 0 || rect.right > innerWidth || button.scrollWidth > button.clientWidth + 1) issues.push('clipped button')
  for (const section of document.querySelectorAll('main section, header, main table')) {
    if (section.scrollWidth > section.clientWidth + 1) issues.push('overflow inside ' + section.tagName)
  }
  return {
    width: innerWidth, total: document.documentElement.scrollWidth,
    style: [control.fontSize, control.height, heading.fontSize, control.fontFamily, control.backgroundColor,
      control.color, control.borderRadius, control.lineHeight],
    issues,
  }
}

async function matrix(page, origin, build) {
  const session = await page.context().newCDPSession(page)
  let count = 0
  for (const route of Object.keys(routes)) {
    await page.goto(origin + '/console/' + route)
    const main = page.locator('[data-probe=action]')
    await main.waitFor()
    await page.reload()
    await main.waitFor()
    for (const width of [320, ...widths]) {
      for (const zoom of (width === 320 ? [1] : [1, 1.25, 1.5])) {
        const css = Math.floor(width / zoom)
        await session.send('Emulation.setDeviceMetricsOverride', {
          mobile: false, width: css, height: Math.floor(912 / zoom), deviceScaleFactor: zoom,
        })
        const height = css <= 600 ? '44px' : '36px'
        await page.waitForFunction(h => getComputedStyle(document.querySelector('[data-probe=action]')).height === h, height)
        await page.evaluate(() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))))
        const result = await page.evaluate(inspect)
        const label = [build, route, width, zoom].join(' ')
        assert.equal(result.width, css, label)
        assert.equal(result.total, css, label)
        assert.deepEqual(result.issues, [], label + JSON.stringify(result.issues))
        assert.deepEqual(result.style.slice(0, 3), ['14px', height, '20px'], label)
        if (!styles.has(height)) styles.set(height, result.style)
        assert.deepEqual(result.style, styles.get(height), label)
        count++
      }
    }
  }
  await session.send('Emulation.clearDeviceMetricsOverride')
  await session.detach()
  console.log(build, count, 'responsive route/viewport cases passed')
}

async function routesAndStates(page, origin) {
  await page.setViewportSize({ width: 1440, height: 900 })
  const links = Object.keys(routes)
  for (const order of [links, links.toReversed(), ['licenses', 'roles', 'graph']]) {
    await page.goto(origin + '/console/' + order[0])
    for (const route of order) {
      await page.getByRole('link', { name: routes[route] }).click()
      await page.getByRole('heading', { name: routes[route], exact: true }).waitFor()
      await page.locator('[data-probe=action]').waitFor()
      assert.deepEqual((await page.evaluate(inspect)).style, styles.get('36px'))
    }
  }
  for (const route of links) {
    const url = origin + '/console/' + route
    await page.goto(url + '?role=viewer')
    const action = page.locator('[data-probe=action]')
    await action.waitFor()
    assert.ok(await action.isDisabled())
    for (const [state, label] of Object.entries({
      disabled: '当前模块已停用', empty: '暂无数据', forbidden: '没有访问权限', error: '加载失败，请稍后重试',
    })) {
      await page.goto(url + '?state=' + state)
      await page.getByText(label, { exact: true }).and(page.locator('main :not(title)')).waitFor()
      assert.equal(await action.count(), 0)
    }
    await page.getByRole('button', { name: '重试' }).click()
    await action.waitFor()
  }
}

const browser = await launch()
try {
  for (const build of builds) {
    await withHost(build, async origin => {
      const errors = []
      const page = await browser.newPage({ reducedMotion: 'reduce', viewport: { width: 1440, height: 900 } })
      page.setDefaultTimeout(12000)
      page.on('pageerror', err => errors.push(err.message))
      page.on('response', response => { if (response.status() >= 400) errors.push(response.status()) })
      await matrix(page, origin, build)
      await routesAndStates(page, origin)
      await flows(page, origin)
      assert.deepEqual(errors, [])
      await page.close()
    })
  }
} finally {
  await browser.close()
}
