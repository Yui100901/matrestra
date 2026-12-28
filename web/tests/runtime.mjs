import { chromium } from 'playwright-core'
import { execFileSync, spawn } from 'node:child_process'
import { createHash } from 'node:crypto'
import { once } from 'node:events'
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { checkedAssets } from './asset-files.mjs'

// Record the programs actually exercised. The web digest covers the entry
// document and all emitted assets, with stable names relative to dist.
export function recordBuild(tag, runtime, ...companions) {
  const sum = path => createHash('sha256').update(readFileSync(path)).digest('hex')
  const base = 'dist-' + tag
  const paths = ['index.html', ...checkedAssets(base).map(name => 'assets/' + name)]
  const files = paths.sort().map(path => sum(join(base, path)) + '  ' + path + '\n').join('')
  const web = createHash('sha256').update(files).digest('hex')
  console.log(tag, 'sha256', sum(runtime.bin), ...companions.map(sum), web)
}

function browserPath() {
  const executablePath = [process.env.CHROME, '/usr/bin/google-chrome', '/usr/bin/chromium',
    '/usr/bin/chromium-browser', '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    ...[process.env.ProgramFiles, process.env['ProgramFiles(x86)'], process.env.LOCALAPPDATA].filter(Boolean)
      .flatMap(root => ['Google/Chrome/Application/chrome.exe', 'Microsoft/Edge/Application/msedge.exe']
        .map(path => join(root, path))),
  ].find(path => path && existsSync(path))
  if (!executablePath) throw new Error('Set CHROME to a Chromium binary')
  return executablePath
}

export function launch({ headless = true, handleSignals = true } = {}) {
  return chromium.launch({ executablePath: browserPath(), headless,
    handleSIGINT: handleSignals, handleSIGTERM: handleSignals, handleSIGHUP: handleSignals })
}

// Chromium stores page zoom as log base 1.2. Only write a new temporary
// profile, then verify the effective zoom in the page before accepting a case.
export async function withZoom(zoom, test) {
  const root = mkdtempSync(join(tmpdir(), 'matrestra-zoom-'))
  let context
  try {
    const profile = join(root, 'Default')
    mkdirSync(profile)
    const level = Math.log(zoom) / Math.log(1.2)
    writeFileSync(join(profile, 'Preferences'), JSON.stringify({
      partition: { default_zoom_level: { x: level } },
    }))
    context = await chromium.launchPersistentContext(root, {
      executablePath: browserPath(), headless: true, reducedMotion: 'reduce',
      viewport: { width: 1440, height: 900 },
    })
    await test(context.pages()[0])
  } finally {
    try {
      await context?.close()
    } finally {
      rmSync(root, { recursive: true, force: true })
    }
  }
}

export async function addresses(n) {
  const listeners = []
  try {
    for (let i = 0; i < n; i++) {
      const server = createServer()
      server.listen(0, '127.0.0.1')
      await once(server, 'listening')
      listeners.push(server)
    }
    return listeners.map(s => '127.0.0.1:' + s.address().port)
  } finally {
    await Promise.all(listeners.map(s => new Promise(resolve => s.close(resolve))))
  }
}

export function openssl(root, args) {
  const run = tool => execFileSync(tool, args, { cwd: root, stdio: 'pipe' })
  try {
    return run('openssl')
  } catch (err) {
    if (err.code !== 'ENOENT' || process.platform !== 'win32') throw err
    // Git for Windows normally adds only its cmd directory to PATH.
    const bundled = [process.env.ProgramFiles, process.env['ProgramFiles(x86)'],
      process.env.LOCALAPPDATA && join(process.env.LOCALAPPDATA, 'Programs')].filter(Boolean)
      .map(base => join(base, 'Git', 'usr', 'bin', 'openssl.exe')).find(file => existsSync(file))
    if (!bundled) throw err
    return run(bundled)
  }
}

export function certificate(root) {
  openssl(root, ['req', '-x509', '-newkey', 'ed25519', '-nodes', '-days', '1', '-subj', '/CN=localhost',
    '-addext', 'subjectAltName=IP:127.0.0.1', '-keyout', 'server.key', '-out', 'server.pem'])
  chmodSync(join(root, 'server.key'), 0o600)
  return readFileSync(join(root, 'server.pem'))
}

