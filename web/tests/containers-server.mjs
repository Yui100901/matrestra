// Standalone Docker settings remain reachable before any project exists.
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, enable, member, noOverflow } from './live.mjs'
import { checkDockerFleet } from './containers-fleet.mjs'
import { checkImageTransfers } from './containers-transfers.mjs'

const browser = await launch()
try {
  await checkDockerFleet(browser)
  await checkImageTransfers(browser)
  await withHost('dist-containers', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({viewport:{width:360,height:820}})
    const errors=[]
    page.on('pageerror',e => errors.push(e.name))
    page.setDefaultTimeout(12000)
    await bootstrap(admin,url,code)
    await enable(admin,url,'catalog','nodes','vault','ssh','projects','engine','delivery','containers')
    const who = await member(admin,page,url,'docker-user','容器管理员')
    await assign(admin,url,who.id,'Docker 管理',['nodes.read','nodes.types','nodes.create','ssh.read','containers.read','containers.bind'])
    const node = await api(page,url,'nodes/servers/save',{requestId:randomUUID(),
      change:{action:'create',id:'',revision:0,name:'isolated-server',typeId:'builtin.server',version:1,endpoints:[]},
      profile:{tags:[],description:'',revision:0}})
    const state = await api(page,url,'containers/server',{id:node.id})
    assert.equal(state.config.enabled,false)
    assert.equal(state.canBind,true)
    assert.equal(state.ready,false)
    await page.goto(url+'/console/servers?server='+node.id+'&tab=containers')
    await page.getByText('Docker 接入',{exact:true}).waitFor()
    await page.getByText('请先完成 SSH 接入，核对主机指纹和凭据授权。').waitFor()
    await noOverflow(page)
    assert.deepEqual(errors,[])
  }, run=>run('setup-code'),'containers')
}finally{await browser.close()}
