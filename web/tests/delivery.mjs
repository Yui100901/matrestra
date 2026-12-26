import assert from 'node:assert/strict'
import { deliveryFlow } from './delivery-flow.mjs'
import { execFileSync } from 'node:child_process'
import { mkdtempSync, mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { createHmac } from 'node:crypto'
import { launch, recordBuild, withHost } from './runtime.mjs'
import { api, apply, assign, bootstrap, button, choose, enable, field, identifier, member, newProjectFrom, noOverflow, secret, text, verifyCopy } from './live.mjs'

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
  await text(page, '源码归档和构建产物各限 16 MiB').waitFor()
  await text(page, '试算交付容量').click()
  await button(page, '引用最近一次锁定').click()
  assert.equal(await field(page, '源码文件数').inputValue(), '2')
  assert.ok(Number(await field(page, '源码归档字节数').inputValue()) > 0)
  assert.equal((await calculate(page)).blocked, false)
  await page.getByText(/产物合计 · 待实测/).waitFor()
  await field(page, '源码文件数').fill('4097')
  assert.equal(await text(page, '容量试算结果').count(), 0)
  assert.equal((await calculate(page)).blocked, true)
  await page.getByText(/源码文件数 · 4,097 .*超出 1 个。.*排除非构建目录/).waitFor()
  await noOverflow(page)
}

async function migration(page, url, password) {
  await page.goto(url + '/console/delivery?panel=migrations')
  await text(page, '暂无作业盘点').waitFor()
  await button(page, '登记作业').click()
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
  await field(page, '产物 1 字节数').fill('8388608')
  await field(page, '产物 1 条目数').fill('2048')
  await button(page, '添加试算产物').click()
  assert.equal((await calculate(page)).blocked, false)
  await page.getByText(/产物合计 · 至少 8,388,608 .*合计待实测/).waitFor()
  await field(page, '产物 2 字节数').fill('8388608')
  await field(page, '产物 2 条目数').fill('2048')
  assert.equal((await calculate(page)).blocked, false)
  await page.getByText(/产物合计 · 16,777,216 .*已达上限/).waitFor()
  await field(page, '产物 2 字节数').fill('8388609')
  await field(page, '产物 2 条目数').fill('2049')
  await choose(page, '凭据用途', '作业授权')
  const preview = await calculate(page)
  assert.deepEqual(preview.checks.filter(c => c.blocked).map(c => c.code), ['product_entries', 'product_bytes', 'build_credential'])
  await page.getByText(/产物 2 条目数 · 2,049 .*超出 1 个/).waitFor()
  await page.getByText(/产物合计 · 16,777,217 .*超出 1 字节。.*独立构建产出/).waitFor()
  await page.getByText(/作业秘密与导出产物互斥/).waitFor()
  await noOverflow(page)
  await button(page, '复核盘点').click()
  await apply(page, password)
  await button(page, '查看盘点').click()
  await text(page, '交接受阻').waitFor()
  await text(page, '容量初筛发现阻断项').waitFor()
  await page.getByText(/产物合计 · 16,777,217 .*超出 1 字节/).waitFor()
  await page.getByText(/作业秘密与导出产物互斥/).waitFor()
  assert.equal(await button(page, '确认旧入口已停用').count(), 0)
  await button(page, '预览迁移草稿').click()
  await button(page, '仅保存草稿').waitFor()
  await noOverflow(page)
  await button(page, '仅保存草稿').click()
  await text(page, '继续编辑执行图').waitFor()
  const graph = (await api(page, url, 'engine')).find(v => v.name === 'catalog-package')
  assert.equal(graph.latest, 0)
  const { draft } = await api(page, url, 'engine/detail', { id: graph.id, version: 0 })
  assert.deepEqual(draft.nodes.map(n => n.type), ['engine.start', 'delivery.shell', 'delivery.deploy', 'engine.end'])
  assert.deepEqual(draft.nodes[0].parameters.map(p => p.name), ['repository', 'FLAVOR'])
  assert.ok(draft.nodes.every(n => !n.sources?.length && !n.inputs?.some(i => i.value)))
  assert.ok(!JSON.stringify(draft).includes('sample workspace'))
  await button(page, '登记双跑结果').click()
  assert.ok(await button(page, '复核对照').isDisabled())
  await noOverflow(page)
  await button(page, '取消对照').click()
}

