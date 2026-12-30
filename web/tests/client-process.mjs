import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { join } from 'node:path'
import { createInterface } from 'node:readline'
import { once } from 'node:events'

export const licenseBinary = root => join(root, process.platform === 'win32' ? 'license-client.exe' : 'license-client')
export const edit = { key: 'edit', capability: 1 }

// Each installation gets a fresh process. Only the host's public certificate
// and address cross the command line. Protocol secrets stay on private pipes.
export async function withTerminals({ root, origin }, test) {
  const bin = licenseBinary(root)
  execFileSync('go', ['build', '-trimpath', '-o', bin, './examples/license-client'], {
    cwd: '..', env: { ...process.env, CGO_ENABLED: '0' },
  })
  const clients = []
  async function start(grace = false) {
    const child = spawn(bin, ['--origin', origin, '--ca', 'server.pem', ...(grace ? ['--grace'] : [])], {
      cwd: root, env: { PATH: '', HOME: root, TMPDIR: root }, stdio: ['pipe', 'pipe', 'inherit'],
    })
    const exit = once(child, 'exit')
    clients.push({ child, exit })
    const lines = createInterface({ input: child.stdout })[Symbol.asyncIterator]()
    async function read(op) {
      const timer = setTimeout(() => child.kill(), 25000)
      try {
        const { done, value } = await lines.next()
        assert.ok(!done, 'terminal exited before a reply')
        const result = JSON.parse(value)
        assert.ok(Object.keys(result).every(k => ['code', 'publicKey', 'state', 'bindingId', 'bindingGeneration',
          'idleUntil', 'licenseUntil', 'startedAt', 'refreshedAt', 'seatUntil', 'graceUntil', 'allowed'].includes(k) ||
          (op === 'subscription' && k === 'subscription')))
        return result
      } finally { clearTimeout(timer) }
    }
    const { publicKey } = await read()
    assert.equal(publicKey?.length, 43)
    let pending = false
    async function call(op, fields = {}, expected = 'ok') {
      assert.ok(!pending, 'one command per terminal at a time')
      pending = true
      try {
        child.stdin.write(JSON.stringify({ op, ...fields }) + '\n')
        const out = await read(op)
        if (expected) assert.equal(out.code, expected, op + ' outcome')
        return out
      } finally { pending = false }
    }
    return { publicKey, call }
  }
  try {
    return await test(start)
  } finally {
    await Promise.all(clients.map(async ({ child, exit }) => {
      child.stdin.end()
      const timer = setTimeout(() => child.kill(), 12000)
      try { assert.equal((await exit)[0], 0, 'terminal exit') } finally { clearTimeout(timer) }
    }))
  }
}

export async function register(start, fixture, name, grace = false) {
  const terminal = await start(grace)
  const target = await fixture.install(terminal.publicKey, name)
  const { call } = terminal
  assert.equal((await call('enroll', { enrollment: target.enrollment })).state, 'active')
  const connected = await call('connect')
  assert.ok(connected.idleUntil > Date.now())
  return { call, target, id: target.software.installationId }
}
