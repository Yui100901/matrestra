import { fileURLToPath } from 'node:url'

// Only the practice tab receives the local panel. There is no development
// route, password endpoint or command bridge on the Go HTTP server.
export async function panel(context, room, finish) {
  const home = room.url + '/practice'
  await context.route('**/*', route => {
    const target = new URL(route.request().url())
    return target.origin === room.url ? route.continue() : route.abort('blockedbyclient')
  })
  const page = await context.newPage()
  const assets = new Map([['', 'panel.html'], ['.js', 'panel.js'], ['.css', 'panel.css']])
  for (const [ext, file] of assets) {
    const path = fileURLToPath(new URL(file, import.meta.url))
    await page.route(home + ext, route => route.fulfill({ path, headers: {
      'Cache-Control': 'no-store', 'Referrer-Policy': 'no-referrer',
      'Content-Security-Policy': "default-src 'none'; script-src 'self'; style-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'",
    } }))
  }
  await page.exposeBinding('practice', ({ frame }, op, index) => {
    if (frame !== page.mainFrame() || frame.url() !== home) throw new Error('Practice tab required')
    if (op === 'list') return room.list()
    if (op === 'proof') return room.password
    if (op === 'end') return finish()
    return room.control(index, op)
  })
  page.once('close', finish)
  await page.goto(home)
  return page
}
