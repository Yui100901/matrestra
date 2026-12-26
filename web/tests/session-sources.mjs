import assert from 'node:assert/strict'
import { api, button, noOverflow, settledDialog, text } from './live.mjs'

export async function sessionSources(browser, page, url, password) {
  const signIn = async userAgent => {
    const other = await browser.newPage({ userAgent })
    await api(other, url, 'login', { space: 'east', handle: 'owner', password })
    const current = (await api(other, url, 'me/sessions')).find(s => s.current)
    assert.equal(current.marker.length, 8)
    return { ...current, page: other }
  }
  const android = 'Mozilla/5.0 (Linux; Android 14; private-device) Chrome/123.0 Mobile Safari/537.36'
  const first = await signIn(android)
  const second = await signIn(android)
  const phone = await signIn('Mozilla/5.0 (iPhone; CPU iPhone OS 17) Version/17.0 Mobile/15 Safari/604.1')
  const unknown = await signIn('private-device 192.0.2.10')
  const row = s => page.getByRole('group', { name: '会话 ' + s.marker, exact: true })
  const source = s => [s.system, s.browser].filter(Boolean).join(' · ') || '未记录设备信息'
  const open = async s => {
    await button(row(s), '撤销').click()
    const review = await settledDialog(page, { name: '撤销登录会话' })
    await text(review, s.marker).waitFor()
    await text(review, '其他会话 · ' + source(s)).waitFor()
    assert.match(await review.innerText(), /\d+:\d{2}:\d{2} 登录/)
    return review
  }
  const sessions = await api(page, url, 'me/sessions')
  assert.equal(new Set(sessions.map(s => s.marker)).size, 5)
  assert.doesNotMatch(JSON.stringify(sessions), /Mozilla|private-device|192\.0\.2\.10|Chrome\/123/)
  assert.equal(source(first), 'Android · Chrome')
  assert.equal(source(phone), 'iOS · Safari')
  assert.equal(source(unknown), '未记录设备信息')
  await page.reload()
  await text(page, '当前会话').waitFor()
  for (const s of [first, second, phone, unknown]) await text(row(s), '其他会话 · ' + source(s)).waitFor()
  await noOverflow(page)
  await button(await open(first), '取消').click()
  await api(first.page, url, 'me')
  await page.route('**/me/sessions', async route => {
    const response = await route.fetch()
    await route.fulfill({ response, json: (await response.json()).reverse() })
  }, { times: 1 })
  const review = await open(second)
  const request = page.waitForRequest('**/me/sessions/revoke')
  await button(review, '确认撤销').click()
  assert.deepEqual((await request).postDataJSON(), { id: second.id })
  await row(second).waitFor({ state: 'hidden' })
  await api(second.page, url, 'me', undefined, 401)
  for (const tab of [first.page, phone.page, page]) await api(tab, url, 'me')
  // The target exits while the review refresh is pending.
  await page.route('**/me/sessions', async route => {
    await api(phone.page, url, 'logout', {})
    await route.continue()
  }, { times: 1 })
  const expired = await open(phone)
  await expired.getByText(/所选会话已失效/).waitFor()
  assert.ok(await button(expired, '确认撤销').isDisabled())
  await button(expired, '取消').click()
  await noOverflow(page)
  await Promise.all([first, second, phone, unknown].map(s => s.page.close()))
  console.log('Session sources, stable markers, cancellation, reorder, exact revocation and concurrent logout passed')
}
