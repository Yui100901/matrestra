// Invoked by TestReleaseConsole with an isolated loopback host.
import assert from 'node:assert/strict'
import { launch } from './runtime.mjs'
import { deploymentBookmarks, restrictedBookmarks } from './delivery-bookmarks.mjs'
import { cancelImpact, saveOnce } from './delivery-save.mjs'
import { api, apply, box, button, field, identifier, noOverflow, settledDialog, text, verifyCopy } from './live.mjs'

const { TEST_RELEASE_URL: url, TEST_RELEASE_LOGIN: password } = process.env
assert.ok(url && new URL(url).hostname === '127.0.0.1' && password)
const browser = await launch()
const errors = []
function projectPanel(page, project, panel) {
  const current = new URL(page.url())
  assert.equal(current.pathname, '/console/projects')
  assert.equal(current.searchParams.get('project'), project)
  assert.equal(current.searchParams.get('tab'), 'delivery')
  assert.equal(current.searchParams.get('panel'), panel)
  return current
}
async function session(handle, width) {
  const context = await browser.newContext({ viewport: { width, height: 880 } })
  const page = await context.newPage()
  page.setDefaultTimeout(15000)
  page.on('pageerror', err => errors.push(err.name))
  await api(page, url, 'login', { space: 'east', handle, password })
  return page
}
function taskRequests(page) {
  const reads = []
  page.on('request', r => {
    const path = new URL(r.url()).pathname
    if (/^\/api\/v1\/.*\/(tasks|reviews)$/.test(path)) reads.push(path)
  })
  return reads
}
async function first(page, name) {
  const input = box(page, name)
  await input.press('Enter')
  // The previous popup can still be animating while the next one opens.
  // Follow the current combobox's own list, including its closing transition.
  const list = await input.getAttribute('aria-controls')
  assert.ok(list)
  const dropdown = page.locator('.ant-select-dropdown').filter({
    has: page.locator('[id=' + JSON.stringify(list) + ']'),
  })
  await dropdown.locator('.ant-select-item-option').first().waitFor()
  await input.press('Enter')
  await input.press('Escape')
  await dropdown.waitFor({ state: 'hidden' })
}