async function wizard(page, url, project) {
  await page.goto(url + '/console/delivery?panel=artifacts')
  await text(page, '暂无已登记的产物').waitFor()
  await noOverflow(page)
  await page.goto(url + '/console/delivery?panel=deploy')
  await text(page, '暂无部署记录').waitFor()
  assert.ok(await button(page, '预览跨机计划').isDisabled())
  await noOverflow(page)
  await page.goto(url + '/console/delivery?panel=releases')
  await text(page, '暂无生产发布记录').waitFor()
  await button(page, '新建发布申请').click()
  await text(page, '没有符合条件的生产目标').waitFor()
  await page.getByRole('checkbox', { name: '涉及数据库或其他不可逆变更' }).check()
  await page.getByText(/文件回滚无法恢复数据/).waitFor()
  assert.ok(await button(page, '预览生产变更').isDisabled())
  await noOverflow(page)
  await button(page, '取消申请').click()
  await page.goto(url + '/console/delivery?panel=builds')
  await text(page, '暂无构建记录').waitFor()
  await text(page, '试算交付容量').click()
  await button(page, '添加试算产物').click()
  await page.getByRole('checkbox', { name: '构建步骤显式传入作业秘密' }).check()
  assert.equal((await calculate(page)).blocked, true)
  await page.getByText(/作业秘密与导出产物互斥/).waitFor()
  await noOverflow(page)
  await page.goto(url + '/console/delivery?panel=wizard')
  await button(page, '生成交付草稿').click()
  await choose(page, '流程模板', '仅部署历史产物')
  await page.getByText('开始 → 测试机部署 → 结束', { exact: true }).waitFor()
  await button(page, '取消向导').click()
  assert.deepEqual(await api(page, url, 'engine'), [])
  await button(page, '生成交付草稿').click()
  await field(page, '草稿名称').fill('两次构建')
  await page.getByRole('checkbox', { name: '启动时指定仓库锁定版本' }).check()
  await button(page, '预览交付草稿').click()
  await button(page, '仅保存草稿').waitFor()
  await noOverflow(page)
  await button(page, '仅保存草稿').click()
  await text(page, '继续编辑执行图').waitFor()
  await noOverflow(page)
  const [graph] = await api(page, url, 'engine')
  assert.equal(graph.latest, 0)
  await page.reload()
  await button(page, '生成交付草稿').click()
  await choose(page, '草稿保存位置', '追加到 两次构建')
  await button(page, '预览交付草稿').click()
  await page.getByText(/追加到修订 1/).waitFor()
  await button(page, '仅保存草稿').click()
  await text(page, '继续编辑执行图').waitFor()
  const result = await api(page, url, 'engine/detail', { id: graph.id, version: 0 })
  assert.equal(result.revision, 2)
  assert.equal(result.latest, 0)
  assert.equal(result.draft.nodes.length, 6)
  assert.equal(result.draft.nodes[0].parameters[0].kind, 'repository')
  assert.ok(result.draft.nodes.every(n => !n.sources?.length))
  assert.equal((await api(page, url, 'delivery/builds', { id: project.id })).recent.length, 0)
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
      await assign(admin, url, user.id, '登记来源', ['projects.create', 'projects.read', 'delivery.read', 'delivery.sources', 'delivery.checkout', 'delivery.trigger', 'delivery.configure', 'delivery.build', 'delivery.artifacts', 'delivery.deploy', 'delivery.targets', 'delivery.migrate', 'delivery.handover', 'delivery.execute', 'delivery.approve', 'delivery.request', 'delivery.rollback', 'engine.create', 'engine.edit', 'engine.read', 'engine.publish', 'engine.rules', 'engine.run', 'vault.manage', 'vault.use'])
      await assign(admin, url, viewer.id, '读取仓库', ['projects.read', 'delivery.read'])
      await view.goto(url + '/console/delivery')
      await text(view, '请联系管理员分配可读项目，或申请创建项目权限。').waitFor()
      assert.equal(await view.getByRole('link', { name: '前往创建项目' }).count(), 0)
      const project = await newProjectFrom(page, url, 'delivery', '项目交付', '临时交付')
      await button(page, '配置仓库').waitFor()
      await field(page, '查找项目').fill('no-match')
      await button(page, '清空条件').click()
      assert.equal(await field(page, '查找项目').inputValue(), '')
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
      await view.goto(url + '/console/delivery')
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
      await view.getByText(/编号不明确，请重新选择/).waitFor()
      assert.equal(await button(view, '全部仓库').count(), 0)
      await api(view, url, 'delivery/releases', { projectId: project.id, offset: 0 }, 403)
      await api(view, url, 'delivery/repositories/lock', { projectId: project.id, revision: 1 }, 403)
      await wizard(page, url, project)
      await migration(page, url, user.password)
      await page.goto(url + '/console/delivery?panel=hooks')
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
        await text(page, '变更触发').first().waitFor()
        await button(page, '新建绑定').click()
        await choose(page, '目标执行图', '签名入口')
        await choose(page, '匹配规则', 'start · v1 · ' + rule.id)
        await field(page, '签名凭据标识').fill(cred.id)
        await noOverflow(page)
        await button(page, '复核启用').click()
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
        await apply(page, user.password)
        assert.equal((await send()).status, 409)
      }
      if (tag === 'complete') {
        // Keep both payloads under the source limit. Tar metadata pushes
        // the archive over it. The previous successful lock remains usable.
        writeFileSync(join(a.cwd, 'app.txt'), Buffer.alloc(16777216 - 1536))
        a.git('add', 'app.txt')
        a.git('commit', '-qm', 'archive capacity')
        await page.goto(url + '/console/delivery?panel=repos')
        const [failure] = await Promise.all([page.waitForResponse('**/delivery/repositories/lock'), button(page, '锁定提交').click()])
        assert.equal(failure.status(), 422)
        await page.getByText(/源码归档 · 16,778,240 .*超出 1,024 字节。.*拆分交付单元/).waitFor()
        assert.equal((await api(page, url, 'delivery/repositories', { id: project.id })).locks.length, 1)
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
      await text(page, '指定构建').waitFor()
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
        await identifier(page.locator('main'), expected.id).first().waitFor()
        await page.locator('main').getByText(expected.name, { exact: false }).first().waitFor()
      }
      await choose(page, '选择项目', project.name)
      await identifier(page, project.id).first().waitFor()
      if (tag === 'complete') await menu('场景与操作', project)
      await menu('分层配置', project)
      await menu('项目工作台', project)
      await button(page, '返回项目列表').click()
      await button(page, other.name).click()
      await identifier(page, other.id).first().waitFor()
      if (tag === 'complete') await menu('容器与应用迁移', other)
      await menu('项目交付', other)
      await page.goto(url + '/console/delivery?project=' + project.id + '&project=' + other.id)
      await page.getByText(/请重新选择项目/).waitFor()
      assert.equal(await page.getByRole('tab').count(), 0)
      await page.getByRole('link', { name: '项目管理', exact: true }).click()
      await page.getByText(/请重新选择项目/).waitFor()
      await button(page, project.name).click()
      await identifier(page, project.id).first().waitFor()
      await page.goto(url + '/console/delivery?project=missing')
      await page.getByText(/请重新选择项目/).waitFor()
      assert.equal(await page.getByRole('tab').count(), 0)
      await deliveryFlow(page, url, project, other)
      assert.deepEqual(errors, [])
      console.log(tag + ' repository locks, wizard, approval, migration drafts, narrow layout and read-only access passed')
    }, run => run('setup-code'), tag, { gitSources })
  }
} finally {
  rmSync(root, { recursive: true, force: true })
  await browser.close()
}
