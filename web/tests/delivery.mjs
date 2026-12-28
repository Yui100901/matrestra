import assert from 'node:assert/strict'
import { resumeInventory, switchUnits } from './delivery-inventory.mjs'
import { namedProducts } from './delivery-products.mjs'
import { deliveryFlow } from './delivery-flow.mjs'
import { execFileSync } from 'node:child_process'
import { mkdtempSync, mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { createHmac } from 'node:crypto'
import { launch, recordBuild, withHost } from './runtime.mjs'
import { cancelImpact, saveOnce } from './delivery-save.mjs'
import { acknowledge, api, apply, assign, bootstrap, button, choose, enable, field, identifier, member, newProjectFrom, noOverflow, secret, text, verifyCopy } from './live.mjs'

import { areas, emptyInventory, jobDraft } from '../src/features/delivery/job.ts'
import { fragment, supported } from '../src/features/delivery/templates.ts'
import { append } from '../src/features/engine/model.ts'

const binding = { profile: 'selected@1', target: 'named@2', repository: true, product: 'secondary' }
const chain = fragment({ recipe: 'BUILD_DISTRIBUTE', ...binding })
assert.deepEqual(supported([{ type: 'delivery.shell', version: 1 }]), { BUILD_ONLY: true, BUILD_DISTRIBUTE: false, HISTORY_DEPLOY: false })
assert.ok(supported([{ type: 'delivery.deploy', version: 1 }]).HISTORY_DEPLOY)
assert.equal(append(chain, chain).nodes[6].inputs[0].from, 'build_2')
assert.equal(chain.nodes[2].inputs[0].port, 'secondary')
const history = fragment({ recipe: 'HISTORY_DEPLOY', ...binding })
assert.deepEqual(history.nodes.map(n => n.type), ['engine.start', 'delivery.deploy', 'engine.end'])
assert.equal(history.nodes[0].parameters[0].kind, 'artifact')

const planned = emptyInventory()
planned.recipe = 'BUILD_DISTRIBUTE'
planned.parameters.push({ name: 'FLAVOR', kind: 'text' })
planned.facts[0].note = 'private old path'
const dormant = jobDraft(planned)
assert.equal(dormant.nodes[0].parameters[1].name, 'FLAVOR')
assert.ok(dormant.nodes.every(n => !n.sources.length && !n.inputs?.some(i => i.value)))
assert.ok(!JSON.stringify(dormant).includes('private old path'))

async function calculate(page) {
  const [response] = await Promise.all([page.waitForResponse('**/delivery/capacity'), button(page, '开始试算').click()])
  assert.equal(response.status(), 200)
  return response.json()
}

async function capacity(page) {
  await page.getByText(/容量试算可跳过/).waitFor()
  await text(page, '试算交付容量').click()
  await button(page, '引用最近一次锁定').click()
  assert.equal(await field(page, '源码文件数').inputValue(), '2')
  assert.ok(Number(await field(page, '源码归档字节数').inputValue()) > 0)
  const report = await calculate(page)
  assert.equal(report.blocked, false)
  assert.equal(report.source, 'lock')
  assert.ok(report.lockedAt && report.sampledAt)
  await page.getByText(/源码来自仓库锁定.*试算于/).waitFor()
  await page.getByText(/产物合计 · 待实测/).waitFor()
  await field(page, '源码文件数').fill('4097')
  assert.equal(await text(page, '容量试算结果').count(), 0)
  await field(page, '源码归档字节数').fill('9007199254740993')
  const manual = await calculate(page)
  assert.equal(manual.blocked, false)
  assert.equal(manual.source, 'manual')
  assert.equal(manual.checks[0].exact, '9007199254740993')
  await page.getByText(/源码归档 · 9,007,199,254,740,993 字节/).waitFor()
  await page.getByText(/源码文件数 · 4,097 个/).waitFor()
  await field(page, '源码文件数').fill('0')
  await field(page, '源码归档字节数').clear()
  await calculate(page)
  await page.getByText(/源码归档 · 待实测/).waitFor()
  await page.getByText(/源码文件数 · 0 个/).waitFor()
  assert.doesNotMatch(await page.locator('main').innerText(), /上限|超出|拆分交付/)
  await noOverflow(page)
}

// An old snapshot keeps its original decision. Recalculate through the real
// endpoint without replacing the saved inventory or the comparison.
async function historicalCapacity(page) {
  const pattern = '**/api/v1/delivery/migrations/detail'
  await page.route(pattern, async route => {
    const response = await route.fetch()
    const data = await response.json()
    data.capacity = { blocked: true, checks: [{ code: 'source_files', used: 4097, limit: 4096, blocked: true, atLeast: false }] }
    data.inventory.estimate = { sourceFiles: 4097, products: [] }
    data.blockers = ['capacity']
    data.state = 'blocked'
    return route.fulfill({ response, json: data })
  }, { times: 1 })
  await button(page, '返回作业列表').click()
  await button(page, '查看盘点').click()
  await text(page, '历史容量试算').waitFor()
  await text(page, '待重新对照').waitFor()
  assert.equal(await text(page, '交接受阻').count(), 0)
  await page.getByText(/源码文件数 · 4,097 个 .*当时上限 4,096 个，旧规则判定超限/).waitFor()
  const [response] = await Promise.all([page.waitForResponse('**/delivery/capacity'), button(page, '按当前规则试算').click()])
  assert.equal((await response.json()).blocked, false)
  await text(page, '源码文件数 · 4,097 个').waitFor()
  assert.ok(await button(page, '登记双跑结果').isEnabled())
  await noOverflow(page)
}

async function migration(page, url, project) {
  await page.goto(url + '/console/projects?project=' + project.id + '&tab=delivery&panel=migrations')
  await text(page, '暂无作业盘点').waitFor()
  await button(page, '登记作业').click()
  await resumeInventory(page)
  await field(page, '作业名称').fill('catalog-package')
  await field(page, '作业负责人').fill('example team')
  await choose(page, '交付类型', '构建并跨机分发')
  await button(page, '添加公开参数').click()
  await field(page, '参数名 1').fill('FLAVOR')
  for (const [id, label] of Object.entries(areas)) {
    if (id !== 'credentials') await field(page, label).fill('sample ' + id)
  }
  await choose(page, '插件处理方式', '未支持')
  await choose(page, '凭据用途', '仓库读取')
  await text(page, '试算交付容量').click()
  await button(page, '添加试算产物').click()
  await switchUnits(page)
  await choose(page, '产物 1 字节数单位', 'MiB')
  await field(page, '产物 1 字节数').fill('8')
  await field(page, '产物 1 条目数').fill('2048')
  await button(page, '添加试算产物').click()
  assert.equal((await calculate(page)).blocked, false)
  await page.getByText(/产物合计 · 至少 8,388,608 .*合计待实测/).waitFor()
  await field(page, '产物 2 字节数').fill('8388608')
  await field(page, '产物 2 条目数').fill('2048')
  assert.equal((await calculate(page)).blocked, false)
  await text(page, '产物合计 · 16,777,216 字节').waitFor()
  await field(page, '产物 2 字节数').fill('8388609')
  await field(page, '产物 2 条目数').fill('2049')
  await button(page, '添加试算产物').click()
  await field(page, '产物 3 字节数').fill('67108865')
  await field(page, '源码文件数').fill('4097')
  const large = await calculate(page)
  assert.equal(large.productCount, 3)
  assert.equal(large.blocked, false)
  await text(page, '产物 2 条目数 · 2,049 个').waitFor()
  await text(page, '产物合计 · 83,886,082 字节').waitFor()
  await choose(page, '凭据用途', '作业授权')
  const preview = await calculate(page)
  assert.deepEqual(preview.checks.filter(c => c.blocked).map(c => c.code), ['build_credential'])
  await page.getByText(/作业秘密与导出产物互斥/).waitFor()
  await noOverflow(page)
  await saveOnce(page, '保存盘点', 'delivery/migrations/apply')
  // Neither job had an ID when edited. Only an explicit restore can take
  // the earlier partial inventory out of the list.
  await button(page, '恢复暂存').click()
  assert.equal(await field(page, '作业名称').inputValue(), 'preserve-other-job')
  await button(page, '暂存并返回').click()
  await button(page, '放弃暂存').click()
  await button(page, '查看盘点').click()
  await text(page, '交接受阻').waitFor()
  await text(page, '容量试算结果').waitFor()
  await page.getByText(/作业盘点 · 试算于 .*产物 3 项/).waitFor()
  await text(page, '产物合计 · 83,886,082 字节').waitFor()
  await page.getByText(/作业秘密与导出产物互斥/).waitFor()
  assert.equal(await button(page, '确认旧入口已停用').count(), 0)
  await button(page, '预览迁移草稿').click()
  await button(page, '仅保存草稿').waitFor()
  await noOverflow(page)
  await saveOnce(page, '仅保存草稿', 'engine/save', true)
  await text(page, '继续编辑执行图').waitFor()
  const graph = (await api(page, url, 'engine')).find(v => v.name === 'catalog-package')
  assert.equal(graph.latest, 0)
  const { draft } = await api(page, url, 'engine/detail', { id: graph.id, version: 0 })
  assert.deepEqual(draft.nodes.map(n => n.type), ['engine.start', 'delivery.shell', 'delivery.deploy', 'engine.end'])
  assert.deepEqual(draft.nodes[0].parameters.map(p => p.name), ['repository', 'FLAVOR'])
  assert.ok(draft.nodes.every(n => !n.sources?.length && !n.inputs?.some(i => i.value)))
  assert.ok(!JSON.stringify(draft).includes('sample workspace'))
  await button(page, '登记双跑结果').click()
  assert.ok(await button(page, '保存对照').isDisabled())
  await noOverflow(page)
  await button(page, '取消对照').click()
  await historicalCapacity(page)
}

async function chainDraft(page, url, project) {
  await page.goto(url + '/console/projects?project=' + project.id + '&tab=delivery&panel=chains')
  await page.getByRole('button', {name:/新建执行链$/}).click()
  const recipes = page.getByRole('group',{name:'执行链预设'})
  await recipes.getByText('构建并部署', {exact:true}).click()
  await page.getByRole('button',{name:/新建构建配置$/}).click()
  const dialog = page.getByRole('dialog',{name:'配置构建节点'})
  await button(dialog,'填入静态站点示例').click()
  assert.ok(await button(dialog,'保存并绑定').isDisabled())
  await button(dialog,'取消').click()
  await button(page,'放弃并离开').click()
  await recipes.getByText('普通执行链', {exact:true}).click()
  await field(page,'执行链名称').fill('唯一交付草稿')
  const path = '**/api/v1/engine/save'
  let first
  await page.route(path, async route => {
    const response = await route.fetch()
    assert.equal(response.status(), 200)
    first = route.request().postDataJSON()
    await route.abort('connectionreset')
  }, { times: 1 })
  await button(page,'创建并编辑执行链').click()
  await page.getByText(/连接失败，请检查网络后重试/).waitFor()
  assert.match(first.requestId, /^[0-9a-f-]{36}$/)
  const [retry] = await Promise.all([page.waitForResponse(path), button(page,'创建并编辑执行链').click()])
  assert.equal(retry.status(),409)
  assert.deepEqual(retry.request().postDataJSON(), first)
  const copies = (await api(page, url, 'engine')).filter(v => v.name === first.name)
  assert.equal(copies.length,1)
  assert.equal(copies[0].revision,1)
  assert.equal(copies[0].latest,0)
  assert.equal(copies[0].projectId,project.id)
  assert.equal((await api(page, url, 'delivery/builds', { id: project.id })).recent.length,0)
}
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
  return { cwd, git, source: { url: pathToFileURL(cwd).href, repository: 'fixture/' + name, id: name === 'app' ? 9 : 10 }, sha: git('rev-parse', 'HEAD') }
}
try {
  const a = repo('app')
  const b = repo('shared')
  const gitSources = { app: a.source, shared: b.source }
  for (const tag of ['delivery', 'complete']) {
    await withHost('dist-' + tag, async (url, code, runtime) => {
      recordBuild(tag, runtime)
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
      await assign(admin, url, user.id, '登记来源', ['projects.create', 'projects.read', 'projects.manage', 'projects.automate', 'delivery.read', 'delivery.sources', 'delivery.checkout', 'delivery.trigger', 'delivery.configure', 'delivery.build', 'delivery.artifacts', 'delivery.deploy', 'delivery.targets', 'delivery.migrate', 'delivery.handover', 'delivery.execute', 'engine.create', 'engine.edit', 'engine.read', 'engine.publish', 'engine.rules', 'engine.run', 'vault.manage', 'vault.use'])
      await assign(admin, url, viewer.id, '读取仓库', ['projects.read', 'delivery.read'])
      await view.goto(url + '/console/delivery')
      await text(view, '请联系管理员分配可读项目，或申请创建项目权限。').waitFor()
      assert.equal(await view.getByRole('link', { name: '前往创建项目' }).count(), 0)
      const project = await newProjectFrom(page, url, 'delivery', '项目交付', '临时交付')
      await button(page, '配置仓库').waitFor()
      await button(page, '返回项目列表').click()
      await field(page, '搜索项目').fill('no-match')
      await field(page, '搜索项目').press('Enter')
      await button(page, '清空条件').click()
      assert.equal(await field(page, '搜索项目').inputValue(), '')
      await button(page, project.name).click()
      const section = name => page.getByRole('navigation', { name: '项目分区' }).getByRole('link', { name, exact: true })
      if (new URL(page.url()).searchParams.get('panel') !== 'repos') await section('仓库').click()
      await button(page, '配置仓库').click()
      if (tag === 'delivery') {
        await button(page, '添加仓库').click()
        for (let i = 0; i < 9; i++) await button(page, '添加子模块').click()
        await field(page, '仓库1子模块目录9').fill('modules/extra')
        for (let i = 1; i < 9; i++) await button(page, '添加仓库').click()
        await field(page, '仓库9目录').fill('dir/'.repeat(135) + 'last')
        await noOverflow(page)
        await button(page, '取消').click()
        await button(page, '配置仓库').click()
        assert.equal(await field(page, '仓库9目录').count(), 0)
      }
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
      await saveOnce(page, '保存仓库', 'delivery/repositories/apply', true)
      const [locked] = await Promise.all([page.waitForResponse(r => r.url().endsWith('/repositories/lock')), button(page, '锁定提交').click()])
      assert.equal(locked.status(), 200)
      await identifier(page, a.sha).waitFor()
      await identifier(page, b.sha).waitFor()
      const algorithm = page.locator('code[title]').filter({ hasText: /^[a-f0-9]{8}…[a-f0-9]{8}$/i })
      const digest = await algorithm.getAttribute('title')
      assert.match(digest, /^[a-f0-9]{64}$/i)
      await verifyCopy(page, '复制仓库锁定摘要', digest)
      await capacity(page)
      assert.equal((await api(page, url, 'delivery/repositories', { id: project.id })).locks.length, 1)
      assert.ok(!(await page.locator('main').innerText()).includes(digest))
      await noOverflow(page)
      await view.goto(url + '/console/delivery?panel=repos')
      await button(view, project.name).click()
      await identifier(view, a.sha).waitFor()
      for (const label of ['配置仓库', '锁定提交']) assert.equal(await button(view, label).count(), 0)
      const repoUrl = url + '/console/delivery?project=' + project.id + '&panel=repos&repository='
      await view.goto(repoUrl + 'shared')
      await view.getByText(/检出目录 src\/shared/).waitFor()
      assert.ok(!(await view.locator('main').innerText()).includes('src/app'))
      await button(view, '全部仓库').click()
      await identifier(view, a.sha).waitFor()
      await view.goto(repoUrl + 'missing')
      await text(view, '当前仓库不可用，请重新选择仓库。').waitFor()
      await view.goto(repoUrl + 'shared&repository=app')
      await view.getByText(/此项目链接已失效/).waitFor()
      assert.equal(await button(view, '全部仓库').count(), 0)
      await api(view, url, 'delivery/targets', { id: project.id }, 403)
      await api(view, url, 'delivery/repositories/lock', { projectId: project.id, revision: 1 }, 403)
      await chainDraft(page, url, project)
      await migration(page, url, project)
      await page.goto(url + '/console/projects?project=' + project.id + '&tab=delivery&panel=hooks')
      if (tag === 'delivery') {
        const proof = { password: user.password }
        const sensitive = async (base, change, value) => {
          const { token } = await api(page, url, base + '/review', { change, value, proof })
          return api(page, url, base + '/apply', { change, value, token })
        }
        const key = secret()
        const cred = await api(page, url, 'vault/apply', {
          change: { action: 'create', name: '投递凭据', purpose: 'integration' }, value: key,
        })
        await sensitive('vault', { action: 'attach', id: cred.id, revision: cred.revision, kind: 'job', memberId: user.id, target: 'hook.' + project.id + '.app' }, '')
        const draft = { nodes: [{ id: 'start', type: 'engine.start', version: 1, sources: ['WEBHOOK'] },
          { id: 'end', type: 'engine.end', version: 1 }], edges: [{ from: 'start', to: 'end' }] }
        const graph = await api(page, url, 'engine/save', { name: '签名入口', draft })
        const { plan } = await api(page, url, 'engine/preview', { id: graph.id, revision: graph.revision, name: graph.name, draft })
        await api(page, url, 'engine/publish', { id: graph.id, revision: graph.revision, digest: plan.digest })
        const rule = await sensitive('engine/rules', { action: 'publish', spec: { graphId: graph.id, version: 1, source: 'WEBHOOK', entry: 'start', issuer: 'git.' + project.id + '.app', maxAgeSeconds: 300 } })
        await sensitive('engine/rules', { action: 'enable', id: rule.id, revision: rule.revision })
        await page.getByRole('heading',{name:'变更入口',exact:true}).waitFor()
        await button(page, '新建绑定').click()
        await choose(page, '目标执行图', '签名入口')
        await choose(page, '匹配规则', 'start · v1 · ' + rule.id)
        await field(page, '签名凭据标识').fill(cred.id)
        await noOverflow(page)
        const saved = await saveOnce(page, '保存停用草稿', 'delivery/hooks/apply')
        assert.equal(saved.enabled, false)
        assert.equal(saved.revision, 1)
        await text(page, '已暂停').waitFor()
        assert.equal(await page.getByText(/^\/hooks\/gitea\//).count(), 0)
        await button(page, '修改绑定').click()
        await field(page, '签名凭据标识').fill('not-assigned')
        const [invalid] = await Promise.all([
          page.waitForResponse('**/delivery/hooks/preview'), button(page, '保存并启用').click(),
        ])
        assert.equal(invalid.status(), 403)
        assert.equal(await page.getByRole('dialog').count(), 0, 'invalid binding prompted for identity')
        await field(page, '签名凭据标识').fill(cred.id)
        await button(page, '保存并启用').click()
        await apply(page, user.password)
        const hook = await page.getByText(/^\/hooks\/gitea\//).textContent()
        const raw = JSON.stringify({ repository: { id: 9, full_name: 'fixture/app' }, after: a.sha, ref: 'refs/heads/main' })
        const send = () => fetch(url + hook, { method: 'POST', body: raw, headers: { 'Content-Type': 'application/json', 'X-Gitea-Delivery': 'fixture-event', 'X-Gitea-Event': 'push',
          'X-Gitea-Signature': createHmac('sha256', key).update(raw).digest('hex') } })
        assert.equal((await send()).status, 202)
        assert.equal((await send()).status, 200)
        await field(page, '投递号或跟踪号').fill('fixture-event')
        await button(page, '查询投递').click()
        await page.getByText(/受理成功/).waitFor()
        await noOverflow(page)
        await button(page, '暂停').click()
        await cancelImpact(page, ['Gitea Hook', '尚未开始', rule.id, saved.id])
        assert.equal((await send()).status, 200)
        await button(page, '暂停').click()
        await acknowledge(page, '/delivery/hooks/review')
        assert.equal((await send()).status, 409)
        await button(page, '新建绑定').click()
        await choose(page, '触发方式', '变更轮询')
        await choose(page, '目标执行图', '签名入口')
        await choose(page, '匹配规则', 'start · v1 · ' + rule.id)
        await button(page, '保存并启用').click()
        await apply(page, user.password)
        await button(page, '立即轮询').click()
        await cancelImpact(page, ['当前基线', '尚未建立', rule.id])
        const poll = async expected => {
          await button(page, '立即轮询').click()
          const result = page.waitForResponse('**/delivery/hooks/poll')
          await acknowledge(page, '/delivery/hooks/review')
          assert.equal((await (await result).json()).decision, expected)
        }
        await poll('baseline')
        await poll('unchanged')
        writeFileSync(join(a.cwd, 'app.txt'), 'next isolated commit')
        a.git('commit', '-qam', 'fixture polling')
        a.sha = a.git('rev-parse', 'HEAD')
        await poll('accepted')
        await poll('unchanged')
        await button(page, '暂停').click()
        await acknowledge(page, '/delivery/hooks/review')
      }
      if (tag === 'complete') {
        // The archive crosses both the former payload and tar limits.
        const payload = 17 * 1024 * 1024 + 7
        writeFileSync(join(a.cwd, 'app.txt'), Buffer.alloc(payload))
        a.git('add', 'app.txt')
        a.git('commit', '-qm', 'large repository')
        await page.goto(url + '/console/projects?project=' + project.id + '&tab=delivery&panel=repos')
        const lock = async () => (await Promise.all([page.waitForResponse('**/delivery/repositories/lock'), button(page, '锁定提交').click()]))[0]
        const response = await lock()
        assert.equal(response.status(), 200)
        const large = await response.json()
        assert.ok(large.bytes > payload)
        assert.equal(large.files, 2)
        assert.notEqual(large.digest, digest)
        await identifier(page, a.git('rev-parse', 'HEAD')).waitFor()
        // Use the Git index to build a link fixture on Windows as well.
        writeFileSync(join(a.cwd, 'link-target'), 'app.txt')
        const link = a.git('hash-object', '-w', 'link-target')
        a.git('update-index', '--add', '--cacheinfo', '120000,' + link + ',unsafe')
        a.git('commit', '-qm', 'reject link')
        const failure = await lock()
        assert.equal(failure.status(), 422)
        assert.equal((await failure.json()).code, 'source_tree')
        await page.getByText(/源码树或子模块校验失败/).waitFor()
        const pageData = await api(page, url, 'delivery/repositories', { id: project.id })
        assert.deepEqual(pageData.locks.map(v => v.digest).sort(), [digest, large.digest].sort())
        await noOverflow(page)
      }
      // A stale summary may point to a build that can no longer be read.
      // Only the listing is simulated. The project's detail gate is real.
      assert.deepEqual(await api(page, url, 'delivery/tasks', {}), { items: [], more: false })
      await page.route('**/delivery/tasks', route => route.fulfill({ json: { more: false, items: [
        { id: 'expired-build', object: project.id, name: '临时交付 · 旧任务', actor: user.id,
          status: 'review', state: 'pending', updatedAt: Date.now() },
      ] } }))
      await page.goto(url + '/console/tasks')
      const stale = page.getByRole('article', { name: '临时交付 · 旧任务' })
      const detail = page.waitForResponse('**/delivery/builds/detail')
      await stale.getByRole('link', { name: '查看原任务' }).click()
      const response = await detail
      assert.deepEqual(response.request().postDataJSON(), { projectId: project.id, id: 'expired-build' })
      assert.equal(response.status(), 403)
      await page.getByRole('heading',{name:'构建记录',exact:true}).waitFor()
      await page.getByText(/当前账号无权执行此操作/).waitFor()
      await noOverflow(page)
      // In a clean tab choose a non-first project, then switch via the
      // console menu. The URL may override that choice, never a list default.
      if (tag === 'complete') await enable(admin, url, 'scenes', 'containers')
      await assign(admin, url, user.id, '跨模块项目读取', ['projects.read', 'projects.settings',
        ...(tag === 'complete' ? ['scenes.read', 'containers.read'] : [])])
      const other = await api(page, url, 'projects/apply', { change: { action: 'create', name: 'A 另一个项目' } })
      await page.setViewportSize({ width: 1440, height: 960 })
      await page.goto(url + '/console/delivery?project=' + other.id)
      await identifier(page, other.id).first().waitFor()
      const menu = async (name, expected) => {
        await field(page, '查找菜单').fill(name)
        await page.getByRole('navigation', { name: '功能导航' }).getByRole('link', { name, exact: true }).click()
        if (!expected) return
        await identifier(page.locator('main'), expected.id).first().waitFor()
        await page.locator('main').getByText(expected.name, { exact: false }).first().waitFor()
      }
      await button(page, '返回项目列表').click()
      await button(page, project.name).click()
      await identifier(page, project.id).first().waitFor()
      await section('环境变量').click()
      await text(page, project.name + ' / 项目默认').waitFor()
      if (tag === 'complete') await menu('场景与操作', project)
      await menu('项目管理')
      await button(page, other.name).click()
      await identifier(page, other.id).first().waitFor()
      if (tag === 'complete') await menu('容器管理', other)
      await menu('项目管理')
      await button(page, other.name).click()
      await section('仓库').click()
      await identifier(page, other.id).first().waitFor()
      await page.goto(url + '/console/delivery?project=' + project.id + '&project=' + other.id)
      await page.getByText(/请重新选择项目/).waitFor()
      assert.equal(await page.getByRole('tab').count(), 0)
      await button(page, project.name).click()
      await identifier(page, project.id).first().waitFor()
      await page.goto(url + '/console/delivery?project=missing')
      await page.getByText(/请重新选择项目/).waitFor()
      assert.equal(await page.getByRole('tab').count(), 0)
      await deliveryFlow(page, url, project, other)
      if (tag === 'delivery') await namedProducts(page, url, project)
      assert.deepEqual(errors, [])
      console.log(tag + ' repository locks, project graph, scoped access, migration drafts, narrow layout and read-only access passed')
    }, run => run('setup-code'), tag, { gitSources })
  }
} finally {
  rmSync(root, { recursive: true, force: true })
  await browser.close()
}
