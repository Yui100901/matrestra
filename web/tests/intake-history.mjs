import assert from 'node:assert/strict'
import { button, field } from './live.mjs'

// Take the first opportunity to traverse the real history after the
// confirmation closes, before a slow device might get another render.
export async function discardAndReturn(page, url, restored) {
  const visit = () => page.evaluate(() => history.state.visit)
  const nodes = await visit()
  const probe = await button(page, '打开导航').evaluateHandle(opener => {
    const result = { refocused: false }
    opener.addEventListener('focus', () => { result.refocused = true }, { once: true })
    const push = history.pushState
    history.pushState = function (...args) {
      history.pushState = push
      push.apply(this, args)
      queueMicrotask(() => {
        result.home = history.state.visit
        result.path = location.pathname
        result.current = document.querySelector('aside a[aria-current="page"]')?.getAttribute('href')
        history.back()
      })
    }
    return result
  })
  await button(page, '放弃并离开').click()
  await page.waitForFunction(result => result.path, probe)
  const { home, path, current } = await probe.jsonValue()
  assert.equal(path, '/console/home')
  assert.equal(current, path, 'the destination must be current before Back can run')
  assert.ok(nodes && home && nodes !== home)
  await page.getByRole('dialog').first().waitFor({ state: 'hidden' })
  await restored()
  assert.equal((await probe.jsonValue()).refocused, false, 'closing the drawer must not steal focus')
  await probe.dispose()
  assert.equal(page.url(), url + '/console/nodes')
  assert.equal(await visit(), nodes)
  await page.goForward()
  await page.getByRole('heading', { name: '工作台', exact: true }).waitFor()
  assert.equal(await visit(), home)

  // A fresh interaction while the list loads must beat any saved focus.
  const release = Promise.withResolvers()
  await page.route('**/api/v1/nodes', async route => {
    await release.promise
    await route.continue()
  }, { times: 1 })
  const search = field(page, '搜索节点')
  try {
    await Promise.all([page.waitForRequest('**/api/v1/nodes'), page.goBack()])
    await search.fill('备机14')
  } finally {
    release.resolve()
  }
  await page.locator('[data-list-row]').getByText('备机14', { exact: true }).waitFor()
  assert.equal(await visit(), nodes)
  assert.equal(await search.inputValue(), '备机14')
  assert.ok(await search.evaluate(el => document.activeElement === el))
}
