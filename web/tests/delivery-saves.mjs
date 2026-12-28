// Invoked by TestReleaseConsole/definition_saves with an isolated loopback host.
import assert from 'node:assert/strict'
import { launch } from './runtime.mjs'
import { acknowledge, api, box, button, choose, field, identifier, noOverflow, settledDialog, verifyCopy } from './live.mjs'
import { cancelImpact, saveOnce } from './delivery-save.mjs'
import { authenticatorCode } from './totp.mjs'
import { areas } from '../src/features/delivery/job.ts'

const { TEST_DELIVERY_URL: url, TEST_DELIVERY_LOGIN: password, TEST_DELIVERY_PROJECTS: projects,
  TEST_DELIVERY_OLD: old, TEST_DELIVERY_BATCH: batch, TEST_DELIVERY_FRESH: fresh, TEST_DELIVERY_INTERRUPTED: interrupted } = process.env
assert.ok(url && new URL(url).hostname === '127.0.0.1' && password)
const ids = projects.split(',')
const browser = await launch()
const errors = []

async function editProfile(page,project) {
  await page.goto(url + '/console/projects?project=' + project + '&tab=delivery&panel=chains')
  await page.getByRole('button', {name:/新建执行链$/}).click()
  await page.getByRole('group',{ name:'执行链预设' }).getByText('构建并部署',{exact:true}).click()
  await page.getByRole('button',{name:/新建构建配置$/}).click()
  await field(page,'构建配置名').waitFor()
}
async function definitions(page, project, edit) {
  const base = url + '/console/delivery?project=' + project + '&panel='
  const read = name => api(page, url, 'delivery/' + name, { id: project })
  await page.goto(base + 'repos')
  await button(page, '配置仓库').click()
  await button(page, '添加仓库').click()
  await field(page, '仓库1别名').fill('app')
  await field(page, '仓库1目录').fill('src')
  const repo = await saveOnce(page, '保存仓库', 'delivery/repositories/apply', true)
  assert.equal(repo.projectId, project)
  assert.equal(repo.revision, 1)
  await button(page, '配置仓库').waitFor()
  assert.equal((await read('repositories')).locks.length, 0)
  if (edit) {
    await button(page, '配置仓库').click()
    await field(page, '仓库1目录').fill('next')
    await button(page, '保存仓库').click()
    await cancelImpact(page, ['变更前', '变更后', 'src', 'next'])
    assert.equal((await read('repositories')).set.revision, 1)
    await button(page, '保存仓库').click()
    await acknowledge(page, '/delivery/repositories/review')
    assert.equal((await read('repositories')).set.revision, 2)
  }

  await editProfile(page, project)
  await field(page, '构建配置名').fill('本地验证')
  await field(page, '构建脚本').fill('printf first')
  const build = await saveOnce(page, '保存并绑定', 'delivery/builds/apply', true)
  assert.equal(build.revision, 1)
  await page.getByRole('button',{name:/编辑构建配置$/}).waitFor()
  assert.equal((await read('builds')).recent.length, 0)
  if (edit) {
    await page.getByRole('button',{name:/编辑构建配置$/}).click()
    await field(page, '构建脚本').fill('printf second')
    await button(page, '预览配置变更').click()
    await cancelImpact(page, ['原配置','新配置','printf first','printf second'],{name:'确认构建配置变更'})
    assert.equal((await read('builds')).profiles[0].revision, 1)
    await button(page, '预览配置变更').click()
    await acknowledge(page, '/delivery/builds/review', { name:'确认构建配置变更' })
    assert.equal((await read('builds')).profiles[0].revision, 2)
  }

  await page.goto(base + 'services')
  await page.getByRole('button',{name:/登记服务$/}).click()
  await field(page,'服务名称').fill('测试服务')
  await field(page,'服务标识').fill('service')
  await saveOnce(page,'保存服务','delivery/services/apply',true)
  await button(page,'绑定服务器').click()
  await page.getByText('/srv/releases/service',{exact:true}).waitFor()
  const dst = await saveOnce(page,'保存实例','delivery/targets/apply',true)
  assert.equal(dst.stage, 'test')
  await button(page,'修改实例').waitFor()
  await noOverflow(page)
  if(edit) {
    await button(page,'修改实例').click()
    await field(page,'实例名称').fill('测试服务二')
    await button(page,'核对修改').click()
    await cancelImpact(page, ['测试服务二','/srv/releases/service','SSH 账号 ci'])
    assert.equal((await read('targets')).targets[0].revision, 1)
    await button(page,'核对修改').click()
    await acknowledge(page,'/delivery/targets/review')
    assert.equal((await read('targets')).targets[0].revision, 2)
  }

  await page.goto(base + 'hooks')
  await button(page, '新建绑定').click()
  assert.ok(await button(page, '保存并启用').isDisabled())
  await choose(page, '接收哪些 Git 变更', '指定标签前缀')
  assert.ok(await button(page, '保存停用草稿').isDisabled())
  await field(page, '标签前缀').fill('refs/tags/')
  assert.ok(await button(page, '保存停用草稿').isDisabled())
  await field(page, '标签前缀').fill('release/')
  if (edit) await choose(page, '接收哪些 Git 变更', '语义版本标签')
  const draft = await saveOnce(page, '保存停用草稿', 'delivery/hooks/apply', true)
  assert.equal(draft.tagPattern, edit ? 'SEMVER' : 'release/*')
  assert.equal(draft.enabled, false)
  assert.equal(draft.rule.id, '')
  await button(page, '新建绑定').waitFor()
  await button(page, '新建绑定').click()
  await choose(page, '接收哪些 Git 变更', '全部标签')
  await choose(page, '触发方式', '变更轮询')
  const first = page.getByRole('checkbox', { name: '首次轮询也触发执行链' })
  assert.ok(!await first.isChecked())
  await first.check()
  const pollDraft = await saveOnce(page, '保存停用草稿', 'delivery/hooks/apply', true)
  assert.equal(pollDraft.method, 'poll')
  assert.equal(pollDraft.buildOnFirstObservation, true)
  assert.equal(pollDraft.tagPattern, undefined)
  await page.getByText('首次检查即触发，之后仅在提交变化时触发', { exact: true }).waitFor()
  assert.equal(await button(page, '暂停').count(), 0)
  await noOverflow(page)

  await page.goto(base + 'migrations')
  await button(page, '登记作业').click()
  await field(page, '作业名称').fill('inventory-job')
  await field(page, '作业负责人').fill('example team')
  for (const [id, label] of Object.entries(areas)) {
    if (id !== 'credentials') await field(page, label).fill('sample ' + id)
  }
  const job = await saveOnce(page, '保存盘点', 'delivery/migrations/apply', true)
  assert.equal(job.revision, 1)
  await button(page, '查看盘点').waitFor()
  await noOverflow(page)
}

