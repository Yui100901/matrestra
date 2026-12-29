import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { acknowledge, api, assign, bootstrap, box, button, enable, field, member, newProjectFrom, noOverflow, saveProject, settledDialog, text } from './live.mjs'
import { delayedPreview, pinnedEntry, requireSelection, selectSceneOption } from './scene-preview.mjs'
import { cancelBinding, sceneDirectory } from './scene-directory.mjs'
import { checkChangedRole } from './scene-role-upgrade.mjs'
import { exercise, layouts } from './scene-replay.mjs'
import { checkFlowDraft, setupFlowReaders } from './scene-flow-draft.mjs'
import './scene-trace.mjs'
import { definitionSaves } from './definition-saves.mjs'
import { commands } from './commerce.mjs'
import { registrarPoints, sensor, sensorModules, sensorSchema } from './sensor-fixture.mjs'

const rights = ['projects.read','projects.manage','projects.create','projects.link','projects.inspect','projects.control',
  'projects.subscribe','projects.automate','catalog.read','scenes.read','scenes.define','scenes.bind',
  'scenes.publish','scenes.run','scenes.automate']

async function fixture(browser, url, code, tag, viewport, watch) {
  const admin = await browser.newPage()
  const context = await browser.newContext({ viewport })
  const page = await context.newPage()
  watch(page)
  page.setDefaultTimeout(12000)
  const errors = []
  page.on('pageerror', e => errors.push(e.name))
  page.on('response', r => {
    const path = new URL(r.url()).pathname
    const absent = tag === 'iot' ? /^\/api\/v1\/engine/ : /^\/api\/v1\/(nodes|devices|actions|telemetry)/
    if (absent.test(path) || r.status() >= 400) errors.push([r.status(),path])
  })
  await bootstrap(admin,url,code)
  const devices = tag === 'iot'
  const modules = devices ? [...sensorModules,'actions','batches'] : ['catalog','engine']
  await enable(admin,url,...modules,'projects','scenes')
  const owner = await member(admin,page,url,'designer','设计员')
  const extra = devices ? [...registrarPoints, 'nodes.manage','actions.read','actions.run','batches.read','batches.run'] :
    ['engine.read','engine.create','engine.edit','engine.publish','engine.run','engine.rules']
  await assign(admin,url,owner.id,'项目操作发布人',[...rights,...extra])
  const request = (route,data) => api(page,url,route,data)
  const save = commands(page,url,owner.password)
  let project = await newProjectFrom(page, url, 'scenes', '场景与操作', '办公区')
  await page.getByRole('link', { name: '前往设置环境' }).waitFor()
  await text(page, '项目与环境 → 场景模板 → 场景实例 → 发布操作').waitFor()
  await page.getByRole('link', { name: '前往项目管理' }).waitFor()
  await page.goBack()
  await text(page, '已选择「办公区」').waitFor()
  assert.equal(await page.getByRole('dialog').count(), 0)
  await page.goForward()
  await page.getByRole('link', { name: '前往设置环境' }).click()
  await button(page, '新增环境').click()
  const form = await settledDialog(page)
  await field(form, '环境名称').fill('测试')
  await saveProject(page, () => button(form, '保存').click(), 'environment')
  await text(page, '测试').first().waitFor()
  await page.getByRole('link', { name: '返回场景与操作并选中' }).click()
  await button(page, '新建模板').waitFor()
  assert.equal(new URL(page.url()).searchParams.get('project'), project.id)
  project = (await request('projects/detail', { id: project.id })).project
  const environment = (await request('projects/detail',{ id:project.id })).environments[0]
  const link = async node => {
    project = await save('projects',{ action:'link', projectId:project.id, revision:project.revision,
      environment:environment.id,environmentRevision:environment.revision,target:node.id,targetRevision:node.revision,
      fields:['action.dim'],entry:'panel' })
  }
  const select = (name, value) => selectSceneOption(page, name, value)
  const click = name => button(page,name).click()
  const edit = async name => {
    await click(name)
    if (['停用操作', '停用实例', '调用操作'].includes(name)) await settledDialog(page)
    else {
      await page.getByRole('region', { name: '场景配置' }).waitFor()
      assert.equal(await page.getByRole('dialog').count(), 0)
    }
  }
  const preview = async (inspect = async () => {}) => {
    const [r] = await Promise.all([
      page.waitForResponse(r => new URL(r.url()).pathname.endsWith('/scenes/preview')),
      click('预览变更'),
    ])
    assert.equal(r.status(),200,'scene preview')
    await settledDialog(page)
    await watch.compare?.(page, r.request())
    await inspect()
    await noOverflow(page)
    const [review, applied] = await Promise.all([
      page.waitForRequest('**/api/v1/scenes/review'), page.waitForRequest('**/api/v1/scenes/apply'),
      acknowledge(page, '/scenes/review'),
    ])
    for (const req of [review, applied]) assert.deepEqual(req.postDataJSON().change, r.request().postDataJSON())
  }
  const enter = async () => {
    await page.goto(url + '/console/scenes')
    await select('所属项目','办公区')
    await edit('新建模板')
    await field(page,'模板名称').fill('会议室')
    await button(page, '取消').click()
    const discard = page.getByRole('dialog', { name: '离开前处理未保存的修改' })
    await button(discard, '继续编辑').click()
    await discard.waitFor({ state: 'hidden' })
    assert.equal(await field(page, '模板名称').inputValue(), '会议室')
  }
  const direct = async action => {
    const paths = []
    const watchSave = r => {
      const path = new URL(r.url()).pathname
      if (path.includes('/scenes/') || path.endsWith('/me/authenticator')) paths.push(path.split('/').at(-1))
    }
    page.on('request', watchSave)
    try {
      // A fast save can refresh both the catalog and the new instance's
      // history before click() resolves. Observe that read deterministically.
      const [saved] = await Promise.all([
        page.waitForRequest('**/api/v1/scenes/apply'),
        page.waitForRequest('**/api/v1/scenes/' + (action === 'bind' ? 'history' : 'catalog')),
        click('保存'),
      ])
      const input = saved.postDataJSON()
      assert.equal(input.change.action, action)
      assert.ok(input.requestId && !input.token && !input.proof)
      assert.equal((await saved.response())?.status(), 200)
      assert.deepEqual(paths.filter(p => p !== 'catalog' && !(action === 'bind' && p === 'history')), ['apply'])
    } finally { page.off('request', watchSave) }
  }
  const instance = async () => {
    await direct('template')
    await text(page,'已保存模板 v1').waitFor()
    await edit('新建实例')
    await field(page,'实例名称').fill('甲室')
    if (devices) await select('绑定 lamp','一号灯 · panel')
    await direct('bind')
    await text(page,'已保存绑定修订 1').waitFor()
    await edit('新建操作')
    await field(page,'操作标识').fill('meeting')
    await field(page,'操作名称').fill('会议模式')
  }
  async function publish(inspect) {
    await preview(inspect)
    await text(page,'已发布 meeting · v1').waitFor()
    await noOverflow(page)
    await edit('调用操作')
  }
  async function finish(){
    await noOverflow(page)
    await edit('停用操作')
    await preview()
    await text(page,'操作已停用').waitFor()
    await button(page,'查询调用进度').waitFor()
    assert.equal(await button(page,'调用操作').count(),0)
    const destination = new URL(page.url())
    assert.equal(destination.searchParams.get('project'), project.id)
    assert.ok(destination.searchParams.get('scene'))
    await page.reload()
    await button(page, '新建操作').waitFor()
    destination.searchParams.set('scene', 'missing')
    await page.goto(destination.href)
    await text(page, '当前场景不可用，请重新选择实例。').waitFor()
    assert.equal(await button(page, '新建操作').count(), 0)
    // Keep the timed #296 replay isolated. The ordinary browser suite also
    // verifies a real active dependency with and without visibility.
    if (devices && !Number(process.env.MATRESTRA_SCENE_REPLAY)) {
      await blockedRemoval(page, url, project.id, true)
      const restricted = await browser.newPage({ viewport })
      const viewer = await member(admin, restricted, url, 'projectonly', '项目管理员')
      await assign(admin, url, viewer.id, '仅管理项目', ['projects.read', 'projects.manage', 'projects.link'])
      await blockedRemoval(restricted, url, project.id, false)
      await restricted.close()
      await checkChangedRole(page, url, project.id, request, save)
    }
    assert.deepEqual(errors,[])
    await context.close()
    await admin.close()
  }
  return { admin,page,request,owner,link,select,click,edit,preview,enter,instance,publish,finish }
}

