import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'

const browser = await launch()
try {
  await withHost('dist', async url => {
    const page = await browser.newPage({ viewport: { width: 390, height: 800 } })
    const errors = []
    page.on('pageerror', err => errors.push(err.message))
    page.setDefaultTimeout(8000)
    await page.goto(url + '/console/status')
    await page.getByText('主服务已就绪').waitFor()
    await page.getByRole('button', { name: '打开导航' }).click()
    await page.getByRole('link', { name: '服务状态' }).click()
    await page.route('**/readyz', route => route.abort())
    await page.reload()
    await page.getByText('加载失败', { exact: false }).waitFor()
    await page.unroute('**/readyz')
    await page.getByRole('button', { name: '重试' }).click()
    await page.getByText('主服务已就绪').waitFor()
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), 390)
    assert.equal((await page.request.get(url + '/api/missing')).status(), 404)
    assert.deepEqual(errors, [])
    console.log('Production assets, direct link, mobile navigation, error and retry passed on', browser.version())
  })
} finally {
  await browser.close()
}
