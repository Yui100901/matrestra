import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { once } from 'node:events'
import { join } from 'node:path'
import { createInterface } from 'node:readline'

function build(root, name) {
  const bin = join(root, name + (process.platform === 'win32' ? '.exe' : ''))
  execFileSync('go',['build','-trimpath','-o',bin,'./examples/'+name],{
    cwd:'..', env:{ ...process.env, CGO_ENABLED:'0' },
  })
  return bin
}

// The operator pipes a private credential to a single process. Never put it in argv or test output.
export function machineExample(root, config) {
  const out = execFileSync(build(root,'machine-client'),[],{ cwd:root, input:JSON.stringify(config), encoding:'utf8' })
  assert.ok(out.includes('已撤销机器会话') && !out.includes(config.secret) && !out.includes('ctrl_'))
}

export async function withTablet(root, { origin, appId, grantId, port }, test) {
  const child = spawn(build(root,'tablet'), ['-origin', origin, '-app', appId, '-grant', grantId, '-port', String(port)],
    { cwd: root, stdio:['ignore','pipe','inherit'] })
  const exit = once(child,'exit')
  const lines = createInterface({ input: child.stdout })[Symbol.asyncIterator]()
  const timeout = setTimeout(()=>child.kill(),20000)
  try {
    const { done, value } = await lines.next()
    assert.ok(!done && value.startsWith('http://127.0.0.1:'+port+'/tablet/start/'))
    clearTimeout(timeout)
    await test(value)
  } finally {
    clearTimeout(timeout)
    if (child.exitCode === null && child.signalCode === null) child.kill('SIGINT')
    const [code, signal] = await exit
    if (process.platform !== 'win32' || signal !== 'SIGINT') assert.equal(code,0,'tablet exit')
  }
}
