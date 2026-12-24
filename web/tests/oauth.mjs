import assert from 'node:assert/strict'
import { createHash, randomBytes } from 'node:crypto'
import { once } from 'node:events'
import { createServer } from 'node:http'
import { launch, withHost } from './runtime.mjs'
import { button, field, noOverflow, secret, text } from './live.mjs'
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
  const redirect = 'http://127.0.0.1:' + receiver.address().port + '/callback'
  await withHost('dist-flows', async (url, code) => {
    const { visitor: page, person, scope, save } = await clientFixture(browser,url,code)
    const register = await save('clients',{ action:'register',registration:{name:'东区平板',kind:'public',redirectUri:redirect} })
    assert.equal(register.secret,'')
    const { application } = await save('clients',{action:'enable',appId:register.application.id,revision:register.application.revision})
    const { grant } = await save('clients',{action:'grant',appId:application.id,revision:application.revision,scope})
    const errors = []
    page.on('pageerror',e => errors.push(e.name))
    let login = true
    await page.context().clearCookies()
    for (const allow of [false,true]) {
      const verifier = randomBytes(32).toString('base64url')
      const state = secret()
      const query = new URLSearchParams({client_id:application.id,response_type:'code',scope:grant.id,state,
        redirect_uri:redirect,code_challenge_method:'S256',code_challenge:createHash('sha256').update(verifier).digest('base64url')})
      await page.goto(url + '/open/v1/oauth/authorize?' + query)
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
    assert.deepEqual(errors,[])
    console.log('System-browser login, 320px scoped consent, deny and allow callbacks, PKCE exchange and revocation passed')
  },run=>run('setup-code'),'flows')
} finally {
  receiver.close()
  receiver.closeAllConnections()
  await browser.close()
}
