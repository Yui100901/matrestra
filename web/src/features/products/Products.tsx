import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Input } from 'antd'
import type { ProductChange, ProductDetail, ProductImpact } from '../../api/generated'
import { Failure, reason } from '../../api/client'
import { useNavigation } from '../../patterns/Navigation'
import { targetParam } from '../../patterns/targetParam'
import { useRead } from '../../patterns/useRead'
import CopyableID from '../../patterns/CopyableID'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { Details } from '../../patterns/Review'
import Sensitive from '../../patterns/Sensitive'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import { actions, directSave, states } from './policy'
import Overview from './Overview'
import Editor, { summary } from './Editor'
import s from '../../patterns/Fields.module.css'

type Plan = { change: ProductChange; impact: ProductImpact }
const warnings: Record<string, string> = {
  resume: '将重新开放符合当前版本和许可条件的安装。', restore: '将恢复该版本原发布顺序和准入资格。',
  cancel: '取消后该版本将退回草稿，到期时不会自动发布。',
  install: '设备将关联此已发布版本，使用功能仍须满足产品和许可条件。',
  upgrade: '此安装将改用目标版本，停用的安装将重新生效。',
  pause: '所有版本将暂停准入。', disable: '使用该版本的安装将不能通过准入。',
  deprecate: '废弃后此版本无法恢复。', minimum: '早于最低版本的安装将失去准入资格。',
  policy: '将整体替换功能策略，未声明的功能不可用。', uninstall: '当前安装将失效并解除目录引用。',
  schedule: '到期时重新验证发布权限。', publish: '发布后可用于安装。最低版本依据实际发布时间判断。',
}

