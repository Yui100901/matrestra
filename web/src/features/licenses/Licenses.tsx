import { newRequestId } from '../../api/requestId'
import { useEffect, useState } from 'react'
import { Alert, Button, ConfigProvider, Select } from 'antd'
import { Failure, reason, type Client } from '../../api/client'
import type { IssuedKey, LicenseChange, LicenseDetail, LicenseImpact, LicensePage, LicenseQuery, LicenseResult, Product } from '../../api/generated'
import { targetParam } from '../../patterns/targetParam'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
import NextStep from '../../patterns/NextStep'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { useRead } from '../../patterns/useRead'
import { Details } from '../../patterns/Review'
import Sensitive from '../../patterns/Sensitive'
import { LoadState, PageHeader } from '../../ui'
import type { Context } from '../account/Workspace'
import Editor from './Editor'
import PolicySetup from './PolicySetup'
import Listing from './Listing'
import { useSeats } from './useSeats'
import LicenseRecord, { Issued } from './Record'
import { initialTerm, requiredUnit, snapshot, summary, term, titles, warning } from './policy'
import s from '../../patterns/Fields.module.css'

export default function Licenses({ account, client }: Context) {
  const caps = useRead(client, 'capabilities')
  const readable = account.scoped.includes('products.read')
  const create = account.permissions.includes('products.create')
  const products = useRead(client, 'productList', readable)
  const reload = () => Promise.all([caps.reload(), products.reload()])
  const { params, replaceQuery } = useNavigation()
  const product = targetParam(params, 'product')
  const license = targetParam(params, 'license')
  const selected = license === null || license && !product ? null : product
  function select(id: string) {
    replaceQuery(q => {
      q.delete('license')
      if (id) q.set('product', id)
      else q.delete('product')
    })
  }
  const allowed = caps.data?.objects.filter(o => o.module === 'licenses' && o.actions.includes('licenses.read'))
  const rows = new Map(products.data?.map(p => [p.id, p]))
  const target = selected ? allowed?.find(o => o.id === selected) : undefined
  return <div className={s.stack}>
    <PageHeader title="商业许可" description="按产品核对订阅期限、安装绑定、并发席位和最近变更。"
      actions={(!allowed?.length || selected === null || !!selected && !target) && <Button onClick={() => void reload()}>刷新状态</Button>} />
    {caps.error && <LoadState state="error" retry={() => void caps.reload()} />}
    {products.error && <Alert type="warning" showIcon title={products.error} />}
    {selected === null ? <Alert type="warning" title="许可链接不明确，请重新选择产品。"
      action={<Button onClick={() => select('')}>返回获准产品</Button>} /> :
      !allowed ? !caps.error && <LoadState state="loading" /> : !allowed.length && !selected ?
      readable && !products.data ? !products.error && <LoadState state="loading" /> :
      create && !products.data?.length ? <NextStep kind="required"
        message="许可按产品签发。请先在「产品与版本」创建产品，再回到这里刷新状态。已有产品时，请核对该产品的许可读取权限。"
        action={<PageLink to="products" label="前往产品与版本" />} /> :
        <NextStep kind="readonly" message="当前没有可查看许可的产品。请联系管理员核对产品范围和许可读取权限。"
          action={<><PageLink to="capabilities" label="核对我的权限" />
            {create && <PageLink to="products" label="前往产品与版本" />}</>} /> :
      !!selected && !target ? <>
        <LoadState state="forbidden" />
        <Button onClick={() => select('')}>返回获准产品</Button>
      </> :
      <ProductLicenses key={(target?.id ?? '') + '/' + target?.actions.includes('licenses.issue')} client={client} productId={target?.id ?? ''} product={target && rows.get(target.id)}
        checking={readable && !products.data && !products.error}
        canConfigure={!!target && !!caps.data?.objects.some(o => o.module === 'products' && o.id === target.id && o.actions.includes('products.policy'))}
        rights={target?.actions ?? []} canIssue={allowed.some(o => o.actions.includes('licenses.issue'))}
        options={allowed.map(o => ({ value: o.id, label: rows.get(o.id)?.name ?? o.id }))}
        select={select} reload={reload} />}
  </div>
}