async function blockedRemoval(page, url, id, visible) {
  await page.goto(url + '/console/projects?project=' + id)
  await button(page, '预览删除').waitFor()
  const unexpected = []
  page.on('request', r => {
    const path = new URL(r.url()).pathname
    if (/\/(authenticator|review|apply)$/.test(path)) unexpected.push(path)
  })
  const [preview] = await Promise.all([
    page.waitForResponse('**/api/v1/projects/preview'),
    button(page, '预览删除').click(),
  ])
  const impact = await preview.json()
  assert.equal(impact.blocked, true)
  assert.equal(impact.hiddenReferences, !visible)
  assert.equal(impact.scenes.length, visible ? 1 : 0)
  assert.equal(impact.references.length, visible ? 2 : 0)
  assert.equal(impact.removals.length, visible ? 2 : 0)
  const dialog = await settledDialog(page)
  await dialog.getByText(/仍有场景/).waitFor()
  assert.equal(await button(dialog, '复制场景编号').count(), visible ? 1 : 0)
  for (const label of ['验证身份', '确认执行']) assert.equal(await button(dialog, label).count(), 0)
  await noOverflow(page)
  await text(dialog, '关闭').click()
  await dialog.waitFor({ state: 'hidden' })
  assert.deepEqual(unexpected, [])
}

