import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { launch, withHost } from './runtime.mjs'
import { api, box, button, choose, enable, field, settledMenu } from './live.mjs'

const browser = await launch()
const repo = mkdtempSync(join(tmpdir(), 'matrestra-env-'))
const git = (...args) => execFileSync('git', ['-c', 'user.name=fixture', '-c', 'user.email=fixture@example.test', ...args], {
  cwd: repo, encoding: 'utf8', env: { ...process.env, GIT_CONFIG_NOSYSTEM: '1', GIT_CONFIG_GLOBAL: process.platform === 'win32' ? 'NUL' : '/dev/null' },
}).trim()

try {
  git('init', '-q', '--initial-branch=main')
  writeFileSync(join(repo, '.env'), 'REGION=east-private\nCHANNEL=git-private\n')
  git('add', '-f', '.env')
  git('commit', '-qm', 'Initial environment')
  const sha = git('rev-parse', 'HEAD')
  const gitSources = { fixture: { url: pathToFileURL(repo).href, repository: 'fixture/env' } }
  await withHost(process.env.MATRESTRA_WEB_DIST || 'dist-complete', async (url, _, runtime) => {
    const page = await browser.newPage({ viewport: { width: 1366, height: 900 } })
    page.setDefaultTimeout(18000)
    const errors = []
    page.on('pageerror', error => errors.push(error.message))
    const call = (name, data) => api(page, url, name, data)
    const click = name => button(page, name).click()
    const password = readFileSync(join(runtime.root, 'db', 'initial-root-password.txt'), 'utf8').trim()
    await call('login', { space: 'default', handle: 'root', password })
    await enable(page, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery')
    const { id: projectId } = await call('projects/apply', { change: { action: 'create', name: '环境文件核验' } })
    const configured = await call('delivery/repositories/apply', { set: {
      projectId, revision: 0, items: [{ alias: 'app', origin: 'fixture', kind: 'branch', ref: 'main', directory: 'src' }],
    } })
    const locked = await call('delivery/repositories/lock', { projectId, revision: configured.revision })
    assert.equal(locked.pins[0].commit, sha)
    writeFileSync(join(repo, '.env'), 'DIFFERENT=never-selected\n')
    git('commit', '-am', 'Later environment')
    const set = await call('projects/variable-sets/change', { action: 'create', projectId, name: '测试渠道' })
    const change = { name: 'CHANNEL', kind: 'text', value: 'set-private', projectId, setId: set.id, change: '测试集合' }
    const { stamp } = await call('projects/settings/preview', change)
    const { token } = await call('projects/settings/review', { change, stamp })
    await call('projects/settings/apply', { change, token })

    const base = url + '/console/projects?project=' + projectId + '&tab=delivery&panel=chains'
    await page.goto(base)
    const skip = button(page, '跳过并进入工作台')
    const create = page.getByRole('button', { name: /新建执行链$/ })
    await skip.or(create).first().waitFor()
    if (await skip.isVisible()) {
      await skip.click()
      await page.waitForURL('**/console/home')
      await page.goto(base)
    }
    await create.click()
    await page.getByRole('group', { name: '执行链预设' }).getByText('普通执行链', { exact: true }).click()
    await field(page, '执行链名称').fill('冻结环境')
    await click('创建并编辑执行链')
    await click('节点 start')
    await click('环境文件与变量集合')
    const select = box(page, '环境文件仓库提交')
    assert.ok(await button(page, '应用已核验来源').isDisabled())
    await select.click()
    await select.fill(sha)
    const menu = await settledMenu(page, select, '环境文件仓库提交')
    await menu.locator('.ant-select-item-option:visible').filter({ hasText: sha.slice(0, 10) }).click()
    await field(page, '环境文件路径').fill('../config')
    await click('添加文件')
    await page.getByText('变量来源核验失败', { exact: true }).waitFor()
    assert.ok(await button(page, '应用已核验来源').isDisabled())
    await click('移除来源 1')
    await field(page, '环境文件路径').fill('.env')
    await click('添加文件')
    await page.getByText('生效 · CHANNEL、REGION', { exact: true }).waitFor()
    await choose(page, '环境变量集合', '测试渠道 · 修订 2 · 1 项')
    await click('添加集合')
    await page.getByText('已被覆盖 · CHANNEL', { exact: true }).waitFor()
    await click('上移来源 2')
    await page.getByText('生效 · CHANNEL、REGION', { exact: true }).waitFor()
    const ensurePrivate = async () => {
      const text = await page.locator('body').innerText()
      assert.doesNotMatch(text, /east-private|git-private|set-private|DIFFERENT|never-selected/)
      assert.ok(text.includes(sha))
    }
    await ensurePrivate()
    await click('应用已核验来源')
    await click('保存草稿')
    await click('发布预检')
    await page.getByText('已被覆盖 · CHANNEL', { exact: true }).waitFor()
    await ensurePrivate()
    await click('确认发布')
    await button(page, '手动启动').waitFor()
    const id = new URL(page.url()).searchParams.get('chain')
    const graph = await call('engine/detail', { id })
    const sources = graph.draft.nodes.find(n => n.id === 'start').environment
    assert.deepEqual(sources.map(v => v.kind), ['set', 'file'])
    assert.equal(sources[1].commit, sha)
    assert.ok(sources[1].reference)
    assert.doesNotMatch(JSON.stringify(graph), /east-private|git-private|set-private|REGION|CHANNEL/)
    await click('手动启动')
    await page.getByText('已被覆盖 · CHANNEL', { exact: true }).waitFor()
    await ensurePrivate()
    await click('确认启动')
    await page.getByText('运行结果 · 成功', { exact: true }).waitFor({ timeout: 30000 })

    // A changed collection must not silently replace the reviewed layer.
    await call('projects/variable-sets/change', { action: 'edit', projectId, id: set.id, revision: 2, name: '新渠道' })
    await click('手动启动')
    await page.getByText('变量来源核验失败', { exact: true }).waitFor()
    assert.ok(await button(page, '确认启动').isDisabled())
    assert.deepEqual(errors, [])
    await page.close()
  }, undefined, 'complete', { gitSources })
  console.log('Git environment source and variable set desktop acceptance passed')
} finally {
  await browser.close()
  rmSync(repo, { recursive: true, force: true })
}
