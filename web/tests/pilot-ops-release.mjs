import { recordBuild, withHost } from './runtime.mjs'
import { acknowledge, api, button, check, choose, enable, field, identifier, saveProject, settledDialog, text } from './live.mjs'
import { readFileSync, mkdtempSync, rmSync, writeFileSync, mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { tmpdir } from 'node:os'
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'

// Re-enter through the service card, so a stale editor result cannot satisfy
// the history check. Match both original operation IDs in the exported record.
async function verifyHistory(page, call, project, job, fixture, writes) {
  const before = await fixture.inspect?.(job)
  const recorded = [...writes]
  const query = new URLSearchParams({ project, tab: 'delivery', panel: 'services' })
  await page.goto(new URL('/console/projects?' + query, page.url()).href)
  await text(page, '已激活版本 · ' + job.id.slice(-8)).waitFor()
  const rejected = fixture.rejected
  await text(page, rejected ? '发布时健康检查失败' : fixture.probe ? '发布时健康检查通过' : '未配置健康检查').waitFor()
  if (rejected) {
    await page.getByRole('link', { name: '定位部署步骤', exact: true }).click()
    await page.waitForURL(u => u.searchParams.get('run') === job.runId && u.searchParams.get('attempt') === job.id)
  } else {
    await button(page, '查看部署').click()
  }
  const detail = page.getByRole('dialog', { name: '部署详情' })
  await detail.getByText('部署前基线', { exact: true }).waitFor()
  await text(detail, '版本槽 ' + job.id).waitFor()
  await text(detail, '摘要 ' + job.after.digest).waitFor()
  await detail.getByText('核验结果 · ' + (rejected ? '未通过或未完成' : fixture.probe ? '健康检查通过' : '完整性核验通过'), { exact: false }).waitFor()
  await identifier(detail, job.id).first().waitFor()
  await identifier(detail, job.runId).first().waitFor()
  await button(detail, '关闭详情').click()
  if (!rejected) {
    await page.getByRole('link', { name: /^从仓库发布静态站点 · .+ · v1$/ }).click()
    await page.waitForURL(u => u.searchParams.get('view') === 'history' && u.searchParams.get('chain') === job.artifact.graphId)
    const route = new URL(page.url()).searchParams
    assert.equal(route.get('entryTarget'), job.target.id + '@' + job.target.revision)
    assert.equal(route.get('version'), String(job.artifact.version))
    await field(page, '搜索运行记录').fill(job.runId)
    await button(page, '按运行编号直查').click()
  }
  await text(page, rejected ? '运行结果 · 失败' : '运行结果 · 成功').waitFor()
  const saved = page.waitForEvent('download')
  await button(page, '导出运行记录').click()
  const data = JSON.parse(readFileSync(await (await saved).path(), 'utf8'))
  assert.equal(data.run.id, job.runId)
  assert.equal(data.run.graphId, job.artifact.graphId)
  assert.equal(data.run.version, job.artifact.version)
  assert.equal(data.run.status, job.status)
  assert.equal(data.attempts.length, 2)
  await button(page, '查看运行图').click()
  for (const id of [job.artifact.buildId, job.id]) {
    const attempt = data.attempts.find(a => a.operation === id)
    const expected = id === job.id ? job.status : 'success'
    assert.ok(attempt && attempt.status === expected)
    const node = button(page, '运行节点 ' + attempt.node)
    await node.click()
    assert.equal(await node.getAttribute('data-status'), expected)
    await page.getByLabel('运行详情 · ' + attempt.node, { exact: true }).waitFor()
  }
  const history = await call('delivery/deployments', { projectId: project, offset: 0 })
  assert.deepEqual(history.items, [job])
  assert.deepEqual(writes, recorded)
  assert.deepEqual(await fixture.inspect?.(job), before)
}

// The caller owns the loopback-only SSH fixture. The console starts empty,
// with no server role. Docker uses a trusted local origin. The Linux fixture
// also exercises adding a new Git SSH URL and trusting its host key.
export async function sameServerRelease(browser, fixture) {
  const { password: secret, pin } = fixture
  const root = fixture.root || '/srv/releases'
  const repo = fixture.repo || mkdtempSync(join(tmpdir(), 'matrestra-deploy-'))
  const git = (...args) =>
    execFileSync('git', ['-c', 'user.name=test', '-c', 'user.email=ci@example.test', ...args], {
      cwd: repo,
      encoding: 'utf8',
      env: { PATH: process.env.PATH, HOME: repo, GIT_CONFIG_NOSYSTEM: '1', GIT_CONFIG_GLOBAL: '/dev/null' },
    }).trim()
  try {
    git('init', '-q', '--initial-branch=main')
    mkdirSync(join(repo, 'www'))
    writeFileSync(join(repo, 'www/index.html'), 'Matrestra release on one server\n')
    git('add', '.')
    git('commit', '-qm', 'First version')
    const commit = git('rev-parse', 'HEAD')
    const gitSources = fixture.git ? undefined : { demo: { url: pathToFileURL(repo).href, repository: 'test/demo' } }
    // Loopback Git is available only in the repository's browser-test build.
    // Exercise the normal complete assembly when the origin is preconfigured.
    const assembly = fixture.git ? 'delivery' : 'complete'
    await withHost(
      'dist-' + assembly,
      async (url, _, runtime) => {
        if (fixture.inspect) recordBuild(assembly, runtime)
        const page = await browser.newPage({ viewport: { width: 1344, height: 870 } })
        page.setDefaultTimeout(20000)
        const errors = []
        page.on('pageerror', (e) => errors.push(e.name))
        const writes = []
        page.on('request', request => {
          const path = new URL(request.url()).pathname
          if (/\/(engine\/start|deployments\/apply|repositories\/lock)$/.test(path)) writes.push(path)
          if (request.url().includes(secret) || (request.postData() || '').includes('PRIVATE KEY')) errors.push('credential leak')
        })
        const click = (name) => button(page, name).click()
        const fill = (name, value) => field(page, name).fill(value)
        const go = (name) => page.goto(url + '/console/' + name)
        const call = (path, body, status) => api(page, url, path, body, status)
        const password = readFileSync(join(runtime.root, 'db', 'initial-root-password.txt'), 'utf8').trim()
        const host = '127.0.0.1'
        try {
          await call('login', { space: 'default', handle: 'root', password })
          const me = await call('me')
          await enable(page, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery')
          // Provision only the private test credentials through the helper.
          // The browser chooses the references and performs both trust checks.
          const provision = async (name, purpose, kind, target, value) => {
            const cred = await call('vault/apply', { change: { action: 'create', purpose, name }, value })
            const change = { action: 'attach', id: cred.id, revision: cred.revision, kind, target, memberId: me.member.id }
            const body = { change, value: '' }
            const { token } = await call('vault/review', { ...body, proof: { password } })
            await call('vault/apply', { ...body, token })
            return cred
          }
          await go('projects')
          const skip = button(page, '跳过并进入工作台')
          await skip.or(button(page, '新建项目')).first().waitFor()
          if (await skip.isVisible()) {
            await skip.click()
            await page.waitForURL('**/console/home')
            await go('projects')
          }
          await click('新建项目')
          const dialog = await settledDialog(page)
          await field(dialog, '项目名称').fill('发布演练')
          const saved = await saveProject(page, () => button(dialog, '保存').click(), 'create')
          await page.waitForURL(u => u.searchParams.get('project') === saved.id)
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
          if (fixture.git) {
            const key = await provision('仓库私钥', 'delivery', 'job', 'git.demo', fixture.git.key)
            await page.getByRole('button', { name: /添加 Git 仓库$/ }).click()
            const source = page.getByRole('dialog', { name: '添加 Git 仓库' })
            await field(source, 'Git 仓库地址').fill(fixture.git.url)
            await button(source, '读取 SSH 指纹').click()
            await source.getByText(fixture.git.pin, { exact: false }).waitFor()
            assert.ok(await button(source, '保存并选用').isDisabled())
            await source.getByRole('checkbox', { name: /我已与仓库管理员核对/ }).check()
            await button(source, '保存并选用').click()
            await choose(page, '选择凭据 git.demo', '仓库私钥 · ' + key.id + ' · v1', '仓库私钥')
          } else {
            await click('配置仓库')
            await click('添加仓库')
          }
          await fill('仓库1别名', 'app')
          await fill('仓库1目录', 'src')
          await click('保存仓库')
          await click('锁定提交')
          await identifier(page, commit).first().waitFor()
          const locked = (await call('delivery/repositories', { id: project })).locks
          assert.equal(locked.length, 1)
          assert.equal(locked[0].pins[0].commit, commit)
          const sourceState = await fixture.state?.()
          writeFileSync(join(repo, 'www/index.html'), 'Unapproved branch tip\n')
          git('commit', '-am', 'Advance branch after lock', '-q')
          const tip = git('rev-parse', 'HEAD')
          assert.notEqual(tip, commit)
          console.log('Created project, locked commit', commit.slice(0, 12), 'and advanced branch to', tip.slice(0, 12))
          const repositories = page.url()
          await go('servers')
          const create = page.getByRole('button', { name: /接入服务器$/ })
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
          assert.equal(detail.endpoints[0].port, fixture.port)
          const cred = await provision('测试连接', 'connection', 'connection', endpointId, secret)
          await page.reload()
          await fill('SSH 登录用户', 'ci')
          await choose(page, 'SSH 认证方式', '远端密码')
          const refs = await call('vault/references')
          const ref = refs.find(v => v.credentialId === cred.id && v.target === endpointId)
          const suffix = ref.referenceId.slice(0, 4) + '…' + ref.referenceId.slice(-6)
          await choose(page, '连接凭据', '测试连接 · v1 · ' + suffix)
          await click('保存接入配置')
          await click('观测主机指纹')
          await button(page, '核验主机指纹').waitFor()
          assert.equal(await button(page, '只读连通测试').count(), 0)
          await click('核验主机指纹')
          await (await settledDialog(page)).getByText(pin, { exact: false }).waitFor()
          await acknowledge(page, '/ssh/review')
          const [probe] = await Promise.all([page.waitForResponse('**/ssh/probe'), click('只读连通测试')])
          assert.equal((await probe.json()).status, 'connected')
          await click('构建与部署')
          await click('设置用途')
          const build = check(page, '构建')
          assert.ok(await build.isChecked() && await check(page, '部署').isChecked())
          await page.getByRole('radio', { name: '生产', exact: true }).check()
          assert.ok(await build.isDisabled() && !(await build.isChecked()))
          await page.getByRole('radio', { name: '测试', exact: true }).check()
          await build.check()
          await fill('部署根目录', root)
          if (fixture.probe) await fill('健康检查程序（选填）', fixture.probe)
          await click('保存用途')
          await button(page, '编辑用途').waitFor()
          const settings = await call('delivery/settings', {})
          const { hosts } = settings
          assert.equal(hosts.length, 1)
          const role = hosts[0]
          assert.ok(role.build && role.deploy && role.stage === 'test' && role.managed)
          assert.ok(role.nodeId === server && role.fingerprint === pin && role.root === root)
          if (fixture.probe) {
            // Repeat the invalid role combination at the API boundary. A valid
            // probe and current revision rule out a refusal for either reason.
            assert.equal(role.probe, fixture.probe)
            await call('delivery/settings/apply', {
              revision: settings.revision,
              host: { nodeId: server, build: true, deploy: true, stage: 'production', root, probe: fixture.probe },
            }, 400)
            assert.deepEqual(await call('delivery/settings', {}), settings)
          }
          console.log('Verified SSH pin and same-server build + test role')
          await page.goto(repositories)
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
          await text(page, root + '/sample').first().waitFor()
          await click('保存实例')
          console.log('Registered service, product and selected a server')
          await page.getByRole('link', { name: '创建部署链', exact: true }).click()
          await fill('执行链名称', '从仓库发布静态站点')
          await page.getByRole('button', { name: /新建构建配置$/ }).click()
          assert.equal(await field(page, '构建超时').inputValue(), '450')
          await click('填入静态站点示例')
          assert.match(commit, /^[a-f0-9]{40}$/)
          await fill('构建脚本', [
            'set -eu',
            'test "$MATRESTRA_REPO_APP_COMMIT" = ' + commit,
            'test "$APP_CHANNEL" = canary',
            'test "$MATRESTRA_PARAM_APP_CHANNEL" = canary',
            'case "$MATRESTRA_WORKSPACE" in */mx-ci/work/"$MATRESTRA_PROJECT_ID"/"$MATRESTRA_RUN_ID"-*/work) ;; *) exit 35 ;; esac',
            'mkdir -p dist',
            'cp "$MATRESTRA_REPO_APP_DIR/www/index.html" dist/index.html',
          ].join('\n'))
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
          await text(page, fixture.rejected ? '运行结果 · 失败' : '运行结果 · 成功').waitFor({ timeout: 45000 })
          const jobs = (await call('delivery/deployments', { projectId: project, offset: 0 })).items
          assert.equal(jobs.length, 1)
          assert.equal(jobs[0].status, fixture.rejected ? 'failed' : 'success')
          assert.equal(jobs[0].runId, id)
          const job = jobs[0]
          assert.equal(job.target.path, root + '/sample')
          assert.ok(job.target.machine.target === server && job.target.fingerprint === pin && job.target.stage === 'test')
          assert.equal(job.healthy, !fixture.rejected)
          assert.equal(job.reason, fixture.rejected ? 'health_failed' : '')
          assert.ok(job.phase === 'confirmed' && !job.before.slot && job.after.slot === job.id)
          assert.equal(job.target.probe, !!fixture.probe)
          assert.deepEqual(errors, [])
          const records = () => call('delivery/artifacts', { projectId: project, offset: 0 })
          const snapshot = (await records()).items.find(v => v.runId === id && v.product.kind === 'directory')
          assert.ok(snapshot)
          assert.equal(snapshot.repository, locked[0].id)
          assert.equal(snapshot.nodeId, server)
          assert.equal(snapshot.pins[0].commit, commit)
          assert.equal(snapshot.id, job.input.artifactId)
          assert.equal(snapshot.digest, job.after.digest)
          assert.deepEqual(writes, ['/api/v1/delivery/repositories/lock', '/api/v1/engine/start'])
          await verifyHistory(page, call, project, job, fixture, writes)
          assert.deepEqual(errors, [])
          if (sourceState) assert.equal((await fixture.state()).fetches, sourceState.fetches)
          console.log('Verified pinned build, active slot and read-only run history', JSON.stringify({
            run: id.slice(-8), deployment: job.id.slice(-8), artifact: snapshot.id.slice(-8),
            status: job.status, health: job.target.probe ? (job.healthy ? 'passed' : 'failed') : 'unchecked',
            branchAdvanced: tip !== snapshot.pins[0].commit, digest: snapshot.digest,
          }))
          if (fixture.rejected) return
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
          assert.equal((await call('delivery/deployments', { projectId: project, offset: 0 })).items.length, 1)
          await fixture.inspect?.(job)
          if (sourceState) assert.equal((await fixture.state()).fetches, sourceState.fetches)
          assert.deepEqual(writes, ['/api/v1/delivery/repositories/lock', '/api/v1/engine/start', '/api/v1/engine/start'])
          console.log('Resumed from historical directory without a second deployment')
        } finally {
          await page.close()
        }
      },
      undefined,
      fixture.git ? 'delivery,gitsshfixture' : 'complete',
      { gitSources, gitClient: !!fixture.git },
    )
  } finally {
    if (!fixture.repo) rmSync(repo, { force: true, recursive: true })
  }
}
