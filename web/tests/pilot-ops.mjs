// Opt-in SSH exercise for #299. Use only disposable local containers created
// by this process, never inventory addresses or production credentials.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { setTimeout as delay } from 'node:timers/promises'
import { acknowledge, api, assign, bootstrap, button, choose, enable, field, member, noOverflow, secret, settledDialog } from './live.mjs'
import { directOps, manualOps } from './ops-saves.mjs'
import { launch, withHost } from './runtime.mjs'
import { sameServerRelease } from './pilot-ops-release.mjs'
import { appendFromList, createFromList } from './pilot-ops-groups.mjs'

const fromList = process.argv[2] === '--node-list'
assert.equal(process.argv.length, fromList ? 3 : 2, 'usage: node tests/pilot-ops.mjs [--node-list]')
const tag = process.env.MATRESTRA_TEST_OPS_TAG || 'ops'
assert.ok(['ops', 'complete'].includes(tag))
const image = process.env.MATRESTRA_TEST_OPS_IMAGE
assert.ok(image && /^[a-z0-9][a-z0-9./:_-]*$/.test(image), 'build the disposable SSH image first')
const containers = []
function docker(args, input) {
  return execFileSync('docker', ['--host=unix:///var/run/docker.sock', ...args],
    { input, encoding: 'utf8', timeout: 30000, stdio: ['pipe', 'pipe', 'pipe'] }).trim()
}
async function host() {
  const id = docker(['run', '--rm', '-d', '--pull=never', '--label', 'matrestra.pilot=ops', '-p', '127.0.0.1::22',
    image, 'sh', '-ec', `for bin in python python3 go; do if command -v "$bin"; then exit 1; fi; done
      install -d -o ci -g ci /var/lib/matrestra/ops
      ssh-keygen -q -t ed25519 -N '' -f /etc/ssh/ssh_host_ed25519_key
      exec /usr/sbin/sshd -D -e -o PermitRootLogin=no -o AllowUsers=ci -o DisableForwarding=yes \
        -o PasswordAuthentication=yes -o UsePAM=no -o HostKey=/etc/ssh/ssh_host_ed25519_key`])
  assert.match(id, /^[a-f0-9]{64}$/)
  containers.push(id)
  const exec = (...args) => docker(['exec', id, ...args])
  const password = secret()
  docker(['exec', '-i', id, 'chpasswd'], 'ci:' + password + '\n')
  const address = docker(['port', id, '22/tcp'])
  assert.match(address, /^127\.0\.0\.1:\d+$/)
  const pin = exec('ssh-keygen', '-lf', '/etc/ssh/ssh_host_ed25519_key.pub').split(' ')[1]
  assert.match(pin, /^SHA256:/)
  return { port: Number(address.split(':')[1]), password, pin, exec }
}

async function enrollment(page, url, actor, suffix = '') {
  const call = (path, body, status) => api(page, url, path, body, status)
  const save = async (path, body) => {
    const action = body.change?.action
    if ((path === 'vault' && action === 'create') || (path === 'ssh' && action === 'configure' && !body.change.revision)) {
      return call(path + '/apply', body)
    }
    // The isolated servers have just been enrolled. Their first observed
    // keys are checked against independently read fingerprints below.
    const impact = path === 'nodes/groups' || (path === 'ssh' && action === 'trust') ||
      (path === 'vault' && action === 'pause')
    const { token } = await call(path + '/review', impact ? body : { ...body, proof: { password: actor.password } })
    return call(path + (path === 'nodes/groups' ? '/save' : '/apply'), { ...body, token })
  }
  const type = (name, kind) => call('nodes/types/publish', {
    definition: { name, kind, schema: { properties: [], events: [], actions: [] } },
  })
  const server = await type('隔离服务器' + suffix, 'server'), device = await type('非服务器' + suffix, 'device')
  const nodes = []
  async function register(name, host, state) {
    const endpoints = host ? [{ label: 'SSH', transport: 'ssh', host: '127.0.0.1', port: host.port, capabilities: [] }] : []
    const node = await call('nodes/save', { change: { action: 'create', name, typeId: host ? server.id : device.id, version: 1, endpoints } })
    nodes.push({ id: node.id, name, revision: node.revision })
    if (!host || state === 'unconfigured') return node.id
    const [endpoint] = (await call('nodes/detail', { id: node.id })).endpoints
    const cred = await save('vault', { change: { action: 'create', name: '测试连接' + name, purpose: 'connection' }, value: host.password })
    const attached = await save('vault', { change: { action: 'attach', id: cred.id, revision: cred.revision,
      kind: 'connection', target: endpoint.id, memberId: actor.id }, value: '' })
    const ref = { nodeId: node.id, nodeRevision: node.revision }
    const binding = await save('ssh', { change: { ...ref, action: 'configure', config: {
      endpointId: endpoint.id, user: 'ci', method: 'password', credentialId: cred.id, version: cred.version,
    } } })
    if (state === 'untrusted') return node.id
    const seen = await call('ssh/observe', { ...ref, revision: binding.revision })
    assert.equal(seen.status, 'pending')
    assert.equal(seen.binding.observed.fingerprint, host.pin)
    await save('ssh', { change: { ...ref, action: 'trust', revision: seen.binding.revision, identity: seen.binding.observed } })
    if (state === 'credential') {
      await save('vault', { change: { id: attached.id, revision: attached.revision, action: 'pause' }, value: '' })
    }
    return node.id
  }
  return { call, save, register, nodes }
}

