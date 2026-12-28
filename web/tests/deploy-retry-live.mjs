import assert from 'node:assert/strict'
import { launch } from './runtime.mjs'
import { api, button, noOverflow } from './live.mjs'

const { TEST_RETRY_URL: url, TEST_RETRY_LOGIN: password, TEST_RETRY_PROJECT: project, TEST_RETRY_CHAIN: chain,
  TEST_RETRY_BATCH: batch, TEST_RETRY_OP: operation, TEST_RETRY_FILE: file } = process.env
const browser = await launch()
try {
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
  page.setDefaultTimeout(16000)
  const errors = []
  const writes = []
  page.on('pageerror', e => errors.push(e.name))
  page.on('response', response => {
    const path = new URL(response.url()).pathname
    if (response.status() >= 400 && /^\/api\/v1\/(engine|delivery|projects)\b/.test(path))
      console.warn('request failed', path.replace(/[A-Z2-7]{26}/g, '*'), response.status())
  })
  page.on('request', req => {
    if (/\/engine\/(start|deploy-retry\/apply|deploy-retry\/review)$/.test(req.url())) writes.push(new URL(req.url()).pathname)
  })
  await api(page, url, 'login', { space: 'east', handle: 'integrator', password })
  const original = url + '/console/projects?project=' + project + '&tab=delivery&panel=chains&chain=' + chain + '&run=' + batch + '&version=1'
  await page.goto(original)
  const retry = button(page, '仅重试该机')
  await retry.waitFor()
  assert.equal(await retry.count(), 1)
  const review = page.getByRole('dialog', { name: '核对单机补发' })
  await retry.click()
  await review.waitFor()
  for (const value of ['生产', '应用二号机', 'second', batch, operation, file, '已切换', '健康检查失败']) {
    assert.ok((await review.textContent()).includes(value))
  }
  await noOverflow(page)
  await button(review, '取消').click()
  await review.waitFor({ state: 'hidden' })
  assert.deepEqual(writes, [])
  await retry.click()
  const [result] = await Promise.all([page.waitForResponse('**/deploy-retry/apply'), button(review, '确认执行').click()])
  assert.equal(result.status(), 200)
  const next = await result.json()
  assert.equal(next.parent, batch)
  assert.equal(next.source, 'DEPLOY_RETRY')
  const child = page.getByRole('link', { name: '查看补发运行' })
  await child.waitFor()
  await page.getByText('补发成功', { exact: true }).waitFor()
  assert.equal(await retry.count(), 0)
  await page.reload()
  const nextPage = new URL(await child.getAttribute('href'), url)
  assert.equal(nextPage.searchParams.get('run'), next.id)
  await page.goto(nextPage.href)
  const parent = page.getByRole('link', { name: '查看原发布批次' })
  assert.equal(new URL(await parent.getAttribute('href'), url).searchParams.get('run'), batch)
  await page.getByText('运行结果 · 成功', { exact: true }).waitFor()
  assert.equal(await page.getByRole('article', { name: /^运行详情 · / }).count(), 1)
  assert.equal(await retry.count(), 0)
  assert.deepEqual(writes.map(v => v.split('/').at(-1)), ['review', 'apply'])
  assert.deepEqual(errors, [])
  await noOverflow(page)
  console.log('Desktop single-machine retry, cancel, apply, reload and parent link passed')
} finally {
  await browser.close()
}