try {
  const applicant = await session('integrator', 320)
  const reviewer = await session('releaseonly', 1366)
  await applicant.goto(url + '/console/projects?tab=delivery&panel=releases')
  await button(applicant, 'demo').click()
  await button(applicant, '新建发布申请').waitFor()
  const project = new URL(applicant.url()).searchParams.get('project')
  assert.ok(project)
  const home = projectPanel(applicant, project, 'releases').href
  const deploy = url + '/console/projects?' + new URLSearchParams({ project, tab: 'delivery', panel: 'deploy' })
  await button(applicant, '新建发布申请').click()
  await first(applicant, '选择历史产物')
  await first(applicant, '选择生产目标')
  await field(applicant, '申请理由').fill('隔离目标首次发布')
  await field(applicant, '风险与处置').fill('逐台检查，异常暂停')
  await button(applicant, '预览生产变更').click()
  await button(applicant, '提交申请').waitFor()
  await noOverflow(applicant)
  const sent = await saveOnce(applicant, '提交申请', 'delivery/releases/apply', true)
  assert.equal(sent.state, 'pending')
  assert.equal(sent.jobId, '')
  await button(applicant, '撤回申请').click()
  await cancelImpact(applicant, [sent.id, sent.artifactId, '本次申请终止'])
  await text(applicant, '待独立审批').waitFor()
  assert.equal(await button(applicant, '批准').count(), 0)
  const reads = taskRequests(reviewer)
  await reviewer.goto(home)
  await button(reviewer, '查看变更').click()
  await field(reviewer, '审批意见').waitFor()
  const reviewLink = reviewer.getByRole('link', { name: '前往审批' })
  await reviewer.route('**/api/v1/delivery/reviews', route => route.abort(), { times: 1 })
  await reviewer.goto(url + '/console/home')
  const metric = reviewer.getByRole('region', { name: '待我审批', exact: true })
  await metric.getByRole('alert').waitFor()
  assert.equal(await text(metric, '0').count(), 0)
  await metric.getByRole('link', { name: '查看待我审批' }).waitFor()
  await button(metric, '刷新待我审批').click()
  await text(metric, '1').waitFor()
  await metric.getByRole('link', { name: '查看待我审批' }).click()
  await reviewLink.waitFor()
  await reviewLink.click()
  await field(reviewer, '审批意见').waitFor()
  const direct = projectPanel(reviewer, project, 'releases')
  assert.equal(direct.searchParams.get('release'), sent.id)
  await restrictedBookmarks(reviewer, await session('buildonly', 320), url, direct)
  await button(reviewer, '返回任务中心').click()
  await reviewLink.waitFor()
  const nav = reviewer.getByRole('navigation', { name: '功能导航' })
  await nav.getByRole('link', { name: '工作台', exact: true }).click()
  await nav.getByRole('link', { name: '任务中心', exact: true }).click()
  await reviewLink.waitFor()
  await nav.getByRole('link', { name: '工作台', exact: true }).click()
  const search = field(nav, '查找菜单')
  await search.fill('待我审批')
  await search.press('Enter')
  await reviewLink.waitFor()
  await reviewer.setViewportSize({ width: 320, height: 880 })
  await noOverflow(reviewer)
  assert.deepEqual([...new Set(reads)], ['/api/v1/delivery/reviews'])
  await reviewLink.click()
  await field(reviewer, '审批意见').waitFor()
  assert.ok(await button(reviewer, '批准').isDisabled())
  await field(reviewer, '审批意见').fill('已核对原件和目标')
  await button(reviewer, '驳回').click()
  await cancelImpact(reviewer, [sent.id, '已核对原件和目标', '不能继续执行'])
  await button(reviewer, '批准').click()
  await apply(reviewer, password)
  await text(reviewer, '待本人执行').waitFor()
  assert.equal(await button(reviewer, '执行已批准变更').count(), 0)
  await noOverflow(reviewer)
  await button(reviewer, '返回任务中心').click()
  await text(reviewer, '当前没有待你处理的审批。').waitFor()
  await button(applicant, '刷新状态').click()
  await button(applicant, '执行已批准变更').click()
  await apply(applicant, password)
  await text(applicant, '检查通过').waitFor()
  await noOverflow(applicant)
  await button(applicant, '用此原件申请回滚').click()
  await text(applicant, '只使用该次发布已验证的原件').waitFor()
  assert.equal(await box(applicant, '选择历史产物').count(), 0)
  await noOverflow(applicant)
  const records = await session('integrator', 390)
  await records.goto(deploy)
  await records.getByRole('link', { name: '查看详情', exact: true }).first().click()
  await text(records, '部署前基线').waitFor()
  await text(records, '部署后基线').waitFor()
  await noOverflow(records)
  const deep = projectPanel(records, project, 'deploy')
  assert.ok(deep.searchParams.get('deployment'))
  const ref = { projectId: deep.searchParams.get('project'), id: deep.searchParams.get('deployment') }
  const detail = await api(records, url, 'delivery/deployments/inspect', ref)
  // The IDs can be visible while the zoom animation still moves the copy buttons.
  const panel = await settledDialog(records, { name: '部署详情', exact: true })
  for (const [label, value] of [['复制部署编号', detail.id], ['复制作业编号', detail.jobId], ['复制生产申请编号', detail.releaseId]]) {
    assert.ok(value)
    await identifier(panel, value).waitFor()
    await verifyCopy(records, label, value, panel)
  }
  const summary = await panel.innerText()
  for (const value of [detail.target.fingerprint, '策略 ' + detail.target.policyRevision, detail.after.digest]) {
    assert.ok(value && summary.includes(value), 'missing release or verification evidence')
  }
  await deploymentBookmarks(records, url, deep, detail)
  const reader = await session('deliveryreader', 320)
  const readerCalls = taskRequests(reader)
  await reader.goto(url + '/console/home')
  await reader.getByRole('heading', { name: '工作台', exact: true }).waitFor()
  assert.equal(await reader.getByRole('region', { name: '待我审批', exact: true }).count(), 0)
  assert.equal(await reader.getByRole('link', { name: '任务中心', exact: true }).count(), 0)
  await reader.goto(url + '/console/tasks?view=reviews')
  await text(reader, '没有访问权限').waitFor()
  assert.equal(await reader.getByRole('link', { name: '前往审批' }).count(), 0)
  assert.deepEqual(readerCalls, [])
  await reader.goto(deep.toString())
  await text(reader, '没有访问权限').waitFor()
  assert.equal((await reader.content()).includes(detail.target.fingerprint), false)
  assert.equal(await text(reader, '部署后基线').count(), 0)
  await api(reader, url, 'delivery/deployments/inspect', ref, 403)
  await noOverflow(reader)
  await records.reload()
  await text(records, '部署后基线').waitFor()
  await button(records, '关闭详情').click()
  assert.ok(!new URL(records.url()).searchParams.has('deployment'))
  const unavailable = '无法查看该部署，请核对项目、部署编号及当前权限。'
  const missing = new URL(deep)
  missing.searchParams.set('deployment', 'missing')
  await records.goto(missing.href)
  await text(records, unavailable).waitFor()
  assert.equal(await text(records, '部署后基线').count(), 0)

  const history = '**/api/v1/delivery/deployments'
  const inspect = history + '/inspect'
  const number = field(records, '按部署编号查询详情')
  const lookup = button(records, '查询详情')
  async function close() {
    await button(records, '关闭详情').click()
    await panel.waitFor({ state: 'hidden' })
    assert.ok(!new URL(records.url()).searchParams.has('deployment'))
  }
  // The project stays pinned when history fails. Looking up a deployment
  // directly must still open the same authorized detail as a normal row link.
  await records.setViewportSize({ width: 320, height: 880 })
  await records.route(history, route => route.abort('connectionreset'), { times: 1 })
  await records.goto(deploy)
  await text(records, '连接失败，请检查网络后重试').waitFor()
  projectPanel(records, project, 'deploy')
  assert.ok(await lookup.isDisabled())
  await number.fill('  ' + ref.id + '  ')
  await number.press('Enter')
  await text(panel, '部署前基线').waitFor()
  await text(panel, '部署后基线').waitFor()
  assert.equal(projectPanel(records, project, 'deploy').searchParams.get('deployment'), ref.id)
  await noOverflow(records)
  await close()
  // Only vary the list. Inspection still goes to the real host, including
  // when its target is outside the current page or the list is empty.
  for (const more of [false, true]) {
    await records.route(history, route => route.fulfill({ json: {
      items: more ? [{ ...detail, id: 'another-deployment' }] : [], more,
    } }), { times: 1 })
    await button(records, '刷新部署').click()
    if (more) await button(records, '下一页').waitFor()
    else await text(records, '暂无部署记录').waitFor()
    assert.equal(await identifier(records, ref.id).count(), 0)
    await number.fill(ref.id)
    await lookup.click()
    await identifier(panel, ref.id).waitFor()
    assert.equal(projectPanel(records, project, 'deploy').searchParams.get('deployment'), ref.id)
    await close()
    await noOverflow(records)
  }
  const requests = []
  records.on('request', request => {
    if (new URL(request.url()).pathname.endsWith('/deployments/inspect')) requests.push(request.postDataJSON())
  })
  for (const invalid of ['bad/number', 'x'.repeat(129)]) {
    await number.fill(invalid)
    await lookup.click()
    await text(panel, unavailable).waitFor()
    assert.ok(!new URL(records.url()).searchParams.has('deployment'))
    await close()
  }
  assert.deepEqual(requests, [])
  // Hold a valid response across a project change and a denied lookup of the
  // same ID in the other project. Neither its form nor evidence may carry over.
  const release = Promise.withResolvers()
  await records.route(inspect, async route => {
    const response = await route.fetch()
    await release.promise
    await route.fulfill({ response })
  }, { times: 1 })
  try {
    const pending = records.waitForRequest(inspect)
    await number.fill(ref.id)
    await lookup.click()
    await pending
    await close()
    await button(records, '返回项目列表').click()
    await button(records, '对照项目').click()
    await records.getByRole('navigation', { name: '项目分区' }).getByRole('link', { name: '产物与部署' }).click()
    await records.getByRole('tab', { name: '跨机部署' }).click()
    await text(records, '暂无部署记录').waitFor()
    assert.equal(await number.inputValue(), '')
    assert.ok(await lookup.isDisabled())
    const other = new URL(records.url()).searchParams
    assert.ok(other.get('project') && other.get('project') !== ref.projectId && !other.has('deployment'))
    await number.fill(ref.id)
    await lookup.click()
    await text(panel, unavailable).waitFor()
    assert.deepEqual(requests, [ref, { projectId: other.get('project'), id: ref.id }])
    const late = records.waitForResponse(inspect)
    release.resolve()
    assert.equal((await late).status(), 200)
    await records.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
    await text(panel, unavailable).waitFor()
    assert.equal(await text(records, '部署后基线').count(), 0)
    assert.equal((await records.content()).includes(detail.target.fingerprint), false)
    await noOverflow(records)
  } finally { release.resolve() }
  assert.deepEqual(errors, [])
} finally { await browser.close() }