async function setup(admin, page, url, code, hosts) {
  await bootstrap(admin, url, code)
  await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh', 'services', 'logs', 'ops')
  const actor = await member(admin, page, url, 'planner', '模拟维护员')
  await assign(admin, url, actor.id, '分批运维模拟', ['nodes.types', 'nodes.define', 'nodes.create', 'nodes.read',
    'nodes.manage', 'nodes.groups', 'ssh.read', 'ssh.manage', 'ssh.use', 'ssh.observe', 'ssh.trust',
    'vault.use', 'vault.manage', 'ops.read', 'ops.file_write', 'ops.file_read', ...(fromList ? ['ssh.probe'] : [])])
  const { register, call, save, nodes } = await enrollment(page, url, actor)
  for (const [i, host] of hosts.slice(0, 4).entries()) await register('隔离主机' + (i + 1), host)
  const protectedId = await register('保护主机', hosts[4])
  await register('第一台别名', hosts[0])
  await register('待核验', hosts[1], 'untrusted')
  await register('引用停用', hosts[2], 'credential')
  await register('无配置', hosts[3], 'unconfigured')
  const deviceId = await register('设备')
  if (fromList) {
    const group = await createFromList(page, url, nodes.filter(v => v.id !== deviceId), hosts[0].pin)
    assert.deepEqual(await call('nodes/groups/snapshots', { id: group.id }), [])
    const extra = { name: '备用服务器', host: await host() }
    assert.ok(!hosts.some(v => v.pin === extra.host.pin))
    extra.id = await register(extra.name, extra.host)
    console.log('selected 9 servers across filters, one explicit SSH probe, no automatic freeze or execution')
    return { protectedId, call, save, group, extra }
  }
  const members = nodes.map(({ id, revision }) => ({ id, revision, sceneRole: '' }))
  const group = await save('nodes/groups', { group: { name: '隔离演练', members } })
  return { protectedId, call, save, group }
}

