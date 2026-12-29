// Opt-in Linux/WSL release rehearsal. No remote host or production credentials
// can be specified. All files, programs and SSH keys belong to this run.
import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { createHash } from 'node:crypto'
import { once } from 'node:events'
import { existsSync, lstatSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, readlinkSync, rmSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { createInterface } from 'node:readline'
import { sameServerRelease } from './pilot-ops-release.mjs'
import { launch } from './runtime.mjs'

assert.equal(process.platform, 'linux')
assert.ok(process.getuid() > 0 && process.geteuid() > 0, 'Run as a non-root Linux user')
const preset = process.argv[2] === '--preset'
const rejected = process.argv[2] === '--reject-probe'
assert.equal(process.argv.length, preset || rejected ? 3 : 2, 'usage: node tests/single-server-release.mjs [--preset|--reject-probe]')
const dir = mkdtempSync('/tmp/matrestra-same-')
const repo = join(dir, 'repo')
const root = join(dir, 'releases')
const probe = join(dir, 'check')
const digest = bytes => createHash('sha256').update(bytes).digest('hex')
const expected = 'Matrestra release on one server\n'

// No project code is executed by the probe. Its only write is a call marker
// in the fixture's private accounting file, outside the deployed directory.
function prepare() {
  mkdirSync(repo, { mode: 0o700 })
  mkdirSync(root, { mode: 0o700 })
  writeFileSync(join(dir, 'approved'), rejected ? 'Different approved payload\n' : expected, { mode: 0o400 })
  writeFileSync(probe, [
    '#!/bin/sh', 'set -eu', 'here=${0%/*}',
    'test "$1" = "$here/releases/sample/current"',
    'test -L "$1"',
    'printf "check\\n" >> "$here/calls"',
    'exec /usr/bin/cmp -s "$here/approved" "$1/index.html"',
    '',
  ].join('\n'), { mode: 0o500 })
}

function inspect(job) {
  const service = join(root, 'sample')
  const current = join(service, 'current')
  assert.deepEqual(readdirSync(join(service, 'versions')), [job.id])
  assert.equal(readlinkSync(current), 'versions/' + job.id + '/payload')
  const slot = join(service, 'versions', job.id)
  assert.ok(lstatSync(join(slot, 'payload')).isDirectory())
  assert.deepEqual(readdirSync(current), ['index.html'])
  const file = join(current, 'index.html')
  const stat = lstatSync(file)
  assert.ok(stat.isFile() && stat.nlink === 1 && (stat.mode & 0o111) === 0)
  const bytes = readFileSync(file)
  assert.equal(bytes.toString(), expected)
  assert.equal(job.artifact.bytes, bytes.length)
  assert.equal(job.artifact.entries, 1)
  // Independently encode the canonical one-file, non-executable tree.
  const tree = digest('tree-v1\0F\0index.html\0' + digest(bytes) + '\0')
  assert.equal(job.after.digest, tree)
  assert.equal(readFileSync(join(slot, '.env'), 'utf8').trim(), 'APP_CHANNEL="canary"')
  if (preset) assert.ok(!existsSync(join(dir, 'calls')))
  else assert.equal(readFileSync(join(dir, 'calls'), 'utf8'), 'check\n')
  return { tree, switched: lstatSync(current, { bigint: true }).ctimeNs }
}

async function exercise(browser) {
  prepare()
  const prebuilt = process.env.MATRESTRA_TEST_DELIVERY_HOST
  const bin = prebuilt ? resolve(prebuilt) : join(dir, 'host')
  if (!prebuilt) {
    execFileSync('go', ['build', '-trimpath', '-o', bin, './tests/testdata/delivery-host'], {
      env: { ...process.env, CGO_ENABLED: '0' }, stdio: ['ignore', 'inherit', 'inherit'],
    })
  }
  const child = spawn(bin, [], { cwd: dir, stdio: ['pipe', 'pipe', 'inherit'],
    env: { HOME: dir, PATH: '/usr/bin:/bin', GIT_CONFIG_NOSYSTEM: '1', GIT_CONFIG_GLOBAL: '/dev/null' } })
  const done = once(child, 'exit')
  const lines = createInterface({ input: child.stdout })[Symbol.asyncIterator]()
  async function read() {
    const row = await lines.next()
    assert.ok(!row.done, 'Local SSH fixture exited unexpectedly')
    return JSON.parse(row.value)
  }
  try {
    const fixture = await read()
    const state = async () => {
      child.stdin.write('state\n')
      return read()
    }
    let first
    await sameServerRelease(browser, {
      ...fixture, repo, root, state, rejected, probe: preset ? undefined : probe, git: preset ? undefined : fixture.git,
      inspect: async job => {
        const result = { ...inspect(job), ...(await state()) }
        assert.ok(result.sessions > 0)
        assert.equal(result.fetches > 0, !preset)
        if (!first) first = result
        assert.equal(result.fetches, first.fetches)
        assert.equal(result.switched, first.switched)
        return result
      },
    })
    assert.ok(first)
    const label = preset ? 'Preset origin, no probe' : rejected ? 'Git SSH, one rejected probe' : 'Git SSH, one successful probe'
    console.log(label, 'verified directory SHA-256', first.tree)
  } finally {
    child.stdin.end()
    const [code] = await done
    assert.equal(code, 0)
  }
}

try {
  const browser = await launch()
  try { await exercise(browser) } finally { await browser.close() }
} finally {
  rmSync(dir, { recursive: true, force: true })
}