export async function withHost(build, test, init = () => undefined, tags = '', { devices = false, monitorLoopback = false, gitClient = false, gitSources, agent, deployHosts, opsCommands } = {}) {
  const root = mkdtempSync(join(tmpdir(), 'matrestra-web-'))
  // Each suite gets a fresh, private directory. Reuse the immutable host for
  // that tag only within this build. Data, keys and cookies stay per fixture.
  const shared = process.env.MATRESTRA_TEST_BIN_DIR
  const key = createHash('sha256').update(tags).digest('hex').slice(0, 20)
  const name = 'matrestra' + (shared ? '-' + key : '') + (process.platform === 'win32' ? '.exe' : '')
  const bin = process.env.MATRESTRA_BIN ? resolve(process.env.MATRESTRA_BIN) : resolve(shared || root, name)
  const env = { PATH: '', HOME: root, TMPDIR: root }
  if (agent) {
    env.MATRESTRA_AGENT_NODE = agent.node
    env.MATRESTRA_AGENT_PATH = join(root, 'worker.mjs')
    if (agent.models) env.MATRESTRA_AI_MODELS = JSON.stringify(agent.models)
    if (agent.ca) env.SSL_CERT_FILE = agent.ca
  }
  if (gitClient || gitSources) {
    env.PATH = process.env.PATH
    if (gitSources) env.MATRESTRA_GIT_SOURCES = JSON.stringify(gitSources)
    if (process.platform === 'win32') Object.assign(env, { TEMP: root, TMP: root, SystemRoot: process.env.SystemRoot })
  }
  if (deployHosts) env.MATRESTRA_DEPLOY_HOSTS = JSON.stringify(deployHosts)
  if (opsCommands) env.MATRESTRA_OPS_COMMANDS = JSON.stringify(opsCommands)
  if (monitorLoopback) env.MATRESTRA_MONITOR_CIDRS = '127.0.0.1/32'
  const options = ['--data', 'db', '--key-file', 'key']
  const run = (...args) => execFileSync(bin, args, { cwd: root, env, encoding: 'utf8' }).trim()
  let child
  async function stop() {
    if (!child || child.exitCode !== null || child.signalCode !== null) return
    const stopped = once(child, 'exit')
    child.kill('SIGTERM')
    const [code, signal] = await stopped
    // Windows child.kill uses TerminateProcess. The Linux job still
    // requires the Go signal handler to drain and exit with code zero.
    if (process.platform === 'win32' && signal === 'SIGTERM') return
    if (code !== 0) throw new Error('Host did not exit cleanly')
  }
  try {
    if (!process.env.MATRESTRA_BIN && (!shared || !existsSync(bin))) {
      execFileSync('go', ['build', '-trimpath', ...(tags ? ['-tags', tags] : []), '-o', bin, './cmd/matrestra'], {
        cwd: '..', env: { ...process.env, CGO_ENABLED: '0' },
      })
    }
    run('keygen', 'key')
    const setup = init((...args) => run(...args, ...options))
    const [address, device] = await addresses(devices ? 2 : 1)
    const url = 'http://' + address
    const ca = devices ? certificate(root) : undefined
    const gateway = devices ? ['--device-listen', device, '--device-cert', 'server.pem', '--device-key', 'server.key'] : []
    async function start() {
      const web = build ? ['--web-dir', resolve(build)] : []
      child = spawn(bin, ['serve', ...options, '--listen', address, ...web, ...gateway], {
        cwd: root, env, stdio: ['ignore', 'ignore', 'inherit'],
      })
      for (let i = 0; i < 200; i++) {
        if (child.exitCode !== null || child.signalCode !== null) throw new Error('Host stopped during startup')
        const response = await fetch(url + '/readyz').catch(() => null)
        if (response?.ok) return
        await delay(50)
      }
      throw new Error('Host did not become ready')
    }
    await start()
    const runtime = { root, bin, ca, origin: devices ? 'https://' + device : undefined,
      // Only the disposable child owned by this fixture is terminated.
      crash: async () => {
        const stopped = once(child, 'exit')
        if (!child.kill('SIGKILL')) throw new Error('Failed to terminate test host')
        const [, signal] = await stopped
        if (signal !== 'SIGKILL') throw new Error('Expected unclean test host exit')
        await start()
      },
      restart: async duringOutage => {
        await stop()
        try { await duringOutage?.() } finally { await start() }
      } }
    return await test(url, setup, runtime)
  } finally {
    try { await stop() } finally { rmSync(root, { recursive: true, force: true }) }
  }
}
