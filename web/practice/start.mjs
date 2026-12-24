import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { build } from 'vite'
import { launch } from '../tests/runtime.mjs'
import { withRoom } from './lamps.mjs'
import { panel } from './panel.mjs'

async function start(check) {
  const outDir = mkdtempSync(join(tmpdir(), 'matrestra-lamp-ui-'))
  const end = Promise.withResolvers()
  const stop = () => end.resolve()
  const signals = ['SIGINT', 'SIGTERM', 'SIGHUP']
  for (const signal of signals) process.on(signal, stop)
  let browser
  try {
    console.log('正在构建本机练习室，首次运行可能需要几分钟。')
    await build({ mode: 'iot', logLevel: 'silent', build: { outDir, emptyOutDir: false } })
    browser = await launch({ headless: check, handleSignals: false })
    browser.once('disconnected', stop)
    const context = await browser.newContext({ serviceWorkers: 'block', viewport: null })
    await withRoom(outDir, context, async room => {
      const page = await panel(context, room, stop)
      await page.getByRole('article', { name: '门口灯' }).waitFor()
      if (check) {
        console.log('已验证三台模拟灯的本地练习入口。')
        return
      }
      console.log('已打开独立浏览器。关闭练习页或按 Ctrl+C 结束并清理。')
      await end.promise
    })
  } finally {
    try { await browser?.close() } finally {
      rmSync(outDir, { recursive: true, force: true })
      for (const signal of signals) process.off(signal, stop)
    }
  }
}

const args = process.argv.slice(2)
if (args.length > 1 || (args.length && args[0] !== '--check') || process.env.MATRESTRA_BIN) {
  console.error('练习室自行构建临时实例。请清除 MATRESTRA_BIN，仅可选用 --check。')
  process.exitCode = 2
} else {
  try {
    await start(args[0] === '--check')
    console.log('本轮临时服务和练习数据已清理。')
  } catch {
    // Never print setup responses, assertion payloads, keys or credentials.
    console.error('练习未完成。请检查 Go、OpenSSL、Node.js 和 Chrome 路径，并核对临时目录的使用权限。')
    process.exitCode = 1
  }
}