async function iot(viewport, watch) {
  await withHost('dist-iot',async (url,code,runtime) => {
    const {page,request,owner,link,select,click,edit,enter,instance,publish,preview,finish} = await fixture(browser,url,code,'iot',viewport,watch)
    const schema = { ...sensorSchema, actions:[{ key:'dim',risk:'normal',access:'free',confirm:'brightness',outputs:[],
      inputs:[{ key:'brightness',type:'integer',required:true,unit:'%',minimum:0,maximum:100 }] }] }
    const def = await request('nodes/types/publish',{definition:{name:'灯具',kind:'device',schema}})
    const c = await sensor(page,owner.password,runtime,url,def,'一号灯')
    await link(c.node)
    await link(await request('nodes/save',{change:{action:'create',name:'二号灯',typeId:def.id,version:1,endpoints:[]}}))
    await enter()
    await click('添加设备角色')
    for (let i = 0; i < 2; i++) {
      await click('添加输入参数')
      await click('添加输出字段')
    }
    const form = page.getByRole('region', { name: '场景配置' })
    const formSizes = Number(process.env.MATRESTRA_SCENE_REPLAY) ? [viewport] : [...layouts].reverse()
    for (const size of formSizes) {
      await page.setViewportSize(size)
      assert.ok(await page.evaluate(() => document.documentElement.scrollHeight > innerHeight))
      for (const end of [false, true]) {
        await page.evaluate(end => window.scrollTo(0, end ? document.documentElement.scrollHeight : 0), end)
        for (const el of [text(form, '保存场景模板'), button(form, '保存'), button(form, '取消')]) {
          const rect = await el.boundingBox()
          assert.ok(rect.y >= 0 && rect.y + rect.height <= size.height)
        }
        assert.equal(await page.evaluate(() => scrollY > 0), end)
        await noOverflow(page)
      }
      const bounds = await Promise.all(['下限','上限'].map(name => field(form, '输入参数1' + name).boundingBox()))
      assert.ok(Math.abs(bounds[0].width - bounds[1].width) < 2)
    }
    await page.setViewportSize(viewport)
    await page.evaluate(() => window.scrollTo(0, 0))
    for (const i of [2, 1]) {
      await click('移除输入参数' + i)
      await click('移除输出字段' + i)
    }
    await field(page,'角色1标识').fill('lamp')
    await select('角色1类型','灯具 · v1')
    await select('角色1能力','动作 · dim')
    await click('导入 dim 的参数和输出')
    await instance()
    await select('动作角色','lamp · 1 台')
    await select('设备动作','dim')
    await publish()
    await field(page,'brightness').fill('110')
    assert.ok(await button(page,'确认调用').isDisabled())
    await field(page,'brightness').fill('55')
    await click('确认调用')
    await text(page,'排队中').waitFor()
    const {command} = await c.call('action',{mode:'pull'})
    const {operationId,attempt,generation,target} = command
    assert.equal(command.inputs.brightness,55)
    await c.call('action',{mode:'result', result:{operationId,attempt,generation,target,outcome:'succeeded',outputs:{}}})
    await c.report('brightness',55)
    await click('查询调用进度')
    await text(page,'状态已确认').waitFor()
    assert.deepEqual(page.viewportSize(), viewport)
    if (!Number(process.env.MATRESTRA_SCENE_REPLAY)) await cancelBinding(page, url)
    await edit('编辑绑定')
    const binding = box(page,'绑定 lamp')
    await binding.press('Backspace')
    await requireSelection(page, '请为角色 lamp 绑定 1 台设备，当前已选 0 台。')
    await select('绑定 lamp','二号灯 · panel')
    await text(page, 'lamp · v1 · 已绑定 1 / 1 台').waitFor()
    await delayedPreview(page, '实例名称', '甲室修订')
    await preview(async () => {
      await page.getByText(/^甲室修订 · 模板 /).waitFor()
      await page.getByText(/移除 · lamp · 一号灯/).waitFor()
      await page.getByText(/新增 · lamp · 二号灯/).waitFor()
      await text(page,'受影响操作').waitFor()
    })
    await text(page,'绑定已变化').waitFor()
    assert.equal(await button(page,'调用操作').count(),0)
    await finish()
    console.log('iot scene editor, TLS command, reported confirmation, replacement, scoped history and editor layout passed')
  },run => run('setup-code'),'iot',{devices:true})
}

