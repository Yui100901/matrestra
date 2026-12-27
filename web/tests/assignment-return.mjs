import assert from 'node:assert/strict'
import { button, field, settledDialog } from './live.mjs'
import { pauseResponse, recheck, resumeResponse } from './authorization-checks.mjs'

// Discard while a real directory read is pending. Grant records hide the
// trigger during the read, whereas delegation keeps it disabled.
export async function checkAssignmentReturn(page, title) {
  const start = page.getByRole('button', { name: title, exact: true, disabled: false })
  const form = page.getByRole('region', { name: title, exact: true })
  const account = button(page, '账号菜单')
  const writes = []
  function record(r) {
    if (r.method() === 'POST' && r.url().includes('/api/v1/iam/')) writes.push(new URL(r.url()).pathname)
  }
  page.on('request', record)
  try {
    for (const move of [false, true]) {
      await start.press('Enter')
      await field(form, '开始时间').fill('2031-01-01T12:00')
      await button(form, '取消分配').press('Enter')
      const dialog = await settledDialog(page, { name: '离开前处理未保存的修改' })
      // A change notification can overlap a ready event. Hold every reply
      // through the return, then let the newest check complete first.
      await pauseResponse(page, '/iam/authorization', { all: true })
      await recheck(page)
      await page.waitForFunction(() => window.finishInspection?.count >= 1)
      await recheck(page)
      await page.waitForFunction(() => window.finishInspection?.count >= 2)
      await button(dialog, '放弃分配').press('Enter')
      await form.waitFor({ state: 'hidden' })
      // Keep the response pending beyond the former one-frame focus attempt.
      await page.evaluate(() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))))
      assert.equal(await start.count(), 0)
      if (move) await account.focus()
      await resumeResponse(page, 1)
      await start.waitFor()
      const focused = move ? account : start
      assert.ok(await focused.evaluate(el => el === document.activeElement))
      await resumeResponse(page)
      assert.equal(await start.count(), 1)
      assert.ok(await focused.evaluate(el => el === document.activeElement))
    }
    assert.deepEqual(writes, [])
  } finally {
    await page.evaluate(() => window.finishInspection?.())
    page.off('request', record)
  }
}
