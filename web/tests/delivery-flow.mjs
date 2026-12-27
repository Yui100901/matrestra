import assert from 'node:assert/strict'
import { button, identifier, noOverflow, text } from './live.mjs'

const heading = (page, name) => page.getByRole('heading', { name, exact: true })
const link = (page, name) => page.getByRole('link', { name, exact: true })
const group = page => page.getByRole('navigation', { name: '项目分区' })
const sections = { repos:'代码来源', artifacts:'产物登记', services:'项目服务', hooks:'变更入口', migrations:'Jenkins 作业迁移' }

async function expectPanel(page, panel, project) {
  await heading(page, sections[panel]).waitFor()
  await identifier(page, project).first().waitFor()
  const query = new URL(page.url()).searchParams
  assert.equal(query.get('panel'), panel)
  assert.equal(query.get('project'), project)
  assert.equal(new URL(page.url()).pathname, '/console/projects')
  await noOverflow(page)
}

export async function deliveryFlow(page, url, project, other) {
  const base = url + '/console/delivery?project=' + project.id
  const groupLink = name => link(group(page), name)
  for (const [width, height] of [[1440, 900], [390, 844], [320, 844]]) {
    await page.setViewportSize({ width, height })
    await page.goto(url + '/console/projects?project=' + project.id)
    await page.getByRole('heading', { name: /^项目执行链 ·/ }).waitFor()
    assert.deepEqual(await group(page).getByRole('link').allTextContents(), ['执行图','服务','产物','仓库','环境变量','项目配置'])
    await noOverflow(page)
    await link(page,'构建产物记录').click()
    await heading(page,'构建产物记录').waitFor()
    assert.equal(await groupLink('执行图').getAttribute('aria-current'),'page')
    await groupLink('服务').press('Enter')
    await expectPanel(page,'services',project.id)
    await groupLink('服务').focus()
    await page.keyboard.press('Tab')
    assert.ok(await groupLink('产物').evaluate(el => el === document.activeElement))
    await page.keyboard.press('Enter')
    await expectPanel(page,'artifacts',project.id)
    assert.equal(await heading(page,'构建产物记录').count(),0)
    assert.equal(await page.getByRole('button',{ name:/新建构建配置|新建部署目标|申请生产|运行部署/ }).count(), 0)
    await groupLink('仓库').press('Enter')
    await expectPanel(page,'repos',project.id)
    await link(page,'变更触发').first().press('Enter')
    await expectPanel(page,'hooks',project.id)
    await page.goBack()
    await expectPanel(page,'repos',project.id)
    await page.goForward()
    await expectPanel(page,'hooks',project.id)
    await groupLink('项目配置').press('Enter')
    await heading(page,'项目环境').waitFor()
    await link(page,'作业迁移').click()
    await expectPanel(page,'migrations',project.id)
  }
  for (const panel of Object.keys(sections)) {
    await page.goto(base + '&panel=' + panel)
    await expectPanel(page,panel,project.id)
    await page.reload()
    await expectPanel(page,panel,project.id)
  }
  await page.goto(base + '&panel=repos')
  await button(page, '配置仓库').click()
  await button(page, '返回项目列表').click()
  await button(page, '继续编辑').click()
  await page.getByRole('dialog').waitFor({ state: 'hidden' })
  assert.equal(new URL(page.url()).searchParams.get('project'), project.id)
  await button(page, '保存仓库').waitFor()
  await groupLink('产物').click()
  await button(page, '继续编辑').click()
  await page.getByRole('dialog').waitFor({ state: 'hidden' })
  await button(page, '返回项目列表').click()
  await button(page, '放弃并离开').click()
  await button(page, other.name).click()
  await groupLink('仓库').click()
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
  for (const suffix of ['panel=repos&panel=builds', 'build=a&deployment=b', 'build=a&panel=deploy',
    'build=first&build=second','release=first&release=second','panel=releases','panel=deploy','panel=builds','panel=wizard']) {
    await page.goto(base + '&' + suffix)
    await text(page, '此项目链接已失效或当前账号未获授权。').waitFor()
    await link(page, '返回执行图').waitFor()
    assert.equal(await button(page,'新建构建配置').count(),0)
  }
  assert.deepEqual(requests, [])
  page.off('request', log)
}
