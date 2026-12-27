import assert from 'node:assert/strict'
import { button, field } from './live.mjs'
import { holdDirectoryChecks, resumeResponse } from './authorization-checks.mjs'

// Transfer focus as soon as the form appears, before its first paint.
// An outstanding initial focus must not take Enter away from the new target.
export async function checkDefinitionFocus(page) {
  const requests = []
  function record(r) {
    if (r.method() === 'POST' && r.url().includes('/api/v1/iam/')) requests.push(new URL(r.url()).pathname)
  }
  page.on('request', record)
  try {
    for (const mode of ['复制', '编辑']) {
      await page.evaluate(() => {
        delete window.roleFocus
        const observer = new MutationObserver(() => {
          const input = document.querySelector('input[aria-label="角色名称"]')
          if (!input) return
          const next = [...document.querySelectorAll('button')].find(b => b.textContent.trim() === '取消编辑')
          if (!next) return
          observer.disconnect()
          const entered = document.activeElement === input
          next.focus()
          requestAnimationFrame(() => requestAnimationFrame(() => {
            window.roleFocus = { entered, retained: next === document.activeElement }
          }))
        })
        observer.observe(document.body, { childList: true, subtree: true })
      })
      await button(page, mode).click()
      await page.waitForFunction(() => window.roleFocus)
      assert.deepEqual(await page.evaluate(() => window.roleFocus), { entered: true, retained: true }, mode)
      await page.keyboard.press('Enter')
      const name = field(page, '角色名称')
      await name.waitFor({ state: 'hidden' })
      assert.ok(await button(page, mode).evaluate(el => el === document.activeElement))
    }
    await button(page, '复制').click()
    const name = field(page, '角色名称')
    await name.fill('复核中的草稿')
    const save = page.getByRole('button', { name: '保存角色', exact: true, disabled: false })
    await save.waitFor()
    await holdDirectoryChecks(page)
    assert.ok(await button(page, '保存角色').isDisabled())
    await name.press('Enter')
    await resumeResponse(page, 1)
    await save.waitFor()
    await resumeResponse(page)
    assert.equal(await name.inputValue(), '复核中的草稿')
    assert.ok(await save.isEnabled())
    await button(page, '取消编辑').click()
    await name.waitFor({ state: 'hidden' })
    assert.deepEqual(requests, [])
  } finally {
    await page.evaluate(() => window.finishInspection?.())
    page.off('request', record)
  }
}
