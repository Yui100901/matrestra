import assert from 'node:assert/strict'
import { createHash, randomBytes } from 'node:crypto'
import { once } from 'node:events'
import { createServer } from 'node:http'
import { launch, withHost } from './runtime.mjs'
import { api, assign, button, field, member, noOverflow, secret, text } from './live.mjs'
import { machineExample, withTablet } from './control-process.mjs'
import { clientFixture } from './client-fixture.mjs'

// A loopback receiver models a public client using a separate, system browser.
// No admin cookie, platform password or client secret enters the token request.
const browser = await launch()
const receiver = createServer((req, res) => {
  res.writeHead(200, { 'Cache-Control':'no-store', 'Content-Type':'text/plain', 'Referrer-Policy':'no-referrer' })
  res.end('Callback received')
})
try {
  receiver.listen(0, '127.0.0.1')
  await once(receiver, 'listening')
  const port = receiver.address().port
  const redirect = 'http://127.0.0.1:' + port + '/tablet/callback'
  await withHost('dist-flows', async (url, code, { root }) => {
    const { admin, visitor: page, person, scope, save } = await clientFixture(browser,url,code)
    const register = await save('clients',{ action:'register',registration:{name:'东区平板',kind:'public',redirectUri:redirect} })
    assert.equal(register.secret,'')
    const { application } = await save('clients',{action:'enable',appId:register.application.id,revision:register.application.revision})
    const { grant } = await save('clients',{action:'grant',appId:application.id,revision:application.revision,scope})
    const errors = []
    page.on('pageerror',e => errors.push(e.name))
    let login = true
    await page.context().clearCookies()
    function authorization() {
      const verifier = randomBytes(32).toString('base64url')
      const state = secret()
      const query = new URLSearchParams({client_id:application.id,response_type:'code',scope:grant.id,state,
        redirect_uri:redirect,code_challenge_method:'S256',code_challenge:createHash('sha256').update(verifier).digest('base64url')})
      return { verifier, state, address: url + '/open/v1/oauth/authorize?' + query }
    }
    for (const allow of [false,true]) {
      const { verifier, state, address } = authorization()
      await page.goto(address)
      if (login) {
        await field(page,'空间标识').fill('east')
        await field(page,'账号').fill('visitor')
        await field(page,'密码').fill(person.password)
        await button(page,'登录空间').click()
        login = false
      }
      await text(page,'确认应用授权').waitFor()
      await text(page,'东区平板').waitFor()
      await text(page,'西侧一室').waitFor()
      await text(page,'meeting · v1').waitFor()
      await text(page,redirect).waitFor()
      assert.equal(await page.getByRole('link',{name:'控制端应用'}).count(),0)
      assert.equal(await page.getByRole('navigation', { name: '功能导航' }).count(), 0)
      assert.equal(await button(page, '账号菜单').count(), 0)
      assert.equal(new URL(page.url()).pathname,'/console/authorize')
      await noOverflow(page)
      await Promise.all([
        page.waitForURL(u => u.origin+u.pathname === redirect),
        button(page,allow ? '同意并返回应用' : '拒绝授权').click(),
      ])
      const params = new URL(page.url()).searchParams
      assert.ok(params.get('state') === state)
      assert.equal(params.has('code'),allow)
      if (!allow) {
        assert.equal(params.get('error'),'access_denied')
        continue
      }
      const response = await fetch(url + '/open/v1/oauth/token',{method:'POST',body:new URLSearchParams({
        client_id:application.id,grant_type:'authorization_code',redirect_uri:redirect,
        code:params.get('code'),code_verifier:verifier})})
      assert.equal(response.status,200)
      const token = await response.json()
      assert.ok(token.access_token && !token.refresh_token && token.scope===grant.id)
      const result = await fetch(url + '/open/v1/oauth/revoke',{method:'POST',body:new URLSearchParams({
        client_id:application.id,token:token.access_token})})
      assert.equal(result.status,200)
    }
    await new Promise(resolve=>{ receiver.close(resolve); receiver.closeAllConnections() })
    await withTablet(root,{origin:url, appId:application.id, grantId:grant.id, port},async launchURL => {
      await page.goto(launchURL)
      assert.equal(new URL(page.url()).pathname,'/tablet/')
      assert.equal((await fetch(launchURL)).status,403,'one-use launch')
      const [start] = await Promise.all([
        page.waitForResponse(r=>new URL(r.url()).pathname==='/tablet/login'),
        button(page,'前往授权').click(),
      ])
      assert.equal(start.status(),303,'tablet login navigation')
      await text(page,'东区平板').waitFor()
      await button(page,'同意并返回应用').click()
      await text(page,'授权成功').waitFor()
      assert.ok(!page.url().includes('?') && !(await page.content()).includes('ctrl_'))
      await noOverflow(page)
      await button(page,'撤销本次会话').click()
      await text(page,'已撤销本次会话').waitFor()
    })
    const registrar = await browser.newPage()
    const operator = await member(admin,registrar,url,'registrar','登记员')
    await assign(admin,url,operator.id,'成员登记',['iam.members'])
    const machine = await api(registrar,url,'iam/members',{handle:'kiosk',displayName:'入口服务',kind:'application'})
    await assign(admin,url,machine.id,'机器入口',['projects.read','scenes.read','scenes.run'])
    const wall = await save('clients',{action:'register',registration:{name:'展厅',kind:'machine',machineId:machine.id}})
    const appId = wall.application.id
    const key = await save('clients',{action:'rotate',appId,revision:wall.application.revision})
    const active = await save('clients',{action:'enable',appId,revision:key.application.revision})
    const access = await save('clients',{action:'grant',appId,revision:active.application.revision,scope:{ ...scope,memberId:machine.id }})
    machineExample(root,{origin:url,appId,grantId:access.grant.id,secret:key.secret})
    // A visitor can approve a grant without seeing the clients menu. Stop
    // the module from a separate session while a valid prompt is on screen.
    await page.goto(authorization().address)
    await text(page, '东区平板').waitFor()
    await button(page, '同意并返回应用').waitFor()
    const bookmark = page.url()
    const requestId = new URL(bookmark).searchParams.get('request')
    assert.ok(requestId)
    const stop = await api(admin, url, 'modules/clients/preview', { enable: false })
    assert.ok(stop.token)
    await api(admin, url, 'modules/apply', { token: stop.token })
    async function closed(view) {
      await view.getByRole('link', { name: '返回个人安全' }).waitFor()
      assert.equal(await button(view, '同意并返回应用').count(), 0)
      assert.equal(await button(view, '拒绝授权').count(), 0)
      assert.equal(await view.getByRole('navigation', { name: '功能导航' }).count(), 0)
      await noOverflow(view)
    }
    await closed(page)
    await api(page, url, 'clients/consent', { requestId }, 403)
    await api(page, url, 'clients/decision', { requestId, allow: true }, 403)
    const copy = await browser.newPage({ storageState: await page.context().storageState(), viewport: page.viewportSize() })
    await copy.goto(bookmark)
    await closed(copy)
    await copy.close()
    console.log('Active and copied OAuth prompts closed on module deactivation')
    assert.deepEqual(errors,[])
    console.log('Public tablet and private machine examples exchanged and revoked scoped tokens')
    console.log('System-browser login, 320px scoped consent, deny and allow callbacks, PKCE exchange and revocation passed')
  },run=>run('setup-code'),'flows')
} finally {
  receiver.close()
  receiver.closeAllConnections()
  await browser.close()
}
