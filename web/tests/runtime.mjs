import { chromium } from 'playwright-core'
import { execFileSync, spawn } from 'node:child_process'
import { once } from 'node:events'
import { existsSync, mkdtempSync, rmSync } from 'node:fs'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'

export function launch() {
  const executablePath = [process.env.CHROME, '/usr/bin/google-chrome', '/usr/bin/chromium',
    '/usr/bin/chromium-browser'].find(path => path && existsSync(path))
  if (!executablePath) throw new Error('Set CHROME to a Chromium binary')
  return chromium.launch({ executablePath, headless: true })
}

export async function withHost(build, test, init = () => undefined, tags = '') {
  const root = mkdtempSync(join(tmpdir(), 'matrestra-web-'))
  const bin = process.env.MATRESTRA_BIN ? resolve(process.env.MATRESTRA_BIN) : join(root, 'matrestra')
  const env = { PATH: '', HOME: root, TMPDIR: root }
  const options = ['--data', 'db', '--key-file', 'key']
  const run = (...args) => execFileSync(bin, args, { cwd: root, env, encoding: 'utf8' }).trim()
  let child
  try {
    if (!process.env.MATRESTRA_BIN) {
      execFileSync('go', ['build', '-trimpath', ...(tags ? ['-tags', tags] : []), '-o', bin, './cmd/matrestra'], {
        cwd: '..', env: { ...process.env, CGO_ENABLED: '0' },
      })
    }
    run('keygen', 'key')
    const setup = init((...args) => run(...args, ...options))
    const listener = createServer()
    listener.listen(0, '127.0.0.1')
    await once(listener, 'listening')
    const address = '127.0.0.1:' + listener.address().port
    listener.close()
    await once(listener, 'close')
    const url = 'http://' + address
    child = spawn(bin, ['serve', ...options, '--listen', address, '--web-dir', resolve(build)], {
      cwd: root, env, stdio: ['ignore', 'ignore', 'inherit'],
    })
    for (let i = 0; i < 200; i++) {
      if (child.exitCode !== null) throw new Error('Host stopped during startup')
      const response = await fetch(url + '/readyz').catch(() => null)
      if (response?.ok) return await test(url, setup)
      await delay(50)
    }
    throw new Error('Host did not become ready')
  } finally {
    if (child && child.exitCode === null) {
      const stopped = once(child, 'exit')
      child.kill('SIGTERM')
      await stopped
    }
    rmSync(root, { recursive: true, force: true })
  }
}
