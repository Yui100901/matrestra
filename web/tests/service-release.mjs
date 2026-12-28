// Run only through TestReleaseConsole/service_release with an isolated host.
import assert from 'node:assert/strict'
import { launch } from './runtime.mjs'
import { api, button, choose, noOverflow } from './live.mjs'

const { TEST_RELEASE_URL: url, TEST_RELEASE_LOGIN: password, TEST_RELEASE_PROJECT: project,
  TEST_RELEASE_ENV: env, TEST_RELEASE_ACTIVE: active, TEST_RELEASE_BUILD: build, TEST_RELEASE_DEPLOY: deploy } = process.env
assert.ok(url && new URL(url).hostname === '127.0.0.1' && password && project && env && active && build && deploy)
const browser = await launch()
const page = await browser.newPage({ viewport: { width: 1366, height: 900 } })
const errors = []
page.on('pageerror', err => errors.push(err.name))
page.setDefaultTimeout(12000)
const summary = url + '/console/projects?' + new URLSearchParams({ project, tab: 'overview', environment: env })
const link = name => page.getByRole('link', { name, exact: true })
const query = () => new URL(page.url()).searchParams
const inspect = async (id, node) => {
  assert.equal(query().get('attempt'), id)
  assert.equal(query().get('environment'), env)
  assert.equal(query().get('version'), '1')
  assert.ok(query().get('run') && query().get('chain'))
  const steps = page.getByLabel('运行步骤', { exact: true })
  await steps.getByLabel('运行详情 · ' + node, { exact: true }).waitFor()
  assert.equal(await steps.locator('article').count(), 1)
  await noOverflow(page)
}
try {
  await api(page, url, 'login', { space: 'east', handle: 'integrator', password })
  await page.goto(summary)
  await link('定位构建步骤和日志').waitFor()
  await link('定位部署步骤').waitFor()
  const switched = page.waitForResponse(r => r.url().endsWith('/delivery/overview') &&
    r.request().postDataJSON()?.environment && r.request().postDataJSON().environment !== env)
  await choose(page, '当前环境', '空环境')
  const empty = await (await switched).json()
  assert.deepEqual(empty.builds, [])
  assert.deepEqual(empty.deployments, [])
  await link('定位部署步骤').waitFor({ state: 'detached' })
  await choose(page, '当前环境', '测试环境')
  await link('定位构建步骤和日志').click()
  await page.getByText('fixture compiler error', { exact: true }).waitFor()
  await inspect(build, 'compile')
  const mismatch = new URL(page.url())
  mismatch.searchParams.set('attempt', deploy)
  await button(page, '关闭日志').click()
  await page.waitForURL(u => !u.searchParams.has('attempt'))
  await page.goto(mismatch.href)
  await page.getByText('本次运行没有对应的执行尝试，请核对运行和步骤。').waitFor()
  assert.equal(await page.getByText('fixture compiler error').count(), 0)
  await page.goto(summary)
  await link('服务').click()
  await page.getByText('已激活版本 · ' + active.slice(-8), { exact: true }).waitFor()
  await page.getByText('发布时健康检查通过', { exact: true }).waitFor()
  await page.getByText('最近部署尝试', { exact: true }).waitFor()
  await noOverflow(page)
  await link('定位部署步骤').click()
  await page.getByText('部署前基线', { exact: true }).waitFor()
  await inspect(deploy, 'deploy1')
  await button(page, '关闭详情').click()
  await page.waitForURL(u => !u.searchParams.has('attempt'))
  assert.deepEqual(errors, [])
} catch (error) {
  console.error(await page.locator('body').innerText({ timeout: 2000 }).then(s => s.slice(-1100), () => 'page unavailable'))
  throw error
} finally {
  await browser.close()
}
