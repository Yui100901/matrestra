// Keep the U2/U3 fixtures synthetic, but gate editing and saving them with
// the same real IAM bindings as the production console. No local role switch.
import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { api, bootstrap, member, enable, button, text } from './live.mjs'
import { licenses, graph } from './flows.mjs'

const browser = await launch()
try {
  await withHost('dist-lab-full', async (url, code) => {
    const admin = await browser.newPage()
    const person = await browser.newPage({ hasTouch: true, viewport: { width: 320, height: 800 } })
    const errors = []
    person.on('pageerror', err => errors.push(err.name))
    person.setDefaultTimeout(20000)
    await bootstrap(admin, url, code)
    await enable(admin, url, 'notes')
    const user = await member(admin, person, url)
    const data = await api(admin, url, 'iam/authorization')
    const bind = async (duty, resource) => {
      const r = data.roles.find(r => r.builtin === duty)
      const scope = data.targets.find(t => t.scope.object === resource).scope
      return api(admin, url, 'iam/bindings', { memberId: user.id, roleId: r.id, roleRevision: r.revision,
        startsAt: 0, endsAt: 0, scopes: [scope] })
    }
    await bind('license_operator', 'beta')
    await person.goto(url + '/console/licenses?access=live')
    await text(person, '只读访问').waitFor()
    assert.ok(await button(person, '续期').first().isDisabled())
    await bind('license_operator', 'alpha')
    await licenses(person, url, true)
    const access = await bind('project_admin', 'alpha')
    await person.setViewportSize({ width: 1280, height: 860 })
    await graph(person, url, true)
    await api(admin, url, 'iam/bindings/revoke', { id: access.id, revision: access.revision })
    await text(person, '只读访问').waitFor()
    assert.ok(await button(person, '保存执行图').isDisabled())
    assert.deepEqual(errors, [])
    console.log('U2 and U3 with live IAM, wrong resource denial and active revocation passed')
  }, run => run('setup-code'), 'lab_full')
} finally {
  await browser.close()
}
