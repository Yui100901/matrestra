import assert from 'node:assert/strict'
import test from 'node:test'
import { parse } from 'yaml'
import { configDraft, maxExport } from '../src/features/containers/runtimeConfig.ts'

const marker = 'secret-must-not-pass'
const make = n => ({
  id: n.toString(16).padStart(64, '0'), name: 'web-' + n, image: 'sha256:' + 'd'.repeat(64),
  user: '1001:users', workingDir: '/app folder', network: 'shop', restart: 'on-failure',
  readOnly: true, environment: 2, arguments: 3, privileged: false,
  config: {
    imageRef: 'example.invalid/old:latest', project: 'shop', service: 'front', restartMaxRetry: 5,
    environment: ['MODE', 'AUTH_TOKEN'], networks: ['shop', 'metrics'], entry: marker, labels: [marker],
    tty: true, openStdin: true, memory: 67108864, nanoCpus: 250000000,
    portBindings: ['127.0.0.1:8080:80/tcp', '[::1]:4443:443/tcp'],
  },
  mounts: [
    { type: 'volume', name: 'data', destination: '/data', sourceName: marker, access: n === 1 ? 'ro' : 'rw' },
    { type: 'bind', name: marker, sourceName: marker, destination: '/host', access: 'rw' },
  ],
})
const draft = (...containers) => configDraft({ containers }, containers.map(v => v.id))

test('Compose and docker run preserve local identity, separate replicas and share external resources', () => {
  const a = make(1), b = make(2)
  const result = draft(a, b)
  const config = parse(result.compose)
  assert.deepEqual(Object.keys(config.services), ['front', 'front-2'])
  assert.deepEqual(config.networks, { metrics: { external: true }, shop: { external: true } })
  assert.deepEqual(config.volumes, { data: { external: true } })
  assert.equal(config.services.front.container_name, a.name)
  assert.equal(config.services['front-2'].container_name, b.name)
  assert.deepEqual(config.services.front.volumes, [{ type: 'volume', source: 'data', target: '/data', read_only: true }])
  assert.equal(config.services['front-2'].volumes[0].read_only, false)
  assert.equal(config.services.front.image, a.image)
  assert.equal(config.services.front.restart, 'on-failure:5')
  assert.equal(config.services.front.user, '1001:users')
  assert.equal(config.services.front.working_dir, a.workingDir)
  assert.equal(config.services.front.read_only, true)
  assert.equal(config.services.front.mem_limit, '67108864b')
  assert.equal(config.services.front.cpus, '0.25')
  assert.deepEqual(config.services.front.environment, { MODE: '<填写实际值>', AUTH_TOKEN: '<填写实际值>' })
  assert.deepEqual(config.services.front.ports, a.config.portBindings)
  assert.equal(result.run.match(/^docker run /gm)?.length, 2)
  for (const flag of ["--restart 'on-failure:5'", "--workdir '/app folder'", "--env 'AUTH_TOKEN=<填写实际值>'",
    "--mount 'type=volume,source=data,target=/data,readonly'", "--network 'shop'", "--network 'metrics'",
    "--publish '[::1]:4443:443/tcp'", "--cpus '0.25'", "--memory '67108864'", "--tty", "--interactive"]) {
    assert.ok(result.run.includes(flag), flag)
  }
  assert.equal(JSON.stringify(result).includes(marker), false)
  assert.equal(JSON.stringify(result).includes('example.invalid'), false)
  assert.equal(JSON.stringify(result).includes('/host'), false)
})

test('unsafe command fragments, host paths and unknown access are absent from both outputs', () => {
  const a = make(1)
  Object.assign(a, { network: 'host', privileged: true, autoRemove: true, user: '--privileged', workingDir: '/app/$HOME',
    restart: 'always; echo ' + marker })
  Object.assign(a.config, {
    service: 'unsafe; ' + marker, environment: ['K=' + marker, 'X\n#', 'OK'], networks: ['host'],
    portBindings: ['127.0.0.1:80:80/tcp;' + marker, '123.456.0.1:80:80/tcp', '127.0.0.1:80000:80/tcp'],
  })
  a.mounts.push({ type: 'volume', access: 'unknown', name: marker, destination: '/mnt' },
    { type: 'volume', access: 'rw', name: marker, destination: '/unsafe,bind' },
    { type: 'volume', access: 'ro', name: marker, destination: '/app/../etc' })
  const result = draft(a)
  const svc = parse(result.compose).services['web-1']
  assert.equal(svc.volumes.length, 1)
  assert.deepEqual(Object.keys(svc.environment), ['OK'])
  for (const key of ['network_mode', 'networks', 'ports', 'working_dir', 'user', 'restart', 'privileged']) assert.equal(svc[key], undefined)
  for (const forbidden of [marker, '--privileged', '$HOME', '/unsafe', '/etc', '--network', '--publish']) {
    assert.equal(JSON.stringify(result).includes(forbidden), false, forbidden)
  }
})

test('a missing or ambiguous container is identified without substituting names or overwriting a service', () => {
  const a = make(1), b = make(2), c = make(3), d = make(4), e = make(5)
  c.name = a.name
  d.config = undefined
  const result = configDraft({ containers: [a, b, b, c, d] }, [a.id, b.id, c.id, d.id, e.id])
  assert.deepEqual(result.entries.map(v => v.id), [a.id])
  assert.deepEqual(result.issues.map(v => v.id), [b.id, c.id, d.id, e.id])
  assert.equal(Object.keys(parse(result.compose).services).length, 1)
  const missing = configDraft({ containers: [] }, [e.id])
  assert.equal(missing.run, '')
  assert.equal(missing.compose, '')
})

test('only full distinct ids can be selected, up to sixteen, with stable unique service keys', () => {
  const rows = Array.from({ length: maxExport }, (_, i) => make(i + 1))
  rows[1].config.service = 'front-2'
  const result = draft(...rows)
  assert.equal(Object.keys(parse(result.compose).services).length, 16)
  assert.throws(() => draft(...rows, make(20)))
  assert.throws(() => draft())
  assert.throws(() => draft(rows[0], rows[0]))
  assert.throws(() => draft({ ...rows[0], id: rows[0].id.slice(0, 12) }))
  assert.throws(() => draft({ ...rows[0], id: '../other' }))
})

test('default modes and disabled restart stay literal, sensitive input values cannot alter generated text', () => {
  const a = make(1)
  a.network = 'none'
  a.config.networks = ['none']
  a.restart = 'no'
  const initial = draft(a)
  const svc = parse(initial.compose).services.front
  assert.equal(svc.restart, 'no')
  assert.equal(svc.network_mode, 'none')
  assert.equal(svc.networks, undefined)
  a.config.labels.push('ignored')
  a.config.entry = 'ignored'
  a.state = 'exited'
  assert.deepEqual(draft(a), initial)
  a.readOnly = false
  assert.notDeepEqual(draft(a), initial)
})
