import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { launch, withHost } from './runtime.mjs'
import { api, assign, button, enable, field, identifier, member, noOverflow } from './live.mjs'

const repo = mkdtempSync(join(tmpdir(), 'matrestra-browser-'))
const git = (...args) => execFileSync('git', ['-c', 'user.name=fixture', '-c', 'user.email=fixture@example.test', ...args], {
  cwd: repo, encoding: 'utf8', env: { ...process.env, GIT_CONFIG_NOSYSTEM: '1', GIT_CONFIG_GLOBAL: process.platform === 'win32' ? 'NUL' : '/dev/null' },
}).trim()
const browser = await launch()
try {
  git('init', '-q', '--initial-branch=main')
  mkdirSync(join(repo, 'src'))
  writeFileSync(join(repo, 'src', 'main.txt'), 'test fixture\nsecret=private\n')
  git('add', 'src/main.txt')
  git('commit', '-qm', 'Add test fixture')
  const sha = git('rev-parse', 'HEAD')
  git('tag', '-a', 'v1.0', '-m', 'test release')
  git('branch', 'release/test')
  const gitSources = { fixture: { url: pathToFileURL(repo).href, repository: 'fixture/browser' } }
  await withHost(process.env.MATRESTRA_WEB_DIST || 'dist-complete', async (url, _, runtime) => {
    const page = await browser.newPage({ viewport: { width: 320, height: 860 } })
    page.setDefaultTimeout(18000)
    const errors = []
    page.on('pageerror', e => errors.push(e.message))
    const click = name => button(page, name).click()
    const password = readFileSync(join(runtime.root, 'db', 'initial-root-password.txt'), 'utf8').trim()
    await api(page, url, 'login', { space: 'default', handle: 'root', password })
    await enable(page, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery')
    const project = await api(page, url, 'projects/apply', { change: { action: 'create', name: '仓库浏览验证' } })
    const base = url + '/console/projects?project=' + project.id + '&tab=delivery&panel=repos'
    await page.goto(base)
    const skip = button(page, '跳过并进入工作台')
    await skip.or(button(page, '配置仓库')).first().waitFor()
    if (await skip.isVisible()) {
      await skip.click()
      await page.waitForURL('**/console/home')
      await page.goto(base)
    }
    await click('配置仓库')
    await click('添加仓库')
    await field(page, '仓库1别名').fill('app')
    await field(page, '仓库1目录').fill('src')
    await click('保存仓库')
    await click('测试连接与分支')
    const dialog = page.getByRole('dialog', { name: /仓库浏览/ })
    await dialog.getByText('仓库连接成功', { exact: true }).waitFor()
    await dialog.getByText('release/test', { exact: true }).waitFor()
    await noOverflow(page)
    await field(dialog, '查找分支或标签').fill('v1.')
    await click('查找')
    await button(dialog, '浏览').click()
    await click('打开目录')
    await click('预览')
    await dialog.getByText(/test fixture\s+\[已脱敏\]/).waitFor()
    assert.equal(await dialog.getByText('secret=private').count(), 0)
    await button(dialog, '提交记录').click()
    await dialog.getByText('Add test fixture', { exact: true }).waitFor()
    await button(dialog, '固定此提交').click()
    assert.equal(await field(page, '仓库1引用').inputValue(), sha)
    await click('取消')
    await click('锁定提交')
    await identifier(page, sha).first().waitFor()
    const q = { projectId: project.id, alias: 'app', revision: 1, action: 'tree' }
    const post = (q, status = 200) => api(page, url, 'delivery/repositories/browse', q, status)
    const lock = await api(page, url, 'delivery/repositories', { id: project.id })
    assert.equal(lock.locks.length, 1)
    assert.equal(lock.locks[0].pins[0].commit, sha)
    await post({ ...q, revision: 9 }, 409)
    await post({ ...q, alias: 'missing' }, 403)
    await post({ ...q, action: 'file', path: '../invalid' }, 400)
    const checkout = await browser.newPage()
    const user = await member(page, checkout, url, 'checkout', '检出', 'default')
    await assign(page, url, user.id, '仅检出', ['projects.read', 'delivery.read', 'delivery.checkout'])
    const read = (q, status = 200) => api(checkout, url, 'delivery/repositories/browse', q, status)
    assert.equal((await read(q)).commit, sha)
    await read({ ...q, action: 'refs' }, 403)
    await read({ ...q, kind: 'tag', ref: 'v1.0' }, 403)
    assert.deepEqual(errors, [])
    console.log('Project repository browser, branch/tag search, file preview, history, lock and authorization checks passed')
  }, undefined, 'complete', { gitSources })
} finally {
  await browser.close()
  rmSync(repo, { recursive: true, force: true })
}
