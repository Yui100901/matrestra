import assert from 'node:assert/strict'
import { join } from 'node:path'
import { addresses, launch, recordBuild, withHost } from './runtime.mjs'
import { button, noOverflow, text } from './live.mjs'
import { withTablet } from './control-process.mjs'
import { checkDeviceModules } from './sensor-fixture.mjs'
import { lightingRoom } from './room-fixture.mjs'
import { checkRoles } from './scene-effect-roles.mjs'

async function receive(lamp, brightness) {
  const {command} = await lamp.call('action',{mode:'pull'})
  assert.equal(command?.inputs.brightness,brightness)
  const {operationId,generation,target,attempt} = command
  const ref = {operationId,generation,target,attempt}
  await lamp.call('action',{mode:'received',received:ref})
  assert.deepEqual(await lamp.call('action',{mode:'pull'}),{})
  return async () => {
    await lamp.call('action',{mode:'result',result:{...ref,outcome:'succeeded',outputs:{}}})
    await lamp.report('brightness',brightness)
  }
}

async function exercise(browser,tag,url,code,runtime) {
  const [address] = await addresses(1)
  const port = Number(address.split(':').at(-1))
  const room = await lightingRoom(browser,url,code,runtime,port)
  const {visitor:page,owner,admin,config,front,side,history,revoke,person} = room
  await checkDeviceModules(admin,url,tag,'actions','batches','projects','engine','scenes','clients')
  const errors = []
  page.on('pageerror',err => errors.push(err.name))
  await withTablet(runtime.root,config,async (launch,bin) => {
    recordBuild(tag,runtime,bin)
    await page.goto(launch)
    await button(page,'前往授权').click()
    await text(page,'东区平板').waitFor()
    await button(page,'同意并返回应用').click()
    await text(page,'授权成功').waitFor()
    await text(page,'0%').waitFor()
    const meeting = button(page,'启动会议模式')
    const dim = button(page,'应用亮度')
    const level = page.locator('#level')
    const latest = page.locator('#progress')
    const current = state => latest.locator('[data-state="'+state+'"]').waitFor()
    const target = role => latest.locator('[data-target="'+role+'"]')
    const id = () => latest.locator('code').textContent()
    assert.equal(await level.getAttribute('max'),'70')
    assert.equal(await level.getAttribute('min'),'0')
    assert.equal(await level.inputValue(),'0')
    await text(page,'主灯 · v2').waitFor()
    assert.equal(new URL(page.url()).pathname,'/tablet/')
    const body = await page.content()
    for (const value of ['ctrl_',front.node.id,side.node.id,config.grantId,person.id,person.password]) {
      assert.ok(!body.includes(value),'private data in tablet')
    }
    await noOverflow(page)
    const nonce = await page.locator('.scene [name=nonce]').getAttribute('value')
    const origin = new URL(launch).origin
    const direct = async form => {
      const response = await page.request.post(origin+'/tablet/invoke',{form,headers:{Origin:origin},maxRedirects:0})
      assert.equal(response.status(),409,'edited or stale form')
    }
    await direct({nonce,action:'dim',brightness:'71'})
    await direct({nonce,action:'meeting',target:'other'})
    await direct({nonce,action:'hot'})
    assert.equal((await history()).length,0)
    await meeting.click()
    await current('running')
    const meetingID = await id()
    assert.ok(meetingID && await dim.isDisabled() && await meeting.isDisabled())
    await direct({nonce,action:'meeting'})
    const finishFront = await receive(front,65)
    const finishSide = await receive(side,30)
    await finishFront()
    // Hold the second receipt until an actual automatic refresh shows
    // independent delivery, confirmation and offline status at once.
    await target('front-1').getByText(/属性已确认/).waitFor()
    await target('side-1').getByText('设备已接收').waitFor()
    await target('side-2').getByText('设备离线').waitFor()
    await noOverflow(page)
    await finishSide()
    await current('partial')
    assert.equal(await level.inputValue(),'65')
    assert.equal(await id(),meetingID)
    await target('side-1').getByText(/属性已确认/).waitFor()
    await target('side-2').getByText('已跳过').waitFor()
    await noOverflow(page)
    await direct({nonce,action:'meeting'})
    assert.equal((await history()).length,1)
    await page.setViewportSize({width:1024,height:780})
    await noOverflow(page)
    if (process.env.MATRESTRA_ROOM_SHOTS) {
      await page.screenshot({path:join(process.env.MATRESTRA_ROOM_SHOTS,tag+'-tablet.png'),fullPage:true})
    }
    await level.fill('71')
    assert.ok(!await level.evaluate(el => el.validity.valid))
    await level.fill('62')
    assert.equal(await page.locator('#slider').inputValue(),'62')
    await dim.click()
    await current('running')
    const dimID = await id()
    assert.notEqual(meetingID,dimID)
    const finish = await receive(front,62)
    await finish()
    await current('success')
    await text(page,'62%').waitFor()
    assert.equal(await level.inputValue(),'62')
    await page.locator('summary').click()
    await page.locator('details').getByText('设备离线').waitFor()
    await page.setViewportSize({width:320,height:850})
    await noOverflow(page)
    if (process.env.MATRESTRA_ROOM_SHOTS) {
      await page.screenshot({path:join(process.env.MATRESTRA_ROOM_SHOTS,tag+'-narrow.png'),fullPage:true})
    }
    const [single,group] = await history()
    assert.deepEqual([single.id,group.id,single.calls[0].operation.version],[dimID,meetingID,2])
    assert.deepEqual([group.appId,group.subject,group.source,group.state],[config.appId,person.id,'APP','partial'])
    const run = group.calls[0]
    assert.ok(run.runId && run.targets[0].id && run.targets[1].id)
    console.log(tag,'app',config.appId,'grant',config.grantId,'subject',person.id,'meeting',meetingID,
      'run',run.runId,'receipts',run.targets[0].id,run.targets[1].id,'dim',dimID)
    await meeting.click()
    await current('running')
    await revoke()
    await text(page,'授权已失效，请重新授权。').waitFor()
    assert.equal(await meeting.count(),0)
    assert.ok(!(await page.content()).includes(meetingID))
    assert.deepEqual(await front.call('action',{mode:'pull'}),{})
    assert.deepEqual(await side.call('action',{mode:'pull'}),{})
    await noOverflow(page)
    assert.deepEqual(errors,[])
  })
  if (tag === 'rooms') await checkRoles(room, url)
  await Promise.all([page.close(),owner.close(),admin.close()])
  console.log(tag,'tablet PKCE, delayed and offline results, dim v2, rejected replay and revocation passed')
}

const browser = await launch()
try {
  for (const tag of ['rooms','complete']) {
    await withHost('dist-'+tag,(...args) => exercise(browser,tag,...args),run => run('setup-code'),tag,{devices:true})
  }
} finally {
  await browser.close()
}