export default function Products({ account, client }: Context) {
  const { params, replaceQuery } = useNavigation()
  const version = targetParam(params, 'version')
  const canRead = account.scoped.includes('products.read')
  const deviceRead = account.scoped.includes('identity.read')
  const list = useRead(client, 'productList', canRead)
  const caps = useRead(client, 'capabilities', canRead)
  const [detail, show] = useState<ProductDetail>()
  const [draft, edit] = useState<ProductChange>()
  const [plan, review] = useState<Plan>()
  const [query, search] = useState('')
  const [notice, announce] = useState<{ message: string; id: string }>()
  const [failure, fail] = useState('')
  const { busy, run, clear, error } = useAction()
  const devices = useRead(client, 'deviceList', deviceRead && draft?.action === 'install')
  useDraft(!!draft || !!plan)

  const sequence = useRef(0)
  // A live IAM change remounts this page. Keep only a stable product ID in
  // the link, then check its current scope again before rendering details.
  useEffect(() => {
    const id = targetParam(params, 'product')
    if (id === null || version === null || version && !id) fail('产品或版本链接不明确，请重新选择产品。')
    else if (canRead && id) void open(id)
    return () => { sequence.current++ }
  }, [client, canRead])

  const rights = caps.data?.objects.find(o => o.module === 'products' && o.id === detail?.product.id)?.actions ?? []
  const visible = list.data?.filter(p => [p.id, p.name].join(' ').toLowerCase().includes(query.trim().toLowerCase()))
  async function open(id: string, created = false) {
    fail('')
    const request = ++sequence.current
    try {
      const row = await client.call('productDetail', { id })
      if (request !== sequence.current) return
      if (row.product.id !== id) { fail('当前产品不可用。'); return }
      replaceQuery(q => {
        if (q.get('product') !== id) q.delete('version')
        q.set('product', id)
      })
      show(row)
    } catch (err) {
      if (request !== sequence.current) return
      show(undefined)
      // Space-wide creation does not grant read access to the new product.
      if (created && err instanceof Failure && err.status === 403) return
      fail(reason(err))
    }
  }
  async function refresh(id?: string, created = false) {
    clear()
    fail('')
    await Promise.all([list.reload(), caps.reload(), id && canRead ? open(id, created) : undefined])
  }
  async function save(change: ProductChange, token = '') {
    const created = change.action === 'create'
    const p = await client.call('productApply', { token, change }).catch(err => {
      if (!created || !(err instanceof Failure) || err.code !== 'conflict') throw err
      fail('产品名称已被占用，请换一个名称。')
    })
    if (!p) return
    edit(undefined)
    if (created) {
      search('')
      show(undefined)
      replaceQuery(q => { q.delete('product'); q.delete('version') })
    }
    announce({ message: actions[change.action] + '成功 · ' + p.name + ' · 修订 ' + p.revision, id: p.id })
    await refresh(p.id, created)
  }
  function submit(change: ProductChange) {
    void run(async () => {
      if (directSave(change.action)) return save({ ...change, name: change.name?.trim(), label: change.label?.trim() })
      review({ change, impact: await client.call('productPreview', change) })
    })
  }
  function start(action: string, values?: Partial<ProductChange>) {
    clear()
    announce(undefined)
    const p = action === 'create' ? undefined : detail?.product
    const c = { id: p?.id ?? '', revision: p?.revision ?? 0, action, features: [], ...values }
    if (['create', 'rename', 'policy', 'minimum', 'draft', 'schedule', 'install', 'upgrade'].includes(action)) edit(c)
    else submit(c)
  }
  const issue = error || failure || caps.error || list.error || devices.error
  return <div className={s.stack}>
    <PageHeader title="产品与版本" description="按产品管理发布顺序、功能访问和安装实例。发布版本不会执行项目部署。"
      actions={!draft && <>
        {detail && <Button disabled={busy} onClick={() => { sequence.current++; replaceQuery(q => { q.delete('product'); q.delete('version') }); show(undefined); announce(undefined); clear() }}>全部产品</Button>}
        <Button disabled={busy} onClick={() => void run(() => refresh(detail?.product.id))}>刷新状态</Button>
        {account.permissions.includes('products.create') && <Button type="primary" disabled={busy} onClick={() => start('create')}>新建产品</Button>}
      </>} />
    {notice && <Alert type="success" showIcon title={notice.message}
      description={!busy && !detail && <>产品标识 <CopyableID value={notice.id} label="复制产品编号" />，查看详情需有该产品的读取权限。</>} />}
    {issue && <Alert showIcon type="error" title={issue} />}
    {draft ? <Editor data={draft.action === 'create' ? undefined : detail} draft={draft} busy={busy} devices={devices.data}
      edit={value => { clear(); fail(''); edit(value) }} submit={() => submit(draft)}
      latest={() => void run(() => refresh(draft.id))} /> : detail ?
      <Overview data={detail} version={version ?? undefined} allVersions={() => replaceQuery(q => q.delete('version'))}
        deviceRead={deviceRead} rights={rights} busy={busy} start={start}
        canReadType={account.permissions.includes('nodes.types') || account.scoped.includes('nodes.types')}
        nodeClient={account.scoped.includes('nodes.read') ? client : undefined} /> :
      canRead ? <Panel title="产品清单">
        <Input allowClear value={query} aria-label="搜索产品" placeholder="按名称或产品标识搜索" onChange={e => search(e.target.value)} />
        {!visible ? !list.error && <LoadState state="loading" /> : !visible.length ? <LoadState state="empty" /> : visible.map(p =>
          <div key={p.id} className={s.row}>
            <div className={s.grow}><strong>{p.name}</strong><div><CopyableID value={p.id} label="复制产品编号" /></div></div>
            <span>{p.features.length} 项功能</span>
            <Status>{states[p.state]}</Status>
            <Button disabled={busy} onClick={() => void run(async () => { announce(undefined); await open(p.id) })}>产品详情</Button>
          </div>)}
      </Panel> : <div className={s.note}>可新建产品，查看与管理需另行分配产品范围。</div>}
    {plan && <Sensitive client={client} title={'复核 · ' + actions[plan.change.action]}
      danger={plan.impact.requiresProof ? '将扩大可用功能或放宽准入条件。请核对权益变更并验证身份。'
        : warnings[plan.change.action] ?? '请核对目标和变更范围。操作会记录审计。'}
      close={() => review(undefined)}
      {...(plan.impact.requiresProof
        ? { verify: proof => client.call('productReview', { change: plan.change, proof }) }
        : { acknowledge: () => client.call('productReview', { change: plan.change }),
            unchanged: async () => JSON.stringify(await client.call('productPreview', plan.change)) === JSON.stringify(plan.impact) })}
      submit={token => save(plan.change, token)}>
      <Details values={[...summary(detail, plan.change),
        ['产品修订', plan.change.revision + ' → ' + plan.impact.nextRevision],
        ['影响安装', plan.impact.affected.length ? plan.impact.affected.join('、') : plan.impact.restored?.length ? '仅恢复准入' : '无现有安装受影响'],
        ...plan.impact.restored?.length ? [['恢复准入的安装', plan.impact.restored.join('、')] as [string, string]] : []]} />
    </Sensitive>}
  </div>
}
