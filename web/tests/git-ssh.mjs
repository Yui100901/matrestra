import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { once } from 'node:events'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { createInterface } from 'node:readline'
import { launch, withHost } from './runtime.mjs'
import { api, button, choose, enable, field, identifier, noOverflow, settledDialog, text } from './live.mjs'

const root = mkdtempSync(join(tmpdir(), 'matrestra-sshgit-'))
const git = (...args) => execFileSync('git', ['-c', 'user.name=fixture', '-c', 'user.email=fixture@example.test', ...args], {
  cwd: root, encoding: 'utf8', env: { ...process.env, GIT_CONFIG_NOSYSTEM: '1', GIT_CONFIG_GLOBAL: process.platform === 'win32' ? 'NUL' : '/dev/null' },
}).trim()

try {
  git('init', '-q', '--initial-branch=main')
  writeFileSync(join(root, 'app.txt'), 'local git fixture\n')
  git('add', 'app.txt')
  git('commit', '-qm', 'Fixture for Git over SSH')
  git('branch', 'release/stable')
  git('tag', 'v1.0')
  const sha = git('rev-parse', 'HEAD')
  const bin = join(root, process.platform === 'win32' ? 'gitfixture.exe' : 'gitfixture')
  execFileSync('go', ['build', '-trimpath', '-o', bin, './tests/testdata/git-ssh'], { stdio: 'pipe' })
  const child = spawn(bin, [], { cwd: root, windowsHide: true, stdio: ['pipe', 'pipe', 'inherit'] })
  const done = once(child, 'exit')
  try {
    const input = createInterface({ input: child.stdout })[Symbol.asyncIterator]()
    const gitHost = JSON.parse((await input.next()).value)
    await withHost(process.env.MATRESTRA_WEB_DIST || 'dist-delivery', async (url, _, runtime) => {
      const browser = await launch()
      try {
        const page = await browser.newPage({ viewport: { width: 1366, height: 900 } })
        page.setDefaultTimeout(18000)
        const call = (path, body, status) => api(page, url, path, body, status)
        const password = readFileSync(join(runtime.root, 'db', 'initial-root-password.txt'), 'utf8').trim()
        await call('login', { space: 'default', handle: 'root', password })
        await enable(page, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery')
        const me = await call('me')
        const project = await call('projects/apply', { change: { action: 'create', name: 'Git SSH 项目' } })
        const other = await call('projects/apply', { change: { action: 'create', name: '独立项目' } })
        const cred = await call('vault/apply', { change: { action: 'create', name: '测试私钥', purpose: 'delivery' }, value: gitHost.key })
        const change = { action: 'attach', id: cred.id, revision: cred.revision, target: 'git.demo', memberId: me.member.id, kind: 'job' }
        const { token } = await call('vault/review', { change, value: '', proof: { password } })
        await call('vault/apply', { change, value: '', token })
        const errors = []
        page.on('pageerror', e => errors.push(e.name))
        page.on('request', req => {
          if (/PRIVATE KEY|PRIVATE%20KEY/.test(req.url() + (req.postData() || ''))) errors.push('key exposed')
        })
        const base = url + '/console/projects?project=' + project.id + '&tab=delivery&panel=repos'
        await page.goto(base)
        const skip = button(page, '跳过并进入工作台')
        const add = page.getByRole('button', { name: /添加 Git 仓库$/ })
        await skip.or(add).first().waitFor()
        if (await skip.isVisible()) {
          await skip.click()
          await page.waitForURL('**/console/home')
          await page.goto(base)
        }
        await button(page, 'Git SSH 内网放行').click()
        const networks = page.getByRole('dialog', { name: /Git SSH 内网放行/ })
        const ips = field(networks, 'Git SSH 私网 IP 或网段')
        await settledDialog(page, { name: 'Git SSH 内网放行 · 当前空间' })
        await ips.fill('127.0.0.1')
        await button(networks, '预览放行变更').click()
        await networks.getByText(/请核对私网地址与网段边界/).waitFor()
        await ips.fill('10.23.4.5\nfd12:3456::/64')
        await button(networks, '预览放行变更').click()
        await networks.getByText(/新增.*10\.23\.4\.5\/32/).waitFor()
        await button(networks, '确认保存').click()
        await networks.getByText(/内网放行已更新/).waitFor()
        await button(networks, '关闭放行设置').click()
        await networks.waitFor({ state: 'hidden' })
        assert.deepEqual((await call('delivery/settings/git/networks')).networks, ['10.23.4.5/32', 'fd12:3456::/64'])
        await add.click()
        const source = page.getByRole('dialog', { name: '添加 Git 仓库' })
        const address = field(source, 'Git 仓库地址')
        await address.fill('ssh://git:secret@127.0.0.1/team/demo.git')
        const save = button(source, '保存并选用')
        assert.ok(await save.isDisabled())
        await address.fill('git@git.example.test:team/demo.git')
        assert.equal(await field(source, '来源别名').inputValue(), 'demo')
        assert.ok(await save.isDisabled())
        await address.fill(gitHost.url)
        await button(source, '读取 SSH 指纹').click()
        await source.getByText(gitHost.pin, { exact: false }).waitFor()
        assert.ok(await save.isDisabled())
        await source.getByRole('checkbox', { name: /我已与仓库管理员核对/ }).check()
        await noOverflow(page)
        await save.click()
        await field(page, '仓库1别名').waitFor()
        const test = button(page, '测试连接')
        assert.ok(await test.isDisabled())
        await choose(page, '选择凭据 git.demo', '测试私钥 · ' + cred.id + ' · v1', '测试私钥')
        await test.click()
        const dialog = page.getByRole('dialog', { name: /测试 Git 连接/ })
        await text(dialog, '仓库连接成功').waitFor()
        await text(dialog, '默认分支 · main').waitFor()
        await button(dialog, '标签 1').click()
        await text(dialog, 'v1.0').waitFor()
        await field(dialog, '筛选远程分支或标签').fill('stable')
        await button(dialog, '分支 2').click()
        await text(dialog, 'release/stable').waitFor()
        await noOverflow(page)
        await button(dialog, '选用分支').click()
        assert.equal(await field(page, '仓库1引用').inputValue(), 'release/stable')
        const before = await call('delivery/repositories', { id: project.id })
        assert.equal(before.set.items.length, 0)
        assert.equal(before.locks.length, 0)
        assert.equal((await call('delivery/repositories', { id: other.id })).origins.length, 0)
        await call('delivery/repositories/connect', { projectId: other.id, origin: 'demo', credentialId: cred.id, version: 1 }, 403)
        await button(page, '保存仓库').click()
        await button(page, '浏览文件').click()
        await button(page, '预览').click()
        await page.getByText('local git fixture', { exact: false }).waitFor()
        await button(page, '关闭浏览').click()
        await button(page, '锁定提交').click()
        await identifier(page, sha).first().waitFor()
        const after = await call('delivery/repositories', { id: project.id })
        assert.equal(after.locks.length, 1)
        assert.equal(after.locks[0].pins[0].commit, sha)
        assert.ok(!JSON.stringify([before, after, await page.evaluate(() => [location.href, history.state, document.body.innerText, sessionStorage, localStorage])]).includes('PRIVATE KEY'))
        await page.goto(url + '/console/modules?module=delivery&check=git_sources')
        await button(page, 'Git SSH 内网放行').click()
        // The initial loading shell and the editable policy are separate
        // dialogs. Wait for the editor to own focus before clearing the input.
        await settledDialog(page, { name: 'Git SSH 内网放行 · 当前空间' })
        assert.equal(await ips.inputValue(), '10.23.4.5/32\nfd12:3456::/64')
        await ips.fill('')
        const [preview] = await Promise.all([
          page.waitForResponse(r => r.url() === url + '/api/v1/delivery/settings/git/networks/preview'),
          button(networks, '预览放行变更').click(),
        ])
        assert.equal(preview.status(), 200)
        assert.equal((await preview.json()).removed.length, 2)
        await networks.getByText(/撤销 2 项/).waitFor()
        await button(networks, '确认保存').click()
        await networks.getByText(/内网放行已更新/).waitFor()
        assert.deepEqual((await call('delivery/settings/git/networks')).networks, [])
        assert.deepEqual(errors, [])
        await noOverflow(page)
        console.log('Project SSH Git registration, host verification, vault references, pre-save test, branches, browsing and locking passed')
      } finally { await browser.close() }
    }, undefined, 'delivery,gitsshfixture', { gitClient: true })
  } finally {
    child.stdin.end()
    await done
  }
} finally { rmSync(root, { recursive: true, force: true }) }