type Props = {
  client: Client
  productId: string
  product?: Product
  checking: boolean
  canConfigure: boolean
  rights: string[]
  canIssue: boolean
  options: { value: string; label: string }[]
  select: (id: string) => void
  reload: () => Promise<unknown>
}
type Plan = { change: LicenseChange; impact: LicenseImpact }

function ProductLicenses({ client, productId, product, checking, canConfigure, rights, canIssue, options, select, reload }: Props) {
  const { memory, params, navigate, returnPath, replaceQuery, localReturn } = useNavigation()
  const id = targetParam(params, 'license') ?? ''
  const fromList = !!id && returnPath === '/console/licenses'
  useEffect(() => {
    if (fromList) localReturn(true)
    return () => localReturn(false)
  }, [fromList, localReturn])
  const [query, search] = useState<LicenseQuery>(() => {
    const saved = memory.filters?.licenseList
    return saved?.productId === productId ?
      { ...saved, allProducts: !productId, match: memory.filters?.keyword ?? '', limit: 20 } :
      { productId, allProducts: !productId, archived: false, match: '', state: '', limit: 20, offset: 0 }
  })
  const [page, list] = useState<LicensePage>()
  const [detail, display] = useState<LicenseDetail>()
  const [failure, fail] = useState('')
  const [epoch, bump] = useState(0)
  const [draft, edit] = useState<LicenseChange>()
  // Only unsigned terms and count stay in this product view. Never retain
  // a proof, an uncertain request, a key or a cutover attestation here.
  const [parked, park] = useState<Pick<LicenseChange, 'count' | 'terms'>>()
  const [configuring, configure] = useState(false)
  const [uncertain, reconcile] = useState(false)
  const [plan, review] = useState<Plan>()
  const [excess, block] = useState<string[]>([])
  const [keys, reveal] = useState<IssuedKey[]>([])
  const [notice, announce] = useState('')
  const [emptyBatch, setEmptyBatch] = useState(false)
  const { run, busy, error, clear } = useAction()
  useSeats(client, draft || plan || busy ? undefined : detail, display, fail)
  const discard = useDraft(!!draft || !!plan || !!parked || keys.length > 0, parked && !draft ? leaveTerms : undefined)
  function leaveTerms(proceed: () => void) {
    discard(proceed, '离开许可清单将清除暂存条款，尚未签发任何密钥。', '清除并离开')
  }
  useListPosition(memory, !!page, id ? undefined : { keyword: query.match, licenseList: {
    productId, archived: query.archived, overview: query.overview, state: query.state, offset: query.offset,
  } })

  useEffect(() => {
    let live = true
    fail('')
    list(undefined)
    display(undefined)
    const timer = window.setTimeout(() => {
      const task = id ? client.call('licenseDetail', { id, productId }).then(v => {
        if (!live) return
        if (v.license.id !== id || v.license.productId !== productId) fail('当前许可不可用，请核对产品与许可编号。')
        else display(v)
      }) :
        client.call('licenseSearch', query).then(v => {
          if (!live) return
          if (query.offset > 0 && query.offset >= v.total) {
            search({ ...query, offset: Math.max(0, Math.ceil(v.total / query.limit) - 1) * query.limit })
          } else list(v)
        })
      void task.catch(err => { if (live && !client.signal.aborted) fail(reason(err)) })
    }, id || !query.match ? 0 : 180)
    return () => { live = false; window.clearTimeout(timer) }
  }, [client, id, productId, query, epoch])

  function open(next: string) {
    clear()
    display(undefined)
    list(undefined)
    replaceQuery(q => {
      if (next) q.set('license', next)
      else q.delete('license')
    })
    bump(n => n + 1)
  }
  function start(action: string, bindingId?: string) {
    const v = detail?.license
    clear()
    announce('')
    setEmptyBatch(false)
    block([])
    const c: LicenseChange = { action, requestId: newRequestId(), productId, id: v?.id ?? '', revision: v?.revision ?? 0 }
    if (action === 'issue') {
      c.count = parked?.count ?? 1
      c.terms = parked?.terms ?? { durationSeconds: initialTerm, bindingLimit: 1, seatLimit: 1, entitlements: [] }
    }
    if (bindingId) c.bindingId = bindingId
    if (action === 'limits' && v) c.limits = { bindingLimit: v.terms.bindingLimit, seatLimit: v.terms.seatLimit }
    if (action === 'entitlements' && v) c.entitlements = v.terms.entitlements
    if (action === 'renew' || action === 'shorten') {
      if (requiredUnit(v) === 'months') c.months = 1
      else c.seconds = 3600
    }
    if (action === 'cleanup') c.before = Date.now()
    if (['issue', 'renew', 'shorten', 'transfer', 'limits', 'entitlements', 'archive_batch'].includes(action)) edit(c)
    else preview(c)
  }
  function finish(c: LicenseChange, r: LicenseResult) {
    reconcile(false)
    edit(undefined)
    if (c.action === 'issue') park(undefined)
    if (r.keys?.length) reveal(r.keys)
    announce(r.repeated ? '已核对原回执，未重复执行。许可标识 ' + r.ids.join('、') :
      titles[c.action] + '成功 · ' + (c.action === 'issue' || c.action === 'archive_batch' ? r.ids.length + ' 份' : '修订 ' + r.revision))
    if (['archive', 'archive_batch', 'unarchive', 'cleanup', 'issue'].includes(c.action)) {
      search({ ...query, overview: false, archived: ['archive', 'archive_batch', 'cleanup'].includes(c.action), offset: 0, state: '', match: '' })
      open('')
    } else open(c.id)
  }
  // A lost response may still represent a committed operation. Keep the
  // original command immutable until its receipt has been checked.
  async function submit(c: LicenseChange, token: string) {
    try {
      finish(c, await client.call('licenseApply', { change: c, token }))
    } catch (err) {
      if (!(err instanceof Failure) || err.status >= 500) {
        edit(c)
        reconcile(true)
      }
      throw err
    }
  }
  function preview(c: LicenseChange) {
    setEmptyBatch(false)
    void run(async () => {
      const impact = await client.call('licensePreview', c).catch(err => {
        if (err instanceof Failure && err.status === 409) {
          reconcile(false)
          if (c.archiveBatch) edit({ ...c, requestId: newRequestId(), archiveBatch: undefined })
        }
        throw err
      })
      if (impact.repeated) {
        await submit(c, '')
      } else {
        reconcile(false)
        if (impact.overLimit.length) block(impact.overLimit)
        else if (c.action === 'archive_batch') {
          if (!impact.archiveBatch?.entries.length) setEmptyBatch(true)
          else review({ change: { ...c, archiveBatch: impact.archiveBatch }, impact })
        }
        else review({ change: c, impact })
      }
    })
  }

  async function unchanged({ change, impact }: Plan) {
    return snapshot(await client.call('licensePreview', change), change) === snapshot(impact, change)
  }

  function setup() {
    if (busy || !canConfigure || !product || !rights.includes('licenses.issue') || draft?.cutover || uncertain) return
    if (draft?.terms) {
      park({ count: draft.count, terms: draft.terms })
      edit(undefined)
    }
    clear()
    configure(true)
  }
  if (configuring) return <PolicySetup client={client} id={productId} done={async () => {
    await reload()
    if (client.signal.aborted) return
    configure(false)
    start('issue')
  }} />

  return <>
    <div className={s.fields}>
      <label className={s.field}>当前产品<Select aria-label="当前产品" value={productId} showSearch={{ optionFilterProp: 'label' }}
        options={[{ value: '', label: '全部获准产品' }, ...options]}
        disabled={busy || !!draft || !!plan || keys.length > 0}
        onChange={id => parked ? discard(() => select(id), '切换产品将清除暂存条款。', '清除并切换') : select(id)} /></label>
      {!draft && <div className={s.actions}>
        {id && <Button disabled={busy} onClick={() => {
          if (fromList) history.back()
          else { announce(''); open('') }
        }}>返回清单</Button>}
        {product && returnPath !== '/console/products' && <PageLink to="products" params={{ product: product.id }} label="查看产品" />}
        <Button disabled={busy} onClick={() => void run(async () => { await reload(); open(id) })}>刷新状态</Button>
        {!id && rights.includes('licenses.issue') && <Button type="primary" disabled={busy} onClick={() => start('issue')}>
          {parked ? '继续编辑条款' : '签发许可'}</Button>}
        {!id && !parked && productId && !query.archived && !query.overview && rights.includes('licenses.archive') &&
          <Button disabled={busy} onClick={() => start('archive_batch')}>批量归档</Button>}
      </div>}
    </div>
    {!productId && canIssue && <div className={s.muted}>选择产品后，点击「签发许可」生成订阅 Key。密钥仅在签发成功时显示一次。</div>}
    {parked && !draft && !id && <Alert showIcon type="info" title="条款已暂存，尚未签发"
      description={<div className={s.stack}>
        <span>{parked.terms && '每份 ' + term(parked.terms) + '。'}暂存内容仅在当前页面保留。离开、刷新或切换产品后清除。</span>
        <div className={s.actions}>
          {product && canConfigure && <Button disabled={busy} onClick={setup}>为本产品设置功能权益</Button>}
          <Button disabled={busy} onClick={() => discard(() => park(undefined), '清除后无法恢复暂存的条款。', '确认清除')}>清除暂存</Button>
        </div>
      </div>} />}
    {notice && <Alert showIcon type="success" title={notice} />}
    {emptyBatch && <Alert showIcon type="info" title="没有符合条件的许可，未执行归档。" />}
    {(failure || error) && <Alert showIcon type="error" title={failure || error} />}
    {excess.length > 0 && <Alert showIcon type="warning" title="绑定数超过新上限，请先明确解绑"
      description={'超限安装 ' + excess.join('、')} />}
    {draft && uncertain ? <Alert type="warning" showIcon title="执行结果尚未确认"
      description="请使用原请求核对回执。已提交的操作不会再次执行，签发密钥也不会重新显示。"
      action={<Button loading={busy} disabled={busy} aria-label="核对原请求" aria-busy={busy} onClick={() => preview(draft)}>核对原请求</Button>} /> :
      draft ? <ConfigProvider componentDisabled={busy}><Editor draft={draft} product={product} detail={detail} busy={busy}
        checking={checking} setup={canConfigure && product && !draft.cutover ? setup : undefined}
        park={() => {
          if (busy || !draft.terms || draft.cutover) return
          park({ count: draft.count, terms: draft.terms })
          clear()
          edit(undefined)
        }}
        edit={next => { clear(); block([]); setEmptyBatch(false); edit(next) }} check={() => preview(draft)}
        latest={() => void run(async () => { display(await client.call('licenseDetail', { id, productId })) })} /></ConfigProvider> :
      id ? detail ? <LicenseRecord client={client} data={detail} rights={rights} busy={busy} start={start} /> :
        !failure && <LoadState state="loading" /> :
        <Listing canIssue={rights.includes('licenses.issue')} query={query} data={page} busy={busy} failed={!!failure}
          labels={new Map(options.map(o => [o.value, o.label]))}
          open={v => navigate('/console/licenses?' + new URLSearchParams({ product: v.productId, license: v.id }))}
          update={fields => { list(undefined); search({ ...query, offset: 0, ...fields }) }} />}
    {plan && <Sensitive client={client} title={(plan.change.action === 'issue' ? '复核 · ' : '确认 · ') + titles[plan.change.action]}
      danger={warning(plan.change, plan.impact)} close={() => review(undefined)}
      unchanged={() => unchanged(plan)}
      {...(plan.change.action === 'issue'
        ? { verify: proof => client.call('licenseReview', { change: plan.change, proof }) }
        : { acknowledge: () => client.call('licenseReview', { change: plan.change }) })}
      submit={token => submit(plan.change, token)}>
      <Details values={summary(plan.change, plan.impact)} />
    </Sensitive>}
    {keys.length > 0 && <Issued values={keys} close={() => reveal([])} />}
  </>
}