// The server commits but the browser loses the reply. Retry the same form,
// keeping its creation key even after an apparent transport failure.
async function lostBuildReply(page, project) {
  await editProfile(page, project)
  await field(page, '构建配置名').fill('重试验证')
  await field(page, '构建脚本').fill('printf retry')
  const path = '**/api/v1/delivery/builds/apply'
  let first
  await page.route(path, async route => {
    const reply = await route.fetch()
    assert.equal(reply.status(), 200)
    first = route.request().postDataJSON()
    await route.abort('connectionreset')
  }, { times: 1 })
  await button(page, '保存并绑定').click()
  await page.getByText(/连接失败，请检查网络后重试/).waitFor()
  assert.match(first.requestId, /^[0-9a-f-]{36}$/)
  assert.equal(await field(page, '构建脚本').inputValue(), 'printf retry')
  const [retry] = await Promise.all([page.waitForResponse(path), button(page, '保存并绑定').click()])
  assert.equal(retry.status(), 409)
  assert.deepEqual(retry.request().postDataJSON(), first)
  const builds = await api(page, url, 'delivery/builds', { id: project })
  assert.equal(builds.profiles.filter(v => v.name === '重试验证').length, 1)
  assert.equal(builds.recent.length, 0)
}

async function reconcile(page, project) {
  const ref = { id: interrupted, projectId: project }
  const inspect = () => api(page, url, 'delivery/deployments/inspect', ref)
  await page.goto(url + '/console/delivery?project=' + project + '&panel=deploy&deployment=' + interrupted)
  await button(page, '核对目标').click()
  const dialog = await settledDialog(page, { name: '核对部署回执', exact: true })
  await identifier(dialog, interrupted).waitFor()
  await verifyCopy(page, '复制部署编号', interrupted, dialog)
  await cancelImpact(page, ['/srv/releases/interrupted', '将核对摘要', 'ci'], { name: '核对部署回执' })
  assert.equal((await inspect()).status, 'review')
  await button(page, '关闭详情').click()
  await page.getByRole('dialog').waitFor({ state: 'hidden' })
  await page.goto(url + '/console/delivery?project=' + project + '&panel=deploy&deployment=' + interrupted)
  await button(page, '核对目标').click()
  await acknowledge(page, '/delivery/deployments/reconcile-review', {name:'核对部署回执'})
  await page.getByText(/已作废/).first().waitFor()
  const after = await inspect()
  assert.equal(after.status, 'failed')
  assert.equal(after.phase, 'aborted')
  assert.equal(after.reconcile, undefined)
}

