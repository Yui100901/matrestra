import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { api, apply, assign, box, button, field, noOverflow, settledDialog, text, verify } from './live.mjs'
import { clientFixture } from './client-fixture.mjs'

const browser = await launch()
try {
  await withHost('dist-flows', async (url, code) => {
    const { admin, owner:page, visitor, person, designer, post, scope } = await clientFixture(browser,url,code)
    // Complete IAM changes before opening an editor. Policy updates refresh the active workspace.
    const machine = await api(admin,url,'iam/members',{ handle:'kiosk',displayName:'展厅终端',kind:'application' })
    await assign(admin,url,person.id,'授权观察员',['clients.read'])
    const click = name => button(page,name).click()
    const errors = []
    page.on('pageerror',e => errors.push(e.name))
    page.on('response',r => { if (r.status() >= 400) errors.push([new URL(r.url()).pathname,r.status()]) })
    async function modal(name) {
      await click(name)
      await settledDialog(page)
    }
    async function select(label,value) {
      const el = box(page,label)
      if (await el.getAttribute('aria-expanded')!=='true') await el.press('Enter')
      await page.locator('.ant-select-dropdown:visible').getByText(value,{exact:true}).last().click()
      if (await el.getAttribute('aria-expanded')==='true') await el.press('Escape')
    }
    async function preview(expected) {
      await noOverflow(page)
      const [res] = await Promise.all([page.waitForResponse(r => new URL(r.url()).pathname.endsWith('/clients/preview')),click('预览影响')])
      assert.equal(res.status(),200,'application preview')
      await field(page,'当前登录密码').waitFor()
      if (expected) await text(page,expected).waitFor()
      await noOverflow(page)
    }
    async function confirm(expected) {
      await preview(expected)
      await apply(page,designer.password)
    }
    await page.goto(url+'/console/clients')
    await modal('登记控制端应用')
    await field(page,'应用名称').fill('访客平板')
    await field(page,'固定回调地址').fill('com.example.meeting:/callback')
    await confirm()
    await text(page,'已登记应用，当前处于停用状态').waitFor()
    const {apps:[tablet]} = await post('clients/list',{})
    assert.ok(!tablet.hasKey && !tablet.enabled)
    await modal('启用应用')
    await confirm()
    await modal('授予实例范围')
    await field(page,'委托成员').fill(person.id)
    await select('授权项目','总部')
    await select('授权实例','西侧一室 · 修订 1')
    assert.ok(await button(page,'预览影响').isDisabled())
    await select('应用操作版本','会议模式 · meeting · v1')
    await field(page,'每分钟调用次数').fill('4')
    await field(page,'调用总配额').fill('25')
    await field(page,'超时秒数').fill('12')
    await confirm('meeting · v1')
    await text(page,'已授予实例范围').waitFor()
    await text(page,'已用 0 / 25').waitFor()
    await noOverflow(page)
    const {items:[g]} = await post('clients/grants',{appId:tablet.id})
    assert.equal(g.scope.instanceId,scope.instanceId)
    assert.deepEqual([g.scope.ratePerMinute,g.scope.quota,g.scope.timeoutSeconds],[4,25,12])
    await visitor.goto(url + '/console/clients')
    await text(visitor,'已用 0 / 25').waitFor()
    for (const name of ['停用应用','授予实例范围','撤销实例授权','登记控制端应用','轮换机器密钥']) {
      assert.equal(await button(visitor,name).count(),0)
    }
    await modal('撤销实例授权')
    await confirm('预计撤销 1 项授权 · 终止 0 个有效会话')
    await text(page,'已撤销实例授权').waitFor()
    await text(page,'已撤销').waitFor()
    await modal('登记控制端应用')
    await field(page,'应用名称').fill('入口服务')
    await page.getByRole('radio',{name:'服务端机器'}).check()
    await field(page,'机器成员').fill(machine.id)
    await confirm()
    await text(page,'启用前请先轮换机器密钥。').waitFor()
    assert.ok(await button(page,'启用应用').isDisabled())
    await modal('轮换机器密钥')
    await preview()
    const dialog = await verify(page,designer.password)
    await button(dialog,'确认执行').click()
    const value = await field(page,'新机器密钥').inputValue()
    assert.ok(value.length>=48)
    await noOverflow(page)
    await click('已保存并关闭')
    await field(page,'新机器密钥').waitFor({state:'detached'})
    const apps = await post('clients/list',{})
    assert.ok(!JSON.stringify(apps).includes(value))
    assert.ok(await page.evaluate(value => ![localStorage,sessionStorage].some(store=>JSON.stringify(store).includes(value)),value))
    await modal('启用应用')
    await confirm()
    await text(page,'当前密钥版本 1').waitFor()
    await modal('停用应用')
    await confirm()
    await text(page,'启用前请先轮换机器密钥。').waitFor()
    await noOverflow(page)
    assert.deepEqual(errors,[])
    console.log('320px app registration, least privilege view, versioned grant limits, revocation impact and one-time machine key passed')
  },run=>run('setup-code'),'flows')
} finally { await browser.close() }
