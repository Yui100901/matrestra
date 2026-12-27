import assert from 'node:assert/strict'
import { button, choose, identifier, noOverflow, text } from './live.mjs'

const heading = (page, name) => page.getByRole('heading', { name, exact: true })
const link = (page, name) => page.getByRole('link', { name, exact: true })
const group = page => page.getByRole('navigation', { name: '交付任务' })
const actions = page => page.getByRole('group', { name: '项目操作' })
const tab = (page, name) => page.getByRole('tab', { name, exact: true })
const old = {
  repos: ['代码来源', '项目仓库'], builds: ['Shell 构建', '构建配置'], hooks: ['变更入口', '变更触发'],
  artifacts: ['历史产物', '产物台账'], deploy: ['部署记录', '跨机部署'],
  releases: ['生产发布与回滚'], wizard: ['项目向导'], migrations: ['Jenkins 作业迁移'],
}

async function expectPanel(page, panel, project) {
  const [title, inner] = old[panel]
  await heading(page, title).waitFor()
  await identifier(page, project).first().waitFor()
  const query = new URL(page.url()).searchParams
  assert.equal(query.get('panel'), panel)
  assert.equal(query.get('project'), project)
  if (inner) assert.equal(await tab(page, inner).getAttribute('aria-selected'), 'true')
  else assert.equal(await page.getByRole('tab').count(), 0)
  await noOverflow(page)
}

export async function deliveryFlow(page, url, project, other) {
  const base = url + '/console/delivery?project=' + project.id
  for (const [width, height] of [[1440, 900], [390, 844], [320, 844]]) {
    await page.setViewportSize({ width, height })
    await page.goto(url + '/console/projects?project=' + project.id)
    await heading(page, '交付概览').waitFor()
    await heading(page, '资源引用').waitFor()
    for (const name of ['近期构建', '近期部署', '生产审批']) await heading(page, name).waitFor()
    await noOverflow(page)
    await link(page, '进入项目交付').press('Enter')
    await heading(page, '代码来源').waitFor()
    assert.deepEqual(await group(page).getByRole('link').allTextContents(),
      ['项目执行链', '项目服务', '项目服务器', '代码与构建', '产物与部署', '生产审批'])
    assert.equal(await actions(page).getByRole('link').count(), 2)
    assert.equal(await page.getByRole('tab').count(), 3)
    const code = link(group(page), '代码与构建')
    const artifacts = link(group(page), '产物与部署')
    await code.focus()
    await page.keyboard.press('Tab')
    assert.ok(await artifacts.evaluate(el => el === document.activeElement))
    await page.keyboard.press('Enter')
    await expectPanel(page, 'artifacts', project.id)
    assert.equal(await page.getByRole('tab').count(), 2)
    await tab(page, '产物台账').press('ArrowRight')
    await page.keyboard.press('Enter')
    await expectPanel(page, 'deploy', project.id)
    await link(group(page), '生产审批').press('Enter')
    await expectPanel(page, 'releases', project.id)
    await link(actions(page), '项目向导').press('Enter')
    await expectPanel(page, 'wizard', project.id)
    await link(actions(page), '作业迁移').press('Enter')
    await expectPanel(page, 'migrations', project.id)
    await code.press('Enter')
    await expectPanel(page, 'repos', project.id)
    await tab(page, '项目仓库').press('ArrowRight')
    await page.keyboard.press('Enter')
    await expectPanel(page, 'builds', project.id)
    await tab(page, '构建配置').press('ArrowRight')
    await page.keyboard.press('Enter')
    await expectPanel(page, 'hooks', project.id)
    await page.goBack()
    await expectPanel(page, 'builds', project.id)
    await page.goForward()
    await expectPanel(page, 'hooks', project.id)
  }
  for (const panel of Object.keys(old)) {
    await page.goto(base + '&panel=' + panel)
    await expectPanel(page, panel, project.id)
    await page.reload()
    await expectPanel(page, panel, project.id)
  }
  await page.goto(base + '&panel=repos')
  await button(page, '配置仓库').click()
  await choose(page, '选择项目', other.name)
  await button(page, '继续编辑').click()
  await page.getByRole('dialog').waitFor({ state: 'hidden' })
  assert.equal(new URL(page.url()).searchParams.get('project'), project.id)
  await button(page, '保存仓库').waitFor()
  await link(group(page), '产物与部署').click()
  await button(page, '继续编辑').click()
  await page.getByRole('dialog').waitFor({ state: 'hidden' })
  await choose(page, '选择项目', other.name)
  await button(page, '放弃并离开').click()
  await button(page, '配置仓库').waitFor()
  await expectPanel(page, 'repos', other.id)
  assert.equal(await button(page, '保存仓库').count(), 0)

  const requests = []
  const log = r => {
    if (/\/delivery\/(builds\/detail|deployments\/inspect|releases\/detail)$/.test(r.url())) requests.push(r.url())
  }
  page.on('request', log)
  for (const param of ['build', 'deployment', 'release']) {
    await page.goto(url + '/console/delivery?' + param + '=orphan')
    await page.getByText(/请重新选择项目/).waitFor()
    assert.equal(await group(page).count(), 0)
  }
  for (const suffix of ['panel=repos&panel=builds', 'build=a&deployment=b', 'build=a&panel=deploy']) {
    await page.goto(base + '&' + suffix)
    await text(page, '交付链接不明确，请重新选择任务。').waitFor()
  }
  await page.goto(base + '&build=first&build=second')
  await text(page, '请通过有权查看的项目和构建编号打开详情。').waitFor()
  await page.goto(base + '&release=first&release=second')
  await text(page, '请通过有权查看的项目和申请编号打开详情。').waitFor()
  assert.deepEqual(requests, [])
  page.off('request', log)
}
