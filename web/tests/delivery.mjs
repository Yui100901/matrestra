import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { mkdtempSync, mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { launch, withHost } from './runtime.mjs'
import { api, apply, assign, bootstrap, button, choose, enable, field, member, noOverflow, text } from './live.mjs'

const browser = await launch()
const root = mkdtempSync(join(tmpdir(), 'matrestra-refs-'))
function repo(name) {
  const cwd = join(root, name)
  mkdirSync(cwd)
  const git = (...args) => execFileSync('git', ['-c', 'user.name=fixture', '-c', 'user.email=fixture@example.test', ...args], { cwd, encoding: 'utf8' }).trim()
  git('init', '-q', '--initial-branch=main')
  writeFileSync(join(cwd, 'app.txt'), 'fixture ' + name + '\n')
  git('add', 'app.txt')
  git('commit', '-qm', 'fixture')
  git('tag', 'v1')
  return { source: { url: pathToFileURL(cwd).href, repository: 'fixture/' + name }, sha: git('rev-parse', 'HEAD') }
}
try {
  const a = repo('app')
  const b = repo('shared')
  const gitSources = { app: a.source, shared: b.source }
  for (const tag of ['delivery', 'complete']) {
    await withHost('dist-' + tag, async (url, code) => {
      const admin = await browser.newPage()
      const page = await browser.newPage({ viewport: { width: 320, height: 840 } })
      const view = await browser.newPage()
      const errors = []
      page.setDefaultTimeout(20000)
      page.on('pageerror', e => errors.push(e.name))
      await bootstrap(admin, url, code)
      await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery')
      const user = await member(admin, page, url, 'integrator', '集成员')
      const viewer = await member(admin, view, url, 'auditor', '核对员')
      await assign(admin, url, user.id, '登记来源', ['projects.create', 'projects.read', 'delivery.read', 'delivery.sources', 'delivery.checkout'])
      await assign(admin, url, viewer.id, '读取仓库', ['projects.read', 'delivery.read'])
      const project = await api(page, url, 'projects/apply', { change: { action: 'create', name: '临时交付' } })
      await page.goto(url + '/console/delivery')
      await button(page, '配置仓库').click()
      for (const [i, name] of ['app', 'shared'].entries()) {
        await button(page, '添加仓库').click()
        const prefix = '仓库' + (i + 1)
        await field(page, prefix + '别名').fill(name)
        await field(page, prefix + '目录').fill('src/' + name)
        if (i) {
          await choose(page, prefix + '来源', 'shared · fixture/shared')
          await choose(page, prefix + '类型', 'Tag')
          await field(page, prefix + '引用').fill('v1')
        }
      }
      await noOverflow(page)
      await button(page, '预览登记').click()
      await apply(page, user.password)
      const [locked] = await Promise.all([page.waitForResponse(r => r.url().endsWith('/repositories/lock')), button(page, '锁定提交').click()])
      assert.equal(locked.status(), 200)
      await text(page, a.sha).waitFor()
      await text(page, b.sha).waitFor()
      await noOverflow(page)
      await view.goto(url + '/console/delivery')
      await text(view, a.sha).waitFor()
      for (const label of ['配置仓库', '锁定提交']) assert.equal(await button(view, label).count(), 0)
      await api(view, url, 'delivery/repositories/lock', { projectId: project.id, revision: 1 }, 403)
      assert.deepEqual(errors, [])
      console.log(tag + ' project repositories, locked branch/tag, narrow view and read-only access passed')
    }, run => run('setup-code'), tag, { gitSources })
  }
} finally {
  rmSync(root, { recursive: true, force: true })
  await browser.close()
}