async function pilot(browser, hosts, url, code) {
  const admin = await browser.newPage()
  const page = await browser.newPage({ viewport: { width: 390, height: 860 } })
  page.setDefaultTimeout(18000)
  const errors = []
  page.on('pageerror', err => errors.push(err.name))
  const { protectedId, call, save, group, extra } = await setup(admin, page, url, code, hosts)
  const response = async (path, action) => {
    const [r] = await Promise.all([page.waitForResponse(v => v.url().endsWith(path)), action()])
    assert.equal(r.status(), 200, path)
    return r.json()
  }
  const path = 'pilot.conf', content = 'mode=pilot\n'
  const digest = createHash('sha256').update(content).digest('hex')
  await page.goto(url + '/console/ops')
  await button(page, '新建方案').click()
  await field(page, '方案名称').fill('四台主机模拟')
  await choose(page, '操作类型', '写入文件')
  await field(page, '相对文件路径').fill(path)
  await field(page, '新文件内容').fill(content)
  await button(page, '从分组生成').click()
  await choose(page, '来源分组', group.name)
  const expanded = await response('/ops/expand', () => button(page, '冻结当前成员').click())
  const reasons = expanded.excluded.map(v => v.reason).sort()
  const expected = ['credential', 'duplicate', 'production', 'unconfigured', 'untrusted']
  if (!fromList) expected.push('not_server')
  assert.deepEqual(reasons, expected.sort())
  assert.equal(expanded.targets.length, 4)
  assert.ok(!JSON.stringify(expanded).includes('SHA256:'))
  await page.getByText(/同一 SSH 主机/).waitFor()
  await page.getByText(/缺少可用的连接凭据引用/).waitFor()
  await noOverflow(page)
  await button(page, '采用固定清单').click()
  await button(page, '下移第 1 台').click()
  await field(page, '各批数量').fill('1,2,1')
  await field(page, '暂停阈值').fill('2')
  await noOverflow(page)
  const order = expanded.targets.map(t => t.node)
  order.unshift(order.splice(1, 1)[0])
  const { preview, receipt: { planId } } = await directOps(page, '保存方案')
  assert.deepEqual(preview.targets.map(v => v.node), order)
  assert.deepEqual(preview.targets.map(v => v.batch), [1, 2, 2, 3])
  assert.deepEqual(preview.excluded, expanded.excluded)
  assert.equal(preview.definition.threshold, 2)
  assert.ok(preview.targets.every(v => v.before === 'missing' && v.nodeRevision === 1))
  assert.ok(planId)
  assert.deepEqual((await call('ops')).runs, [])
  console.log('fixed plan', JSON.stringify({ selected: order.length, reasons, batches: [1, 2, 1], threshold: 2 }))
  const dispatch = page.getByRole('group', { name: '派发顺序' })
  await dispatch.getByText(/批末累计失败达到 2 台/).waitFor()
  assert.deepEqual(await dispatch.locator('code[title]').evaluateAll(c => c.map(el => el.title)), order)
  assert.equal(new URL(page.url()).searchParams.get('plan'), planId)
  await noOverflow(page)
  await button(page, '编辑与执行').click()
  const reviewed = await response('/ops/preview', () => button(page, '预检执行').click())
  assert.equal(reviewed.definition.id, planId)
  assert.deepEqual(reviewed.definition.nodes, order)
  assert.deepEqual(reviewed.excluded, expanded.excluded)
  assert.equal(reviewed.requiresConfirmation, true)
  assert.equal(reviewed.requiresProof, false)
  const dialog = await settledDialog(page)
  await dialog.getByText(/累计失败阈值 2/).waitFor()
  await dialog.getByText(/同一 SSH 主机/).waitFor()
  await dialog.getByText(/替换受控目录内的文件/).waitFor()
  assert.equal(await dialog.getByText(/SSH 用户 ci/).count(), 4)
  await noOverflow(page)
  await button(dialog, '取消').click()
  await dialog.waitFor({ state: 'hidden' })
  assert.deepEqual((await call('ops')).runs, [])
  for (const h of hosts.slice(0, 4)) h.exec('test', '!', '-e', '/var/lib/matrestra/ops/' + path)
  await button(page, '预检执行').click()
  const { runId } = await response('/ops/apply', () => acknowledge(page, '/ops/review'))
  async function complete(id) {
    for (let attempt = 0; attempt < 120; attempt++) {
      const detail = await call('ops/detail', { id })
      if (detail.summary.status !== 'running') {
        assert.equal(detail.summary.status, 'success')
        assert.deepEqual(detail.results.map(v => v.node), order)
        assert.deepEqual(detail.results.map(v => v.batch), [1, 2, 2, 3])
        assert.ok(detail.results.every(v => v.attempt === 1 && v.status === 'success' && v.after === digest))
        return detail
      }
      await delay(250)
    }
    assert.fail('four-host run timed out')
  }
  await complete(runId)
  for (const h of hosts.slice(0, 4)) {
    assert.equal(h.exec('sha256sum', '/var/lib/matrestra/ops/' + path).split(' ')[0], digest)
  }
  const fixed = { ...reviewed.definition, id: '', revision: 0, snapshotId: '' }
  await call('ops/preview', { action: 'run', definition: { ...fixed, nodes: [protectedId], batches: [1], threshold: 1 } }, 403)
  hosts[4].exec('test', '!', '-e', '/var/lib/matrestra/ops/' + path)
  // Read uses an explicit list. Re-expanding the write group for reads
  // would also include the protected host.
  const read = await call('ops/preview', { action: 'run', definition: { ...fixed, kind: 'read', content: '', baseline: digest } })
  assert.equal(read.requiresConfirmation, false)
  const receipt = await call('ops/apply', { id: read.id })
  const result = await complete(receipt.runId)
  assert.ok(result.results.every(v => !v.changed && v.output === content))
  console.log('SSH write + read', JSON.stringify({ digest, matched: 4, protectedWrite: 403 }))
  if (extra) {
    const changed = await appendFromList(page, url, group, extra)
    assert.deepEqual(await call('nodes/groups/snapshots', { id: group.id }), [])
    const frozen = await call('nodes/groups/freeze', changed)
    assert.notEqual(frozen.id, reviewed.definition.snapshotId)
    const next = await call('ops/expand', { snapshotId: frozen.id, kind: reviewed.definition.kind, scheduled: false })
    assert.equal(next.revision, changed.revision)
    assert.deepEqual(next.targets.map(t => t.node).sort(), [...order, extra.id].sort())
    assert.deepEqual(next.excluded, expanded.excluded)
    console.log('10 servers after append, 5 eligible only on the new snapshot, exclusions unchanged')
  } else {
    await save('nodes/groups', { group: { ...group, members: group.members.slice(1) } })
  }
  await call('ops/preview', { action: 'run', definition: reviewed.definition }, 409)
  if (extra) extra.host.exec('test', '!', '-e', '/var/lib/matrestra/ops/' + path)
  const historic = await call('ops/detail', { id: runId })
  assert.deepEqual(historic.definition.nodes, order)
  assert.equal(historic.definition.snapshotId, reviewed.definition.snapshotId)
  await page.goto(url + '/console/ops?plan=' + planId)
  await page.getByRole('link', { name: '逐台结果', exact: true }).click()
  const targets = page.getByRole('group', { name: '执行时的目标' })
  await targets.getByText('第 2 批 · 2 台', { exact: true }).waitFor()
  assert.equal(new URL(page.url()).searchParams.get('run'), runId)
  assert.deepEqual(await targets.locator('code[title]').evaluateAll(c => c.map(el => el.title)), order)
  assert.equal(await targets.getByText(/凭据版本/).count(), 4)
  await noOverflow(page)
  await page.goBack()
  await dispatch.waitFor()
  assert.equal(new URL(page.url()).searchParams.get('plan'), planId)
  assert.deepEqual(errors, [])
  console.log('regroup', JSON.stringify({ stale: 409, historic: 4, simulated: true }))
}

const browser = await launch()
try {
  const hosts = []
  for (let i = 0; i < 5; i++) hosts.push(await host())
  assert.equal(new Set(hosts.map(h => h.pin)).size, 5)
  const deployHosts = [{ space: 'isolated', fingerprint: hosts[4].pin, stage: 'production', user: 'ci',
    revision: 1, root: '/srv/releases', probe: '/opt/probe' }]
  await withHost('dist-' + tag, (url, code) => pilot(browser, hosts, url, code), run => run('setup-code'), tag, { deployHosts })
  if (!fromList) await manualOps(browser, hosts[0], tag, enrollment)
  if (tag === 'complete' && fromList) {
    await sameServerRelease(browser, hosts[0])
    assert.equal(hosts[0].exec('cat', '/srv/releases/sample/current/index.html'), 'Matrestra release on one server')
    assert.equal(hosts[0].exec('cat', '/srv/releases/sample/current/../.env'), 'APP_CHANNEL="canary"')
  }
} finally {
  try { await browser.close() }
  finally { if (containers.length) docker(['stop', '--time=1', ...containers]) }
}
