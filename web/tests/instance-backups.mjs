import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { mkdirSync, readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { launch, withHost } from './runtime.mjs'
import { api, bootstrap, button, field, noOverflow, text } from './live.mjs'

const browser = await launch()
const build = process.env.MATRESTRA_WEB_DIST || 'dist'
const viewport = { width: 1366, height: 900 }
try {
  await withHost(build, async (url, _, runtime) => {
    const page = await browser.newPage({ viewport, acceptDownloads: true })
    page.setDefaultTimeout(15000)
    const errors = []
    page.on('pageerror', e => errors.push(e.name))
    const { root, bin } = runtime
    const read = file => readFileSync(join(root, file), 'utf8').trim()
    const login = read('db/initial-root-password.txt')
    writeFileSync(join(root, 'db', 'host.log'), 'synthetic-host-log')
    await api(page, url, 'login', { space: 'default', handle: 'root', password: login })
    await api(page, url, 'me/password/skip', {})
    const click = name => button(page, name).click()
    const open = async () => {
      await page.goto(url + '/console/modules')
      await click('实例备份')
    }
    const review = async label => {
      await click(label)
      const modal = page.getByRole('dialog')
      await field(modal, '当前登录密码').fill(login)
      await button(modal, '验证身份').click()
      await button(modal, '确认执行').waitFor()
      await noOverflow(page)
      return modal
    }
    let reads = 0
    page.on('request', req => { if (new URL(req.url()).pathname === '/api/v1/instance/metrics') reads++ })
    await page.goto(url + '/console/modules')
    await click('宿主配置自检')
    await button(page, '查看运行指标').waitFor()
    assert.equal(reads, 0)
    const metrics = page.getByRole('region', { name: '实例运行指标' })
    await page.setViewportSize({ width: 320, height: 800 })
    await click('查看运行指标')
    await text(metrics, '写连接池').waitFor()
    await metrics.getByText(/Prometheus 采集未启用/).waitFor()
    assert.equal(reads, 1)
    await noOverflow(page)
    const refreshed = page.waitForResponse(r => r.url().endsWith('/api/v1/instance/metrics'))
    await click('刷新指标')
    assert.equal((await refreshed).status(), 200)
    await click('收起运行指标')
    assert.equal(await metrics.count(), 0)
    await page.setViewportSize(viewport)
    await open()
    await text(page, '暂无可用的在线备份。').waitFor()
    await button(await review('创建备份'), '取消').click()
    assert.equal((await api(page, url, 'instance/backups')).items.length, 0)
    await button(await review('创建备份'), '确认执行').click()
    await text(page, '已创建并校验备份。').waitFor()
    const list = await api(page, url, 'instance/backups')
    assert.equal(list.items.length, 1)
    const { id } = list.items[0]
    assert.match(id, /^[a-f0-9]{32}$/)
    await click('校验备份')
    await text(page, '校验通过，文件摘要、签名和数据库一致。').waitFor()
    await noOverflow(page)
    await page.reload()
    await click('实例备份')
    await text(page, id).waitFor()
    const modal = await review('下载归档')
    const pending = page.waitForEvent('download')
    const response = page.waitForResponse('**/api/v1/instance/backups/download')
    await button(modal, '确认执行').click()
    const archive = await pending
    assert.equal(archive.suggestedFilename(), 'matrestra-' + id + '.tar.gz')
    assert.equal((await response).request().method(), 'POST')
    assert.match((await response).headers()['cache-control'], /no-store/)
    await page.getByRole('link', { name: '本空间审计' }).click()
    await text(page, '创建实例备份').waitFor()
    await text(page, '校验实例备份').waitFor()
    await text(page, '授权下载实例备份').waitFor()
    assert.equal(new URL(page.url()).searchParams.get('target'), id)
    const path = join(root, 'export.tar.gz')
    await archive.saveAs(path)
    const extracted = join(root, 'unpacked')
    mkdirSync(extracted, { mode: 0o700 })
    execFileSync('tar', ['-xzf', path, '-C', extracted])
    const names = readdirSync(extracted).sort()
    assert.deepEqual(names, ['manifest.json', 'manifest.mac', 'matrestra.sqlite', 'recovered.json'])
    for (const name of names) {
      const content = readFileSync(join(extracted, name))
      for (const secret of [login, read('key'), 'synthetic-host-log']) assert.ok(!content.includes(secret))
    }
    const cli = (op, dir) => execFileSync(bin, ['backup', op, 'unpacked', '--data', dir, '--key-file', 'key'], { cwd: root, stdio: 'pipe' })
    await runtime.restart(() => {
      cli('verify', 'db')
      cli('restore', 'isolated')
      assert.ok(readdirSync(join(root, 'isolated')).includes('matrestra.sqlite'))
    })
    assert.equal((await api(page, url, 'instance/backups')).items[0].id, id)
    await api(page, url, 'instance/backups/restore', { id }, 404)
    assert.deepEqual(errors, [])
    await page.close()
  })
  await withHost(build, async (url, code) => {
    const page = await browser.newPage({ viewport })
    await bootstrap(page, url, code)
    await page.goto(url + '/console/modules')
    await button(page, '宿主配置自检').waitFor()
    assert.equal(await button(page, '实例备份').count(), 0)
    await api(page, url, 'instance/backups', undefined, 403)
    await button(page, '宿主配置自检').click()
    await page.getByRole('region', { name: '当前空间待核对项目' }).waitFor()
    assert.equal(await button(page, '查看运行指标').count(), 0)
    await api(page, url, 'instance/metrics', undefined, 403)
    await page.close()
  }, run => run('setup-code'))
  console.log('Installation backups, authenticated archive, offline CLI recovery and space-admin isolation passed')
} finally { await browser.close() }
