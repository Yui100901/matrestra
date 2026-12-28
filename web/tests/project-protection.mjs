import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { launch, withHost } from './runtime.mjs'
import { api, button, choose, enable, field, noOverflow } from './live.mjs'

const browser = await launch()
try {
  await withHost(process.env.MATRESTRA_WEB_DIST || 'dist-complete', async (url, _, runtime) => {
    const page = await browser.newPage({ viewport: { width: 1280, height: 900 } })
    page.setDefaultTimeout(12000)
    const errors = []
    page.on('pageerror', e => errors.push(e.message))
    const login = readFileSync(join(runtime.root, 'db', 'initial-root-password.txt'), 'utf8').trim()
    await api(page, url, 'login', { space: 'default', handle: 'root', password: login })
    await enable(page, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery', 'containers')
    const { id } = await api(page, url, 'projects/apply', { change: { action: 'create', name: '异机备份项目' } })
    const base = url + '/console/projects?project=' + id + '&tab=delivery&panel='
    for (const service of ['db', 'redis']) {
      await api(page, url, 'delivery/services/apply', { projectId: id, service, name: '数据库' + service, revision: 0 })
    }
    await page.goto(base + 'services')
    const skip = button(page, '跳过并进入工作台')
    const protection = page.getByRole('link', { name: '数据保护', exact: true })
    await skip.or(protection).first().waitFor()
    if (await skip.isVisible()) {
      await skip.click()
      await page.waitForURL('**/console/home')
      await page.goto(base + 'services')
    }
    await protection.first().click()
    await button(page, '配置数据保护').waitFor()
    assert.match(page.url(), /service=db/)
    await choose(page, '保护的服务', '数据库redis · redis', 'redis')
    await page.waitForURL('**/console/projects?**service=redis**')
    await button(page, '配置数据保护').click()
    await button(page, '每天 02:00').click()
    assert.equal(await field(page, 'Cron 表达式').inputValue(), '0 2 * * *')
    await field(page, '副本目录').fill('/srv/backups')
    await page.getByText('添加演练服务器', { exact: true }).click()
    await field(page, '校验表名（可选）').fill('orders')
    assert.equal(await field(page, '表所属模式').inputValue(), 'public')
    assert.equal(await button(page, '保存保护配置').isDisabled(), true)
    await page.setViewportSize({ width: 320, height: 880 })
    // Allow ResizeObserver and the portalled selects to finish the change
    // from the desktop grid before measuring the mobile editor.
    await button(page, '打开导航').waitFor()
    await page.evaluate(async () => {
      await document.fonts.ready
      await new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done)))
    })
    await noOverflow(page)
    await button(page, '取消').click()
    await button(page, '放弃并离开').click()
    await button(page, '配置数据保护').waitFor()
    await page.getByRole('link', { name: '采集或恢复容器' }).click()
    await page.waitForURL('**/console/containers?project=' + id)
    assert.deepEqual(errors, [])
    await page.close()
  }, undefined, 'complete')
  console.log('Project protection navigation, PostgreSQL schedule, draft and container links passed')
} finally {
  await browser.close()
}
