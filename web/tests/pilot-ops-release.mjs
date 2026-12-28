import { withHost } from './runtime.mjs'
import { api, button, choose, enable, field, identifier, text } from './live.mjs'
import { readFileSync, mkdtempSync, rmSync, writeFileSync, mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { tmpdir } from 'node:os'
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'

// The caller owns the loopback-only SSH fixture. The console starts empty,
// except for a trusted, temporary Git origin. No server role is injected.
export async function sameServerRelease(browser, fixture) {
  const { password: secret, pin } = fixture
  const repo = mkdtempSync(join(tmpdir(), 'matrestra-deploy-'))
  const git = (...args) =>
    execFileSync('git', ['-c', 'user.name=test', '-c', 'user.email=ci@example.test', ...args], {
      cwd: repo,
      encoding: 'utf8',
    }).trim()
  try {
    git('init', '-q', '--initial-branch=main')
    mkdirSync(join(repo, 'www'))
    writeFileSync(join(repo, 'www/index.html'), 'Matrestra release on one server\n')
    git('add', '.')
    git('commit', '-qm', 'First version')
    const commit = git('rev-parse', 'HEAD')
    const gitSources = { demo: { url: pathToFileURL(repo).href, repository: 'test/demo' } }
    await withHost(
      'dist-complete',
      async (url, _, runtime) => {
        const page = await browser.newPage({ viewport: { width: 1344, height: 870 } })
        page.setDefaultTimeout(20000)
        const errors = []
        page.on('pageerror', (e) => errors.push(e.name))
        const click = (name) => button(page, name).click()
        const fill = (name, value) => field(page, name).fill(value)
        const go = (name) => page.goto(url + '/console/' + name)
        const call = (path, body) => api(page, url, path, body)
        const password = readFileSync(join(runtime.root, 'db', 'initial-root-password.txt'), 'utf8').trim()
        const host = '127.0.0.1'
        try {
          await call('login', { space: 'default', handle: 'root', password })
          const me = await call('me')
          await enable(page, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery')
          await go('servers')
          const create = page.getByRole('button', { name: /接入服务器$/ })
          const skip = button(page, '跳过并进入工作台')
          await skip.or(create).first().waitFor()
          if (await skip.isVisible()) {
            await skip.click()
            await page.waitForURL('**/console/home')
            await go('servers')
          }
          await create.click()
          await fill('服务器名称', '交付一体机')
          await fill('主机地址', host)
          await fill('SSH 端口', String(fixture.port))
          await field(page, 'SSH 端口').blur()
          await click('保存服务器')
          await button(page, '构建与部署').waitFor()
          const server = new URL(page.url()).searchParams.get('server')
          const detail = await call('nodes/detail', { id: server })
          const endpointId = detail.endpoints[0].id
          const ref = { nodeId: server, nodeRevision: detail.node?.revision ?? 1 }
          assert.equal(detail.endpoints[0].port, fixture.port)
          const cred = await call('vault/apply', {
            change: { action: 'create', purpose: 'connection', name: '测试连接' },
            value: secret,
          })
          const attach = {
            change: {
              action: 'attach',
              id: cred.id,
              revision: cred.revision,
              kind: 'connection',
              target: endpointId,
              memberId: me.member.id,
            },
            value: '',
          }
          const grant = await call('vault/review', { ...attach, proof: { password } })
          await call('vault/apply', { ...attach, token: grant.token })
          const binding = await call('ssh/apply', {
            change: {
              ...ref,
              action: 'configure',
              config: { endpointId, user: 'ci', credentialId: cred.id, version: cred.version, method: 'password' },
            },
          })
          const seen = await call('ssh/observe', { ...ref, revision: binding.revision })
          assert.ok(seen.binding.observed.fingerprint === pin, 'host fingerprint mismatch')
          const trust = {
            change: { ...ref, revision: seen.binding.revision, action: 'trust', identity: seen.binding.observed },
          }
          const proof = await call('ssh/review', trust)
          const access = await call('ssh/apply', { ...trust, token: proof.token })
          assert.equal((await call('ssh/probe', { ...ref, revision: access.revision })).status, 'connected')
          await page.reload()
          await click('构建与部署')
          await click('设置用途')
          await click('保存用途')
          await button(page, '编辑用途').waitFor()
          console.log('Configured same-server build and release through the console')
          await go('projects')
          await click('新建项目')
          await fill('项目名称', '发布演练')
          await click('保存')
          const tab = (name) =>
            page.getByRole('navigation', { name: '项目分区' }).getByRole('link', { name, exact: true }).click()
          await tab('项目配置')
          await click('编辑执行设置')
          await fill('构建工作目录', '~/mx-ci/work')
          await fill('默认构建超时', '450')
          await click('保存设置')
          await text(page, '~/mx-ci/work').waitFor()
          await tab('仓库')
          const project = new URL(page.url()).searchParams.get('project')
          const set = await call('projects/variable-sets/change', {
            action: 'create', projectId: project, id: '', revision: 0, name: '灰度发布', description: '',
          })
          const batch = { projectId: project, environment: '', setId: set.id, change: '构建与部署共用',
            items: [{ base: { id: '', version: 0 }, name: 'APP_CHANNEL', kind: 'text', value: 'canary' }] }
          const { stamp } = await call('projects/variables/preview', batch)
          const { token } = await call('projects/variables/review', { batch, stamp })
          await call('projects/variables/apply', { batch, token })
          await click('配置仓库')
          await click('添加仓库')
          await fill('仓库1别名', 'app')
          await fill('仓库1目录', 'src')
          await click('保存仓库')
          await click('锁定提交')
          await identifier(page, commit).first().waitFor()
          console.log('Created project and locked Git commit', commit.slice(0, 8))
          await tab('产物')
          await page.getByRole('button', { name: /登记产物$/ }).click()
          await fill('产物名称', 'site')
          await fill('产物路径', 'dist')
          await click('保存产物')
          await text(page, 'site').first().waitFor()
          await tab('服务')
          await page.getByRole('button', { name: /登记服务$/ }).click()
          await fill('服务名称', '演练站点')
          await fill('服务标识', 'sample')
          await choose(page, '关联产物', 'site · dist', 'site')
          await page.keyboard.press('Escape')
          await click('保存服务')
          await button(page, '绑定服务器').waitFor()
          await click('选择服务器')
          await fill('新环境名称', '演练')
          await click('创建环境')
          await page.getByText(/已创建环境「演练」/).waitFor()
          await page.getByRole('combobox', { name: '服务器所属环境', disabled: false }).waitFor()
          await choose(page, '选择服务器', '交付一体机 · ' + host + ' · ' + server.slice(0, 6), '交付一体机')
          await click('关联服务器')
          await click('确认执行')
          await page.getByRole('dialog').first().waitFor({ state: 'hidden' })
          await page.reload()
          await click('绑定服务器')
          await text(page, '/srv/releases/sample').first().waitFor()
          await click('保存实例')
          console.log('Registered service, product and selected a server')
          await page.getByRole('link', { name: '创建部署链', exact: true }).click()
          await fill('执行链名称', '从仓库发布静态站点')
          await page.getByRole('button', { name: /新建构建配置$/ }).click()
          assert.equal(await field(page, '构建超时').inputValue(), '450')
          await click('填入静态站点示例')
          await fill(
            '构建脚本',
            'set -eu\ntest "$APP_CHANNEL" = canary\ntest "$MATRESTRA_PARAM_APP_CHANNEL" = canary\ncase "$MATRESTRA_WORKSPACE" in */mx-ci/work/"$MATRESTRA_PROJECT_ID"/"$MATRESTRA_RUN_ID"-*/work) ;; *) exit 35 ;; esac\nmkdir -p dist\ncp "$MATRESTRA_REPO_APP_DIR/www/index.html" dist/index.html',
          )
          await click('保存并绑定')
          await click('创建并编辑执行链')
          await click('节点 start')
          await click('绑定变量集合')
          await choose(page, '变量范围', '集合 · 灰度发布', '灰度发布')
          await click('全选')
          await click('固定选中版本')
          await click('保存草稿')
          await click('发布预检')
          await click('确认发布')
          await page.getByText(/当前仅有一个可用提交/).waitFor()
          await text(page, 'app · main · ' + commit).waitFor()
          await click('手动启动')
          const [started] = await Promise.all([page.waitForResponse('**/engine/start'), click('确认启动')])
          assert.equal(started.status(), 200)
          const { id } = await started.json()
          const locks = (await call('delivery/repositories', { id: project })).locks
          assert.equal(locks.length, 1)
          assert.equal(locks[0].pins[0].commit, commit)
          console.log('Original lock reused, no second checkout')
          await text(page, '运行结果 · 成功').waitFor({ timeout: 45000 })
          const jobs = (await call('delivery/deployments', { projectId: project, offset: 0 })).items
          assert.equal(jobs.length, 1)
          assert.equal(jobs[0].status, 'success')
          assert.equal(jobs[0].runId, id)
          assert.equal(jobs[0].target.path, '/srv/releases/sample')
          assert.deepEqual(errors, [])
          console.log('Published and ran build+deploy graph', id, 'on same machine', jobs[0].target.path)
          const records = () => call('delivery/artifacts', { projectId: project, offset: 0 })
          const snapshot = (await records()).items.find(v => v.runId === id && v.product.kind === 'directory')
          assert.ok(snapshot)
          await page.goto(url + '/console/projects?project=' + project + '&tab=delivery&panel=chains')
          await page.getByRole('button', { name: /新建执行链$/ }).click()
          await page.getByRole('group', { name: '执行链预设' }).getByText('构建', { exact: true }).click()
          await fill('执行链名称', '继续构建')
          await page.getByRole('radio', { name: '历史工作目录' }).check()
          assert.ok(!(await page.getByRole('radio', { name: '仓库提交' }).isChecked()))
          const source = page.getByRole('combobox', { name: '选择历史工作目录 workspace' })
          await source.press('Enter')
          await page.locator('.ant-select-item-option:visible').filter({ hasText: snapshot.id }).click()
          await identifier(page, snapshot.digest).first().waitFor()
          await page.getByRole('button', { name: /新建构建配置$/ }).click()
          await click('填入静态站点示例')
          await fill('构建配置名', '基于已发布站点继续构建')
          await fill('产物路径 1', '.')
          await fill('构建脚本', 'set -eu\ntest -n "$MATRESTRA_WORKSPACE_ARTIFACT_ID"\ngrep -q "Matrestra release" index.html\nmkdir logs\ncp index.html index-copy.html')
          await click('保存并绑定')
          await click('创建并编辑执行链')
          await click('发布预检')
          await click('确认发布')
          await identifier(page, snapshot.digest).first().waitFor()
          await click('手动启动')
          const [resumed] = await Promise.all([page.waitForResponse('**/engine/start'), click('确认启动')])
          assert.equal(resumed.status(), 200)
          const followup = await resumed.json()
          await text(page, '运行结果 · 成功').waitFor({ timeout: 45000 })
          const output = (await records()).items.find(v => v.runId === followup.id)
          assert.equal(output.workspaceArtifact, snapshot.id)
          assert.equal(output.product.path, '.')
          assert.equal(output.entries, 3)
          assert.ok(!output.repository)
          assert.equal((await call('delivery/repositories', { id: project })).locks.length, 1)
          assert.deepEqual(errors, [])
          console.log('Resumed from historical directory without fetching the repository', followup.id)
        } finally {
          await page.close()
        }
      },
      undefined,
      'complete',
      { gitSources },
    )
  } finally {
    rmSync(repo, { force: true, recursive: true })
  }
}
