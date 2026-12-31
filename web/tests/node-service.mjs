// Destructive lifecycle coverage only on brand new hosted runners.
import assert from 'node:assert/strict'
import { request } from 'playwright-core'
import { execFileSync, spawnSync } from 'node:child_process'
import { createHash, randomUUID } from 'node:crypto'
import { copyFileSync, existsSync, readFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { withHost } from './runtime.mjs'
import { api, assign, bootstrap, enable, member } from './live.mjs'
import { commands } from './commerce.mjs'

assert.ok(process.env.GITHUB_ACTIONS === 'true' && process.env.RUNNER_ENVIRONMENT === 'github-hosted')
const win = process.platform === 'win32'
const scripts = resolve('../packaging/node')
const state = win ? join(process.env.ProgramData, 'MatrestraNode') : '/var/lib/matrestra-node'
const app = win ? join(process.env.ProgramFiles, 'MatrestraNode') : '/opt/matrestra-node'
const exe = join(app, win ? 'matrestra-node.exe' : 'matrestra-node')
assert.ok(!existsSync(state) && !existsSync(app))
function run(program, args, { input, failure = false } = {}) {
  const child = spawnSync(program, args, { encoding:'utf8', input, timeout: 60000 })
  if (child.error || child.status === null || (child.status === 0) === failure) {
    // Never forward output of the node, raw request bodies or stdin.
    if (program === 'pwsh' || program === 'sudo' && args[0] === 'bash') {
      console.error(child.stderr?.slice(0, 800))
    }
    throw new Error('Unexpected result from ' + program + ' (' + child.status + ')')
  }
  return child.stdout.trim()
}
const ps = command => run('pwsh', ['-NoProfile','-Command',command])
const manage = (action, release, failure = false) => {
  const options = release ? win ? ['-Binary', release.path, '-Sha256', release.digest] : [release.path, release.digest] : []
  if (action === 'install') options.push(win ? '-Metrics' : '--metrics', win ? '-Diagnostics' : '--diagnostics')
  if (action === 'purge') { action = 'uninstall'; options.push(win ? '-PurgeAfterRevocation' : '--purge-after-revocation') }
  console.log('Testing', action, failure ? 'rejection' : '')
  return win ? run('pwsh', ['-NoProfile','-File',join(scripts,'manage.ps1'),action,...options], { failure }) :
    run('sudo', ['bash',join(scripts,'manage.sh'),action,...options], { failure })
}
const node = (args, options) => win ? run(exe,args,options) : run('sudo',['-u','matrestra-node',exe,...args],options)
const build = (root, version, source = './cmd/matrestra-node') => {
  const path = join(root, 'node-' + version + (win ? '.exe' : ''))
  execFileSync('go', ['build', '-ldflags', '-X main.version=' + version, '-o', path, source], { cwd:'..' })
  return { path, digest: createHash('sha256').update(readFileSync(path)).digest('hex') }
}
if (!win) run('sudo',['useradd','--system','--user-group','--home-dir',state,'--no-create-home','--shell','/usr/sbin/nologin','matrestra-node'])
const admin = { request: await request.newContext() }
const page = { request: await request.newContext() }
try {
  await withHost('',async (url, code, { root, origin }) => {
    await bootstrap(admin,url,code)
    await enable(admin,url,'catalog','nodes','identity','https','telemetry','vault','ssh','services','logs','ops')
    const user = await member(admin,page,url,'nodeadmin')
    await assign(admin,url,user.id,'Node operator',['nodes.types','nodes.create','nodes.read','identity.enroll','identity.read','identity.revoke','telemetry.read','ops.read','ops.command','platform.audit'])
    const n = await api(page,url,'nodes/save',{ change:{ action:'create',name:'Service',typeId:'builtin.server',version:2,endpoints:[] } })
    const { space } = await api(page,url,'me')
    const first = build(root,'1.0.0'), next = build(root,'1.0.1')
    const cert = win ? join(process.env.ProgramData, 'node-test-ca.pem') : '/etc/matrestra-test-ca.pem'
    if (win) copyFileSync(join(root,'server.pem'),cert)
    else run('sudo',['install','-m','0644',join(root,'server.pem'),cert])
    const stateArgs = ['--state',state]
    const current = async () => (await api(page,url,'devices')).find(d => d.node.id === n.id)
    let generation = 0
    async function checkOnline() {
      for (let i = 0; i < 40; i++) {
        const d = await current()
        if (d.online && d.nodeAgent && d.agentMetrics && d.agentDiagnostics && d.generation > generation) {
          generation = d.generation
          return
        }
        await delay(250)
      }
      throw new Error('No fresh service session')
    }
    manage('install',first)
    manage('install',first)
    const publicKey = node(['init',...stateArgs,'--origin',origin,'--ca',cert]).split(/\s+/)[1]
    const invite = await commands(page,url,user.password)('devices',{action:'enroll',revision:0,nodeId:n.id,nodeRevision:n.revision,publicKey,minutes:10})
    node(['enroll',...stateArgs,'--space',space.id,'--type',n.typeId,'--key-version','1','--capability','2'],{input:invite.code})
    if (win) manage('grant')
    else run('sudo',['-u','nobody','test','-r',join(state,'identity.json')],{failure:true})
    manage('start')
    await checkOnline()
    assert.ok(manage('status').includes('1.0.0'))
    const samples = () => api(page,url,'telemetry/read',{id:n.id})
    let firstSample = await samples()
    for (let i=0; i<40 && !firstSample.properties.some(p => p.field.key === 'disk_status' && p.actual?.generation === generation); i++) {
      await delay(250)
      firstSample = await samples()
    }
    for (const key of ['system','architecture','cpu','disk','memory']) {
      const reading = firstSample.properties.find(p => p.field.key === key)?.actual
      assert.ok(reading && reading.generation === generation && !reading.stale, key + ' missing')
    }
    if (win) {
      ps("$p=(Get-CimInstance Win32_Service -Filter \"Name='MatrestraNode'\").ProcessId; if (!$p -or (Get-NetTCPConnection -State Listen | Where-Object OwningProcess -eq $p)) {exit 1}")
      ps("$bad=(Get-Acl ($env:ProgramData+'\\MatrestraNode\\identity.json')).Access | Where-Object { $_.IdentityReference -match 'Everyone|Users' }; if ($bad) {exit 1}")
    } else {
      const pid = run('systemctl',['show','-p','MainPID','--value','matrestra-node'])
      assert.ok(Number(pid)>0 && !run('sudo',['ss','-lntp']).includes('pid='+pid+','))
    }
    const task = { requestId: randomUUID(), command: 'kernel', targets: [{ nodeId:n.id, nodeRevision:n.revision, channel:'agent' }] }
    const preview = await api(page,url,'ops/diagnostic/preview',task)
    assert.equal(preview.items[0].status, 'ready')
    await api(page,url,'ops/diagnostic/apply',{change:task, token:preview.ticket.token})
    const lookup = async () => (await api(page,url,'ops/diagnostic/read',{id:preview.items[0].id})).items[0]
    for (let i=0; i<60 && (await lookup()).status !== 'success'; i++) await delay(500)
    const receipt = await lookup()
    assert.equal(receipt.status,'success')
    assert.ok(receipt.output.startsWith(win ? 'windows ' : 'linux '))
    manage('restart')
    await checkOnline()
    assert.equal((await lookup()).generation, receipt.generation)
    manage('upgrade',{...next,digest:'0'.repeat(64)},true)
    assert.equal((await current()).generation,generation)
    const broken = build(root, '1.0.2', './cmd/matrestra-node/testdata/failing')
    manage('upgrade',broken,true)
    await checkOnline()
    assert.ok(manage('status').includes('1.0.0'))
    manage('upgrade',next)
    await checkOnline()
    assert.ok(manage('status').includes('1.0.1'))
    manage('rollback')
    await checkOnline()
    assert.ok(manage('status').includes('1.0.0'))
    manage('stop')
    assert.equal((await current()).online,false)
    const logs = win ? ps("Get-WinEvent -FilterHashtable @{LogName='Application';ProviderName='MatrestraNode'} | ForEach-Object ToXml") :
      run('sudo',['journalctl','-u','matrestra-node','--no-pager'])
    assert.ok(logs.length && !logs.includes(invite.code) && !logs.includes(publicKey))
    manage('uninstall')
    assert.ok(existsSync(state) && !existsSync(exe))
    manage('install',first)
    if (win) manage('grant')
    manage('start')
    await checkOnline()
    const d = await current()
    const change = {action:'revoke',nodeId:n.id,nodeRevision:n.revision,revision:d.revision}
    const { token } = await api(page,url,'devices/review',{change})
    await api(page,url,'devices/apply',{change,token})
    manage('purge')
    manage('uninstall')
    assert.ok(!existsSync(state) && !existsSync(app))
    if (win) ps("if ((Get-Service MatrestraNode -ErrorAction Ignore) -or (Get-Process matrestra-node -ErrorAction Ignore)) { exit 1 }")
    else assert.equal(run('sudo',['ps','-u','matrestra-node','--no-headers','-o','pid'],{failure:true}), '')
    const retired = await current()
    assert.ok(retired.state === 'revoked' && !retired.online && !retired.nodeAgent && retired.id === d.id)
    const assets = await api(page,url,'nodes/servers')
    assert.ok(assets.length === 1 && assets[0].id === n.id)
    const trail = await api(page,url,'iam/audit/search',{field:'cause',query:receipt.id})
    for (const action of ['ops.diagnostic.accept','ops.diagnostic.agent.running','ops.diagnostic.agent.success']) {
      assert.equal(trail.items.filter(v => v.cause === receipt.id && v.action === action).length, 1)
    }
    const revocations = await api(page,url,'iam/audit/search',{field:'action',query:'identity.revoke'})
    assert.ok(revocations.items.some(v => v.target === d.id && v.action === 'identity.revoke' && v.outcome === 'ok'))
    const audit = JSON.stringify([trail,revocations])
    assert.ok(!audit.includes(invite.code) && !audit.includes(publicKey))
    console.log('Passed service lifecycle, restricted state, real HTTPS, metrics, typed diagnostics and revocation',process.platform,process.arch)
  },run => run('setup-code'),'complete',{devices:true})
} finally {
  await admin.request.dispose()
  await page.request.dispose()
}
