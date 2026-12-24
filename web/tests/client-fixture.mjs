import { api, assign, bootstrap, enable, member } from './live.mjs'
import { commands } from './commerce.mjs'

export async function clientProject(browser, url, code, { modules = [], issuer = [], viewer = [] } = {}) {
  const admin = await browser.newPage()
  const owner = await browser.newPage({ viewport: { width: 320, height: 850 } })
  const visitor = await browser.newPage({ viewport: { width: 320, height: 850 } })
  owner.setDefaultTimeout(15000)
  visitor.setDefaultTimeout(15000)
  await bootstrap(admin, url, code)
  await enable(admin, url, 'catalog', ...modules, 'projects', 'engine', 'scenes', 'clients')
  const designer = await member(admin, owner, url, 'manager', '项目管理员')
  const person = await member(admin, visitor, url, 'visitor', '会议访客')
  await assign(admin, url, designer.id, '应用授权人', ['projects.read','projects.create','projects.manage',
    'engine.read','engine.create','engine.edit','engine.publish','engine.run','engine.rules','scenes.read','scenes.define',
    'scenes.bind','scenes.publish','scenes.run','scenes.automate','scenes.share','clients.read','clients.create',
    'clients.grant','clients.manage','clients.keys',...issuer])
  await assign(admin, url, person.id, '会议室访客', ['projects.read','scenes.read','scenes.run',...viewer])
  const post = (path, body) => api(owner, url, path, body)
  const save = commands(owner, url, designer.password)
  const create = change => post('projects/apply',{change})
  let project = await create({ action: 'create', name: '总部' })
  project = await create({ action: 'environment', name: '体验区', projectId: project.id, revision: project.revision })
  const environment = (await post('projects/detail', { id: project.id })).environments[0].id
  const draft = { nodes: [{id:'start',type:'engine.start',version:1,sources:['APP']},{id:'end',type:'engine.end',version:1}], edges:[{from:'start',to:'end'}] }
  const graph = await post('engine/save', { name: '入场', draft })
  const { plan } = await post('engine/preview', { id:graph.id, revision:graph.revision, name:graph.name, draft })
  await post('engine/publish', { id:graph.id, revision:graph.revision, digest:plan.digest })
  return { admin, owner, visitor, designer, person, post, save, project, environment, graph }
}

export async function clientFixture(browser, url, code) {
  const { admin, owner, visitor, designer, person, post, save, project, environment, graph } = await clientProject(browser, url, code)
  const { template } = await save('scenes', { action:'template',template:{ name:'小会议室',projectId:project.id,roles:[],inputs:[],outputs:[] } })
  const { instance } = await save('scenes',{ action:'bind', instance:{ name:'西侧一室',projectId:project.id,environment,
    templateId:template.id,templateVersion:template.version,bindings:[] } })
  const ref = { instanceId:instance.id,key:'meeting',version:1 }
  await save('scenes',{ action:'publish',operation:{ name:'会议模式',ref,bindingRevision:1,kind:'flow',entry:'start',
    graphId:graph.id,graphVersion:1,source:'APP',timeoutSeconds:40,concurrency:1,maxExpanded:2,inputs:[],outputs:[] } })
  const scope = { memberId:person.id,projectId:project.id,instanceId:instance.id,bindingRevision:1,
    operations:[{key:ref.key,version:1,inputs:[],outputs:[]}],properties:[],events:[],
    expiresAt: Date.now()+3600000,ratePerMinute:5,quota:50,timeoutSeconds:30 }
  return { admin, owner, visitor, designer, person, scope, post, save, instance, project }
}
