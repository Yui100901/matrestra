// TestServiceRuntimeConsole serves the real project, log, Docker and proof
// endpoints on loopback. System unit inventory is substituted in the last step.
import assert from 'node:assert/strict'
import { launch } from './runtime.mjs'
import { acknowledge, api, button, choose, field, noOverflow, settledDialog, text } from './live.mjs'

const { TEST_CONTAINER_URL:url, TEST_CONTAINER_LOGIN:password, TEST_SERVICE_PROJECT:project, TEST_SERVICE_TARGET:deployment } = process.env
assert.ok(url && new URL(url).hostname==='127.0.0.1' && password && project && deployment)
const browser = await launch()
try {
  const page = await browser.newPage({viewport:{width:1440,height:900}})
  page.setDefaultTimeout(15000)
  const errors = []
  page.on('pageerror',err=>errors.push(err.name))
  const requests = []
  page.on('request',r=>{
    if (/\/(containers\/(inventory|preview|review|apply)|ssh\/services)$/.test(r.url())) requests.push(new URL(r.url()).pathname)
  })
  await api(page,url,'login',{space:'east',handle:'integrator',password})
  const { targets } = await api(page,url,'delivery/targets',{id:project})
  const host = targets.find(t=>t.id===deployment)
  assert.equal(host.stage,'production')
  const services = url+'/console/projects?'+new URLSearchParams({project,tab:'delivery',panel:'services'})
  await page.goto(services)
  const instance = text(page,'生产').locator('../..').filter({has:button(page,'设置自动日志')})
  await button(instance,'设置自动日志').click()
  await field(page,'日志匹配名称').fill('app')
  await choose(page,'日志留存','留存 7 天')
  await button(page,'预览采集设置').click()
  const [saved] = await Promise.all([
    page.waitForResponse(r=>r.url().endsWith('/api/v1/logs/apply')),acknowledge(page,'/logs/review'),
  ])
  const source = await saved.json()
  assert.equal(source.deploymentId,deployment)
  assert.equal(source.selector,'name:app')
  assert.ok(source.follow)
  assert.equal(source.retentionDays,7)
  // The follower must collect even though no log viewer has been opened.
  await text(page,'采集正常').waitFor({timeout:30000})
  await button(page,'合并日志').click()
  const merged = await settledDialog(page,{name:/合并日志 · /})
  const lines = merged.getByRole('region',{name:'服务合并日志内容'})
  await lines.getByText('started',{exact:true}).first().waitFor()
  await lines.getByText('[已脱敏]',{exact:true}).first().waitFor()
  assert.ok(!(await lines.innerText()).includes('password'))
  await choose(page,'日志查询范围','留存历史')
  await lines.getByText('started',{exact:true}).first().waitFor()
  await field(merged,'合并日志关键词').fill('STARTED')
  await Promise.all([page.waitForResponse(r=>r.url().endsWith('/logs/service-timeline')),button(merged,'查询日志').click()])
  await lines.getByText('started',{exact:true}).first().waitFor()
  assert.equal(await lines.getByText('[已脱敏]',{exact:true}).count(),0)
  await merged.locator('.ant-modal-close').click()
  await merged.waitFor({state:'hidden'})
  const history = page.getByRole('link',{name:'历史日志',exact:true})
  const path = new URL(await history.getAttribute('href'),url)
  assert.equal(path.searchParams.get('source'),source.id)
  const events=[]
  page.on('request',r=>{ if (/\/logs\/(history|open|poll)$/.test(r.url())) events.push(new URL(r.url()).pathname) })
  await history.click()
  const historical=page.getByRole('region',{name:'历史脱敏记录'})
  await historical.getByText('started',{exact:true}).first().waitFor()
  await historical.getByText('[已脱敏]',{exact:true}).first().waitFor()
  assert.ok(!(await historical.innerText()).includes('password'))
  await field(page,'历史关键词').fill('STARTED')
  await Promise.all([page.waitForResponse(r=>r.url().endsWith('/logs/history')),button(page,'查询历史').click()])
  await historical.getByText('started',{exact:true}).first().waitFor()
  assert.equal(await historical.getByText('[已脱敏]',{exact:true}).count(),0)
  assert.deepEqual(events,['/api/v1/logs/history','/api/v1/logs/history'])
  await noOverflow(page)
  await page.goto(services)
  await button(page,'状态与操作').waitFor()
  assert.deepEqual(requests,[])
  await button(page,'状态与操作').click()
  const runtime = await settledDialog(page,{name:'服务状态 · app'})
  await text(runtime,'运行中').waitFor()
  await text(runtime,'健康').waitFor()
  const destination = async (dialog,label) => new URL(await dialog.getByRole('link',{name:label,exact:true}).getAttribute('href'),url).searchParams
  const logs = await destination(runtime,'查看日志')
  assert.equal(logs.get('source'),source.id)
  assert.equal(logs.get('open'),'1')
  const locate = await destination(runtime,'定位容器')
  assert.equal(locate.get('project'),project)
  assert.equal(locate.get('target'),deployment)
  assert.equal(locate.get('container'),'c'.repeat(64))
  assert.deepEqual(requests,['/api/v1/containers/inventory'])
  await noOverflow(page)
  const openLink = async label => {
    const [tab] = await Promise.all([page.waitForEvent('popup'),runtime.getByRole('link',{name:label,exact:true}).click()])
    tab.setDefaultTimeout(15000)
    return tab
  }
  const logTab = await openLink('查看日志')
  const records = logTab.getByRole('region',{name:'脱敏记录'})
  await records.getByText(/started/).first().waitFor()
  await records.getByText(/已脱敏/).first().waitFor()
  assert.ok(!(await records.innerText()).includes('password=private'))
  await logTab.close()
  const containerTab = await openLink('定位容器')
  await button(containerTab,'全部容器').waitFor()
  await containerTab.getByRole('article',{name:'app',exact:true}).getByText(/重启 0 次/).waitFor()
  await containerTab.close()
  const [plan] = await Promise.all([
    page.waitForResponse(r=>r.url().endsWith('/api/v1/containers/preview')),button(runtime,'重启').click(),
  ])
  assert.equal(plan.status(),200)
  assert.deepEqual(plan.request().postDataJSON().location,{
    sourceId:source.id,sourceRevision:source.revision,projectId:project,deploymentId:deployment,
    deploymentRevision:host.revision,name:'app',
  })
  const proof = await settledDialog(page,{name:'重启容器'})
  await field(proof,'当前登录密码').fill(password)
  await button(proof,'验证身份').click()
  await button(proof,'确认执行').waitFor()
  assert.equal(requests.filter(v=>v.endsWith('/apply')).length,0)
  const [write] = await Promise.all([
    page.waitForResponse(r=>r.url().endsWith('/api/v1/containers/apply')),button(proof,'确认执行').click(),
  ])
  assert.equal(write.status(),200)
  const accepted = await write.json()
  assert.equal(accepted.containerId,'c'.repeat(64))
  assert.equal(accepted.state,'queued')
  assert.equal(requests.filter(v=>v.endsWith('/apply')).length,1)
  await text(runtime,'已排队').waitFor()
  await noOverflow(page)

  // An unrelated unit with the requested name in its description must never
  // be selected. A read-only listing cannot present a restart button.
  const journal = {...source,kind:'journal',target:host.machine.target,selector:'orders.service',
    id:'test-journal',canManage:false,available:true,collectionState:'ok'}
  await page.route('**/api/v1/logs',r=>r.fulfill({json:{items:[journal],kinds:['journal']}}))
  const units = [{unit:'other.service',description:'orders.service',active:'active',sub:'running'}]
  await page.route('**/api/v1/ssh/services',r=>r.fulfill({json:{items:units,canControl:false}}))
  await page.goto(services)
  await button(page,'状态与操作').click()
  const panel = await settledDialog(page,{name:'服务状态 · orders.service'})
  await panel.getByText(/指定系统服务不存在或未加载/).waitFor()
  assert.equal(await button(panel,'重启').count(),0)
  units.push({unit:'orders.service',description:'Orders API',active:'active',sub:'running'})
  await button(panel,'刷新状态').click()
  await text(panel,'Orders API').waitFor()
  const service = await destination(panel,'定位系统服务')
  assert.equal(service.get('server'),host.machine.target)
  assert.equal(service.get('tab'),'systemd')
  assert.equal(service.get('unit'),'orders.service')
  assert.equal(await button(panel,'重启').count(),0)
  assert.equal(await button(panel,'停止').count(),0)
  await noOverflow(page)
  assert.deepEqual(errors,[])
} finally {
  await browser.close()
}
