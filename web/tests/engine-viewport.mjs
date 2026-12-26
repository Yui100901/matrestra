import assert from 'node:assert/strict'
import { button, noOverflow, settledDialog } from './live.mjs'

const paint = p => p.evaluate(() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))))

async function centered(page) {
  const surface = page.getByRole('region', { name: '执行图画布' })
  await button(surface, '节点 end').waitFor()
  await paint(page)
  const size = await surface.evaluate(root => {
    const area = root.getBoundingClientRect()
    const boxes = [...root.querySelectorAll('button[data-kind]')].map(n => n.getBoundingClientRect())
    return {
      count: boxes.length,
      left: Math.min(...boxes.map(n => n.left)) - area.left,
      right: area.right - Math.max(...boxes.map(n => n.right)),
      top: Math.min(...boxes.map(n => n.top)) - area.top,
      bottom: area.bottom - Math.max(...boxes.map(n => n.bottom)),
    }
  })
  assert.equal(size.count, 3)
  assert.ok(Math.min(size.left, size.right, size.top) > 0 && size.bottom > 60 &&
    Math.abs(size.left - size.right) < 2 && Math.abs(size.top - size.bottom) < 110, JSON.stringify(size))
}

export async function fixedActions(page, action) {
  const panel = await settledDialog(page)
  const body = panel.locator('.ant-modal-body')
  const gap = await panel.evaluate(el => {
    const title = document.createRange()
    title.selectNodeContents(el.querySelector('.ant-modal-title'))
    const close = el.querySelector('.ant-modal-close').getBoundingClientRect()
    return close.left - Math.max(...[...title.getClientRects()].map(rect => rect.right))
  })
  assert.ok(gap >= 4, 'keep the title clear of the close button: ' + gap)
  for (const end of [true, false]) {
    await body.evaluate((v, end) => { v.scrollTop = end ? v.scrollHeight : 0 }, end)
    for (const control of [panel.locator('.ant-modal-title'), panel.locator('.ant-modal-close'), button(panel, action)]) {
      const rect = await control.boundingBox()
      assert.ok(rect.y >= 0 && rect.y + rect.height <= page.viewportSize().height, JSON.stringify(rect))
    }
  }
  await noOverflow(page)
}

// Use a saved graph with actual run history. Fitting by hand before the
// assertions would mask a second translation after a dialog or resize.
export async function graphViewport(page) {
  const prior = page.viewportSize()
  const desktop = { width: 1440, height: 900 }
  const phone = { width: 390, height: 844 }
  await page.setViewportSize(desktop)
  await page.reload()
  await centered(page)
  await button(page, '运行与规则').click()
  await button(page, '运行详情').first().waitFor()
  await fixedActions(page, '关闭面板')
  await button(page, '关闭面板').click()
  await page.getByRole('dialog').waitFor({ state: 'hidden' })
  await centered(page)
  await page.setViewportSize(phone)
  await centered(page)
  await page.reload()
  await centered(page)
  await button(page, '更多工具').click()
  await page.getByRole('menuitem', { name: '运行与规则', exact: true }).click()
  await button(page, '运行详情').first().waitFor()
  await fixedActions(page, '关闭面板')
  await button(page, '关闭面板').click()
  await page.getByRole('dialog').waitFor({ state: 'hidden' })
  await page.setViewportSize(prior)
  await centered(page)
}
