import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { launch, withHost } from './runtime.mjs'
import { api, box, button, choose, enable, field, noOverflow, settledMenu } from './live.mjs'
import { hostLabel } from '../src/features/engine/dockerSteps.ts'

// Compile against the real graph API. Never contact Git or a Docker host.
const browser = await launch()
try {
  await withHost('dist-complete', async (url, _, runtime) => {
    const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
    page.setDefaultTimeout(14000)
    const errors = []
    page.on('pageerror', e => errors.push(e.message))
    const click = name => button(page, name).click()
    const login = readFileSync(join(runtime.root, 'db', 'initial-root-password.txt'), 'utf8').trim()
    await api(page, url, 'login', { space: 'default', handle: 'root', password: login })
    await enable(page, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery', 'containers')
    const project = await api(page, url, 'projects/apply', { change: { action: 'create', name: '镜像编排' } })
    const projectId = project.id
    const host = { projectId, name: '隔离测试机', platform: 'linux/amd64', stage: 'test', targetId: 'server.fixture', revision: 7,
      engine: 'frozen', fingerprint: 'fake', policyRevision: 5, credentialVersion: 2, registry: 'registry.test/team/image', registryVersion: 1 }
    const commit = 'a'.repeat(40)
    const image = 'sha256:' + 'b'.repeat(64)
    const manifest = 'sha256:' + 'c'.repeat(64)
    const item = { alias: 'main', directory: 'app', kind: 'branch', ref: 'trunk', origin: 'team/project' }
    const lock = { projectId, revision: 3, id: 'D'.repeat(26), createdAt: 1000, pins: [{ ...item, commit }] }
    const requests = []
    const route = (path, response) => page.route(url + '/api/v1/' + path, r => {
      const input = r.request().postDataJSON()
      requests.push({ path, input })
      return r.fulfill({ json: response(input) })
    })
    await route('containers', () => ({ canImage: true, items: [], targets: [host,
      { ...host, projectId: 'other', name: '其他项目' }, { ...host, stage: 'production', name: '生产环境' },
      { ...host, disabledImages: true, name: '未授权' }] }))
    await route('containers/inventory', () => ({ host, images: [{ id: image, tags: ['test:1'], platform: host.platform }], containers: [], volumes: [] }))
    await route('delivery/repositories', () => ({ set: { projectId, revision: 3, items: [item] },
      origins: [], canCheckout: true, canManage: true, locks: [] }))
    await route('delivery/repositories/history', () => ({ items: [lock], more: false }))
    await route('delivery/repositories/browse', input => ({
      entries: input.path === 'deploy' ? [{ kind: 'file', name: 'compose.yml', size: 123 }, { kind: 'symlink', name: 'unsafe.yaml' }] :
        [{ kind: 'directory', name: 'deploy' }],
      content: ['name: test', 'services:', '  web:', '    image: $VEYOPS_IMAGE', '    depends_on: [queue]',
        '  queue:', '    image: $VEYOPS_IMAGE'].join('\n'), commit,
    }))
    const direct = url + '/console/projects?project=' + projectId
    await page.goto(direct)
    const skip = button(page, '跳过并进入工作台')
    const create = page.getByRole('button', { name: /新建执行链$/ })
    await skip.or(create).first().waitFor()
    if (await skip.isVisible()) {
      await skip.click()
      await page.waitForURL('**/console/home')
      await page.goto(direct)
    }
    await create.click()
    const recipe = name => page.getByRole('group', { name: '执行链预设' }).getByText(name, { exact: true }).click()
    const save = button(page, '创建并编辑执行链')
    await recipe('Docker Compose')
    assert.equal(await save.isDisabled(), true)
    const server = box(page, '镜像构建服务器')
    await server.press('Enter')
    const menu = await settledMenu(page, server, '镜像构建服务器')
    await menu.getByText(hostLabel(host), { exact: true }).last().waitFor()
    assert.equal(await menu.locator('.ant-select-item-option:visible').count(), 1)
    await server.press('Enter')
    const yaml = field(page, 'Compose 清单')
    await yaml.fill('services:\n  api:\n    image: $IMAGE\n    privileged: true')
    await page.getByText(/不支持字段 privileged/).waitFor()
    assert.equal(await save.isDisabled(), true)
    await page.getByLabel('读取 Compose 文件').setInputFiles({ name: 'test.yml', mimeType: 'application/yaml',
      buffer: Buffer.from('services:\n  app:\n    image: $IMAGE') })
    await page.getByText(/本地文件 · test.yml/).waitFor()
    await click('从锁定仓库选取')
    const selection = box(page, 'Compose 仓库提交')
    await selection.press('Enter')
    const list = await settledMenu(page, selection, 'Compose 仓库提交')
    await list.locator('.ant-select-item-option:visible').filter({ hasText: 'main · trunk' }).click()
    await click('deploy/')
    assert.equal(await button(page, 'unsafe.yaml').count(), 0)
    await click('compose.yml')
    await click('采用此清单')
    await page.getByText(new RegExp(commit + '.*deploy/compose.yml')).waitFor()
    assert.equal(requests.some(v => v.path === 'containers/inventory'), false)
    await click('读取目标机镜像')
    await choose(page, '选择目标机镜像', 'test:1 · ' + image, 'test:1')
    assert.equal(await field(page, 'Docker 镜像摘要').inputValue(), image)
    await field(page, '执行链名称').fill('测试 Compose 预设')
    await noOverflow(page)
    await save.click()
    await button(page, '节点 docker2').waitFor()
    const detail = () => api(page, url, 'engine/detail', { id: new URL(page.url()).searchParams.get('chain'), version: 0 })
    const initial = await detail()
    assert.equal(initial.projectId, projectId)
    assert.equal(initial.latest, 0)
    const deploys = initial.draft.nodes.filter(n => n.type === 'containers.deploy')
    assert.deepEqual(deploys.map(n => n.inputs.find(v => v.name === 'name').value), ['test-queue-1', 'test-web-1'])
    assert.equal(JSON.stringify(initial.draft).includes(commit), false)
    await click('节点 docker2')
    await click('Docker 预设')
    const dialog = page.getByRole('dialog', { name: '插入 Docker 预设' })
    assert.equal(await button(dialog, '插入画布').isDisabled(), true)
    await choose(page, 'Docker 预设服务器', hostLabel(host))
    await choose(page, 'Docker 镜像来源', '从绑定私库按摘要拉取')
    await field(dialog, 'Docker 镜像摘要').fill(manifest)
    await field(dialog, '新容器名称').fill('extra')
    await button(dialog, '插入画布').click()
    await button(page, '节点 docker4').waitFor()
    await click('撤销')
    await button(page, '节点 docker4').waitFor({ state: 'detached' })
    await click('重做')
    await click('保存草稿')
    await page.getByText(/草稿已保存 · 修订 2/).waitFor()
    const record = await detail()
    assert.equal(record.draft.nodes.find(n => n.id === 'docker3').type, 'containers.pull')
    assert.equal(record.draft.nodes.find(n => n.id === 'docker4').inputs.find(v => v.name === 'image').from, 'docker3')
    await click('发布预检')
    await button(page, '关闭预检').waitFor()
    assert.equal(await button(page, '确认发布').isEnabled(), true)
    await noOverflow(page)
    await click('关闭预检')
    await page.goto(direct + '&tab=delivery&panel=chains')
    await create.click()
    await recipe('已有产物构建镜像')
    await choose(page, '镜像构建服务器', hostLabel(host))
    await choose(page, '构建镜像后', '推送到私库')
    assert.equal(await save.isDisabled(), true)
    await field(page, '推送镜像标签').fill('release-1')
    await field(page, '执行链名称').fill('测试构建推送')
    await save.click()
    await button(page, '节点 docker1').waitFor()
    const push = await detail()
    assert.equal(push.draft.nodes.find(n => n.type === 'containers.push').inputs.find(v => v.name === 'image').from, 'image')
    await click('发布预检')
    await button(page, '关闭预检').waitFor()
    await click('关闭预检')
    await click('节点 image')
    await click('Docker 预设')
    await choose(page, 'Docker 预设操作', 'Docker Compose')
    await choose(page, 'Docker 预设服务器', hostLabel(host))
    await field(dialog, 'Compose 清单').fill('services:\n  api:\n    image: $VEYOPS_IMAGE\n  jobs:\n    image: $VEYOPS_IMAGE_JOBS')
    await field(dialog, '镜像组 $VEYOPS_IMAGE_JOBS').waitFor()
    assert.equal(await button(dialog, '插入画布').isDisabled(), true)
    await field(dialog, '镜像组 $VEYOPS_IMAGE_JOBS').fill(image)
    await button(dialog, '插入画布').click()
    await button(page, '节点 docker3').waitFor()
    await click('保存草稿')
    await page.getByText(/草稿已保存 · 修订 2/).waitFor()
    const mixed = await detail()
    assert.equal(mixed.draft.nodes.find(n => n.id === 'docker2').inputs.find(v => v.name === 'image').from, 'image')
    assert.equal(mixed.draft.nodes.find(n => n.id === 'docker3').inputs.find(v => v.name === 'image').value, image)
    assert.ok(mixed.draft.edges.some(e => e.from === 'docker3' && e.to === 'docker1'))
    await click('发布预检')
    await button(page, '关闭预检').waitFor()
    await noOverflow(page)
    assert.deepEqual(requests.filter(v => v.path === 'containers/inventory').map(v => v.input),
      [{ projectId, targetId: host.targetId, revision: host.revision }])
    const files = requests.filter(v => v.path.endsWith('/browse'))
    assert.equal(files.length, 3)
    for (const { input } of files) {
      assert.equal(input.projectId, projectId)
      assert.equal(input.alias, item.alias)
      assert.equal(input.commit, commit)
      assert.equal(input.ref, commit)
      assert.equal(input.kind, 'sha')
      assert.equal(input.revision, 3)
    }
    assert.ok(requests.some(v => v.path.endsWith('/history') && v.input.forRun && v.input.id === lock.id))
    assert.deepEqual(errors, [])
    await page.close()
    console.log('Docker presets: project creation, locked Compose, editor, preflight and build/push passed at 1440x900')
  }, undefined, 'complete')
} finally {
  await browser.close()
}
