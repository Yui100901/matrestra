import { execFileSync, spawn } from 'node:child_process'
import { once } from 'node:events'
import { createInterface } from 'node:readline'
import { join } from 'node:path'
import { secret } from './live.mjs'

export async function withSSHFixture(root, test) {
  const bin = join(root, process.platform === 'win32' ? 'fixture.exe' : 'fixture')
  execFileSync('go', ['build', '-trimpath', '-o', bin, './tests/testdata/ssh-host'], { stdio: 'pipe' })
  const child = spawn(bin, [], { cwd: root, windowsHide: true, stdio: ['pipe', 'pipe', 'inherit'] })
  const done = once(child, 'exit')
  const input = createInterface({ input: child.stdout })[Symbol.asyncIterator]()
  const password = secret()
  async function control(action = 'state') {
    child.stdin.write(action + '\n')
    const row = await input.next()
    if (row.done) throw new Error('SSH fixture stopped')
    return JSON.parse(row.value)
  }
  try {
    child.stdin.write(password + '\n')
    const { port, pin } = await control()
    return await test({ password, port, pin, control })
  } finally {
    child.stdin.end()
    await done
  }
}