async function deployAndPrune(page, project) {
  const base = url + '/console/delivery?project=' + project + '&panel='
  await page.goto(base + 'artifacts&artifact=' + fresh)
  await button(page, '核验原件').click()
  await page.getByText(/原件仍在保留策略范围内/).waitFor()
  assert.equal(await button(page, '清理原件').count(), 0)
  await button(page, '保留策略').click()
  const policy = await settledDialog(page)
  assert.equal(await field(policy, '保留天数').inputValue(), '30')
  await field(policy, '保留成功构建数').fill('5')
  const updated = await saveOnce(page, '保存策略', 'delivery/artifacts/retention/save')
  assert.equal(updated.effective.maxBuilds, 5)
  await policy.waitFor({ state: 'hidden' })
  await page.getByText(/已保存保留策略/).waitFor()
  await page.goto(base + 'artifacts&artifact=' + old)
  await button(page, '固定原件').click()
  await button(page, '取消固定').waitFor()
  await page.goto(base + 'outputs')
  await button(page, '清理预览').click()
  const cleanup = await settledDialog(page)
  await cleanup.getByText('本页可清理 1 项，已保护 2 项').waitFor()
  await cleanup.getByRole('checkbox', { name: '清理原件 ' + batch, exact: true }).check()
  await button(cleanup, '清理所选（1）').click()
  await acknowledge(page, '/delivery/artifacts/cleanup/review', { name: '确认清理所选原件' })
  await page.getByText(/已清理 1 个原件/).waitFor()
  await page.goto(base + 'artifacts&artifact=' + old)
  await button(page, '取消固定').click()
  await page.getByText('取消固定此原件？').waitFor()
  await page.locator('.ant-popconfirm').getByRole('button', { name: '取消固定' }).click()
  await button(page, '固定原件').waitFor()
  await button(page, '核验原件').click()
  await button(page, '清理原件').click()
  await cancelImpact(page, [old, 'SHA-256', '永久删除'])
  const artifacts = () => api(page, url, 'delivery/artifacts', { projectId: project, offset: 0 })
  assert.equal((await artifacts()).items.length, 2)
  await button(page, '清理原件').click()
  await acknowledge(page, '/delivery/artifacts/review')
  await page.waitForURL(u => !u.searchParams.has('artifact'))
  assert.deepEqual((await artifacts()).items.map(v => v.id), [fresh])
  const history = () => api(page, url, 'delivery/deployments', { projectId: project, offset: 0 })
  assert.equal((await history()).items.length,0)
  await page.goto(base + 'services')
  await page.getByRole('link',{ name:'用历史产物建链',exact:true }).click()
  await field(page,'执行链名称').fill('历史版本回放')
  await button(page,'创建并编辑执行链').click()
  await button(page,'发布预检').click()
  await button(page,'确认发布').click()
  const picker = box(page,'选择部署产物 artifact')
  await picker.press('Enter')
  await picker.fill(fresh)
  await page.locator('.ant-select-item-option:visible').filter({hasText:fresh}).first().click()
  await identifier(page,fresh).first().waitFor()
  await noOverflow(page)
  assert.equal((await history()).items.length,0)
  await button(page,'手动启动').click()
  const [started] = await Promise.all([page.waitForResponse('**/engine/start'),button(page,'确认启动').click()])
  assert.equal(started.status(),200)
  const { id } = await started.json()
  await page.getByText('运行结果 · 成功',{exact:true}).waitFor()
  const jobs = (await history()).items
  assert.equal(jobs.length,1)
  assert.equal(jobs[0].status,'success')
  assert.equal(jobs[0].runId,id)
  assert.equal(jobs[0].artifact.id,fresh)
  assert.equal(jobs[0].target.path,'/srv/releases/service')
  console.log('Service to graph to pinned artifact, actual worker execution and deploy record passed')
}

try {
  for (const [i, handle] of ['integrator', 'root'].entries()) {
    const page = await browser.newPage({ viewport: { width: i ? 1366 : 1440, height: 900 } })
    page.setDefaultTimeout(20000)
    page.on('pageerror', err => errors.push(err.name))
    await api(page, url, 'login', { space: 'east', handle, password })
    if (i) await api(page, url, 'me/password/skip', {})
    assert.equal((await api(page, url, 'me')).member.installationRoot, !!i)
    assert.equal((await api(page, url, 'me/authenticator')).enabled, false)
    await definitions(page, ids[2 * i], false)
    const { secret } = await api(page, url, 'me/authenticator/begin', { password })
    await api(page, url, 'me/authenticator/enable', { code: authenticatorCode(secret) })
    assert.equal((await api(page, url, 'me/authenticator')).enabled, true)
    await definitions(page, ids[2 * i + 1], true)
    if (!i) {
      await reconcile(page, ids[4])
      await deployAndPrune(page, ids[1])
    } else await lostBuildReply(page, ids[3])
    await page.close()
  }
  assert.deepEqual(errors, [])
} finally {
  await browser.close()
}
