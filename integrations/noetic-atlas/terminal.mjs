// Private bridge to examples/license-client. The pilot creates a fresh
// installation per process. Only the public HTTPS origin and CA use argv.
import { spawn } from 'node:child_process'
import { isAbsolute } from 'node:path'
import { createInterface } from 'node:readline'

const unavailable = () => new Error('License terminal unavailable')

export async function openTerminal({ binary, origin, ca }) {
  if (!isAbsolute(binary) || !isAbsolute(ca) || new URL(origin).protocol !== 'https:' || new URL(origin).origin !== origin) {
    throw new Error('Expected an HTTPS origin and absolute terminal and CA paths')
  }
  const child = spawn(binary, ['--origin', origin, '--ca', ca], {
    env: {}, windowsHide: true, stdio: ['pipe', 'pipe', 'ignore'],
  })
  const exit = new Promise(resolve => child.once('close', resolve))
  let broken = false
  function abort() {
    broken = true
    child.kill()
  }
  child.on('error', abort)
  child.stdin.on('error', abort)
  child.stdout.on('error', abort)
  const lines = createInterface({ input: child.stdout })[Symbol.asyncIterator]()
  async function receive(op) {
    // Never reuse a pipe after a timeout. A late response could otherwise
    // be mistaken for the next request's authorization.
    const timer = setTimeout(abort, 15000)
    try {
      const { value, done } = await lines.next()
      // A plan may contain 128 entitlement names of up to 64 bytes.
      // Match the device control limit for that operation alone.
      const maximum = op === 'subscription' ? 16 * 1024 : 4096
      if (broken || done || Buffer.byteLength(value) > maximum) throw unavailable()
      const result = JSON.parse(value)
      if (typeof result?.code !== 'string') throw unavailable()
      return result
    } catch {
      abort()
      throw unavailable()
    } finally {
      clearTimeout(timer)
    }
  }
  const hello = await receive()
  if (hello.code !== 'ok' || !/^[A-Za-z0-9_-]{43}$/.test(hello.publicKey)) {
    abort()
    throw unavailable()
  }
  let pending = false
  return {
    publicKey: hello.publicKey,
    async call(op, fields = {}) {
      if (broken || pending || !child.stdin.writable) throw unavailable()
      pending = true
      try {
        child.stdin.write(JSON.stringify({ ...fields, op }) + '\n')
        return await receive(op)
      } finally {
        pending = false
      }
    },
    async close() {
      child.stdin.end()
      const timer = setTimeout(abort, 3000)
      try { await exit } finally { clearTimeout(timer) }
    },
  }
}
