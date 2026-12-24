import assert from 'node:assert/strict'
import { clientProject } from './client-fixture.mjs'
import { registrarPoints, sensor, sensorModules, sensorSchema } from './sensor-fixture.mjs'

// One conference room in the packaged browser test uses the same roles and
// brightness limits as room-01 in the ten-room, clock-controlled host test.
export async function lightingRoom(browser, url, code, runtime, port) {
  const base = await clientProject(browser, url, code, {
    modules: [...sensorModules.filter(id => id !== 'catalog'), 'actions', 'batches'],
    issuer: [...registrarPoints, 'nodes.manage','catalog.read','projects.link','projects.inspect','projects.control',
      'projects.automate','telemetry.read','actions.read','actions.run','batches.read','batches.run','scenes.observe'],
    viewer: ['scenes.observe'],
  })
  const { owner, designer, person, save, post, graph, environment } = base
  let { project } = base
  const brightness = { key:'brightness',type:'integer',required:true,unit:'%',minimum:0,maximum:100 }
  const schema = { properties:[sensorSchema.properties[1]],events:[],actions:[
    { key:'dim',risk:'normal',access:'free',confirm:'brightness',outputs:[],inputs:[brightness] },
  ] }
  const def = await post('nodes/types/publish',{definition:{name:'灯具',kind:'device',schema}})
  const lamp = name => sensor(owner,designer.password,runtime,url,def,name)
  const front = await lamp('主灯')
  const side = await lamp('一号辅灯')
  const offline = await post('nodes/save',{change:{action:'create',name:'二号辅灯',typeId:def.id,version:1,endpoints:[]}})
  const roles = [
    {key:'front',count:1,typeId:def.id,capability:1,fields:['property.brightness','action.dim']},
    {key:'side',count:2,typeId:def.id,capability:1,fields:['action.dim']},
  ]
  const bindings = []
  const area = (await post('projects/detail',{id:project.id})).environments[0]
  for (const [node,role] of [[front.node,roles[0]],[side.node,roles[1]],[offline,roles[1]]]) {
    project = await save('projects',{action:'link',projectId:project.id,revision:project.revision,
      environment,environmentRevision:area.revision,target:node.id,targetRevision:node.revision,fields:role.fields,entry:'scene'})
    const { references } = await post('projects/detail',{id:project.id})
    const link = references.find(r => r.resource.id === node.id)
    assert.ok(link)
    bindings.push({role:role.key,reference:link.id,target:node.id,targetRevision:node.revision,entry:link.entry})
  }
  const { template } = await save('scenes',{action:'template',template:{
    projectId:project.id,name:'灯光会议室',roles,inputs:[brightness],outputs:[],
  }})
  const { instance } = await save('scenes',{action:'bind',instance:{
    name:'东区一室',projectId:project.id,environment,templateId:template.id,templateVersion:template.version,bindings,
  }})
  const publish = (key,version,operation) => save('scenes',{action:'publish',operation:{
    ref:{instanceId:instance.id,key,version},source:'APP',bindingRevision:instance.revision,
    timeoutSeconds:60,concurrency:1,maxExpanded:16,inputs:[],outputs:[],...operation,
  }})
  const preset = (role,level) => ({end:'end',role,action:'dim',inputs:[{key:'brightness',literalJson:String(level)}]})
  await publish('meeting',1,{name:'会议模式',kind:'flow',entry:'start',graphId:graph.id,graphVersion:1,
    effects:[preset('front',65),preset('side',30)]})
  for (const version of [1,2]) {
    await publish('dim',version,{name:'单次调光',kind:'action',entry:'dim',inputs:[brightness],
      effects:[{role:'front',action:'dim',inputs:[{key:'brightness',from:'brightness'}]}]})
  }
  const redirectUri = 'http://127.0.0.1:'+port+'/tablet/callback'
  const registration = {name:'东区平板',kind:'public',redirectUri}
  const registered = await save('clients',{action:'register',registration})
  const {application} = await save('clients',{action:'enable',appId:registered.application.id,revision:registered.application.revision})
  const app = {appId:application.id,revision:application.revision}
  const scope = {
    memberId:person.id,projectId:project.id,instanceId:instance.id,bindingRevision:instance.revision,
    operations:[{key:'meeting',version:1,inputs:[],outputs:[]},{key:'dim',version:2,inputs:[{...brightness,maximum:70}],outputs:[]}],
    properties:[{role:'front',field:'property.brightness'}],events:[],expiresAt:Date.now()+3600000,
    ratePerMinute:10,quota:50,timeoutSeconds:45,
  }
  const {grant} = await save('clients',{action:'grant',...app,scope})
  const history = async () => (await post('scenes/history',{instanceId:instance.id})).items
  const revoke = () => save('clients',{action:'revoke',...app,grantId:grant.id})
  const config = {origin:url,appId:app.appId,grantId:grant.id,port,instance:instance.id,room:instance.name}
  await front.report('brightness',0)
  return { ...base,front,side,history,revoke,config }
}
