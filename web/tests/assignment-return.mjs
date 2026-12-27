import assert from 'node:assert/strict'
import { box, button, field, settledDialog, settledMenu } from './live.mjs'
import { holdDirectoryChecks, resumeResponse } from './authorization-checks.mjs'

// An already available blank draft has no directory target to carry over.
// Keep the real button under the pointer or keyboard through a new read.
async function openDuringCheck(page, start, form, delegation, pointer) {
  await start.scrollIntoViewIfNeeded()
  if (pointer) {
    await start.hover()
    await page.mouse.down()
  } else await start.focus()
  await holdDirectoryChecks(page)
  if (pointer) await page.mouse.up()
  else {
    assert.ok(await start.evaluate(el => el === document.activeElement))
    await page.keyboard.press('Enter')
  }

  await form.getByText(/正在核对权限目录/).waitFor()
  const fields = delegation ? ['目标成员', '业务权限点'] : ['成员', '角色']
  for (const name of fields) assert.ok(await field(form, name).isDisabled())
  const preview = button(form, delegation ? '核对委派' : '预览授权')
  assert.ok(await preview.isDisabled())
  const time = field(form, '开始时间')
  await time.fill('2031-01-01T12:00')
  await time.press('Enter')
  await resumeResponse(page)
  await form.getByText(/正在核对权限目录/).waitFor({ state: 'hidden' })
  assert.equal(await time.inputValue(), '2031-01-01T12:00')
  for (const name of fields) assert.ok(await field(form, name).isEnabled())
  assert.ok(await preview.isDisabled())
}

async function withoutAssignmentWrites(page, exercise) {
  const writes = []
  function record(r) {
    if (r.method() === 'POST' && r.url().includes('/api/v1/iam/')) writes.push(new URL(r.url()).pathname)
  }
  page.on('request', record)
  try {
    await exercise()
    assert.deepEqual(writes, [])
  } finally {
    await page.evaluate(() => window.finishInspection?.())
    page.off('request', record)
  }
}

// Search text belongs to the user. Candidates belong to a particular
// directory version. Replay overlapping reads before the real selection.
export async function checkAssignmentSearch(page, name, value, action) {
  const input = box(page, name)
  await input.scrollIntoViewIfNeeded()
  await input.press('Enter')
  await input.fill(value)
  const menu = await settledMenu(page, input, name)
  const result = menu.locator('.ant-select-item-option:visible').getByText(value, { exact: true })
  await result.waitFor()
  function active() {
    return input.evaluate(el => document.activeElement === el && el.getAttribute('aria-expanded') === 'true')
  }
  await withoutAssignmentWrites(page, async () => {
    await holdDirectoryChecks(page)
    const pending = page.locator('.ant-select-dropdown:visible').filter({ hasText: '正在核对权限目录' })
    await pending.waitFor()
    assert.equal(await pending.locator('.ant-select-item-option, [role=option]').count(), 0)
    assert.ok(await active())
    await page.keyboard.press('Enter')
    assert.ok(await active())
    assert.ok(await button(page, action).isDisabled())
    await resumeResponse(page, 1)
    await result.waitFor()
    await resumeResponse(page)
    assert.ok(await active())
    assert.equal(await input.inputValue(), value)
  })
}

// A link or a selected resource carries directory identities. Always wait
// for their new revisions, even if the action was focused before the read.
export async function checkBoundAssignment(page, title) {
  const url = page.url()
  const start = button(page, title)
  const enabled = page.getByRole('button', { name: title, exact: true, disabled: false })
  await enabled.focus()
  await holdDirectoryChecks(page)
  try {
    assert.ok(await start.isDisabled())
    await page.keyboard.press('Enter')
    await start.click({ force: true })
    assert.equal(await page.getByRole('region', { name: title, exact: true }).count(), 0)
  } finally {
    await resumeResponse(page)
  }
  await enabled.waitFor()
  assert.equal(page.url(), url)
}

// Returning to a masked list still waits for the current read before
// enabling its trigger or restoring focus.
export async function checkAssignmentReturn(page, title) {
  const start = page.getByRole('button', { name: title, exact: true, disabled: false })
  const form = page.getByRole('region', { name: title, exact: true })
  const account = button(page, '账号菜单')
  await withoutAssignmentWrites(page, async () => {
    for (const move of [false, true]) {
      await openDuringCheck(page, start, form, title === '分配委派上限', move)
      await button(form, '取消分配').press('Enter')
      const dialog = await settledDialog(page, { name: '离开前处理未保存的修改' })
      // Return to the list before letting the newer checks complete.
      await holdDirectoryChecks(page)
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
  })
}