async function flows(viewport, watch) {
  await withHost('dist-flows',async (url,code) => {
    const {admin,page,request,click,enter,select,instance,publish,finish} = await fixture(browser,url,code,'flows',viewport,watch)
    const publishGraphs = async onDraft => {
      for (const [name, id] of [['较早选择','previous'],['本地计算','start']]) {
        const draft = {nodes:[{id,type:'engine.start',version:1,sources:['API']},{id:'end',type:'engine.end',version:1}],edges:[{from:id,to:'end'}]}
        const saved = await request('engine/save',{name,draft})
        if (id === 'previous') await onDraft?.()
        const input = {id:saved.id,revision:saved.revision,name,draft}
        const {plan} = await request('engine/preview',input)
        assert.ok(plan)
        await request('engine/publish',{id:saved.id,revision:saved.revision,digest:plan.digest})
      }
    }
    const replay = Number(process.env.MATRESTRA_SCENE_REPLAY)
    const checkReaders = replay ? undefined : await setupFlowReaders(browser, admin, url)
    if (replay) await publishGraphs()
    await enter()
    assert.equal(await button(page,'添加设备角色').count(),0)
    await instance()
    assert.deepEqual(page.viewportSize(), viewport)
    if (checkReaders) {
      await checkReaders(page.url())
      await checkFlowDraft(page, request, select, publishGraphs)
    }
    await pinnedEntry(page, select)
    await publish(() => page.getByText(/^会议模式修订 · meeting/).waitFor())
    await click('确认调用')
    await text(page,'执行成功').first().waitFor()
    await page.getByText(/^流程运行 /).waitFor()
    if (!Number(process.env.MATRESTRA_SCENE_REPLAY)) await sceneDirectory(browser, admin, page, url)
    await finish()
    console.log('flows scene editor, pinned entry, graph result, disabled history and no device requests passed')
  },run => run('setup-code'),'flows')
}

const browser = await launch()
try {
  await exercise(browser, { iot, flows })
  if (!process.env.MATRESTRA_SCENE_REPLAY && !process.env.MATRESTRA_SCENE_PATH) await definitionSaves(browser)
} finally { await browser.close() }
