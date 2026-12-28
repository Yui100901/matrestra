import { ProjectLink } from './ProjectLink'
import GitSources from './GitSources'
import GitCredential from './GitCredential'
import GitConnection from './GitConnection'
import RepositoryBrowser from './RepositoryBrowser'
import { RepositoryCardRefs } from './RepositoryCheckout'
import { useQuery } from '../../patterns/useQuery'
import Capacity, { checkoutFailure } from './Capacity'
import { useNavigation } from '../../patterns/Navigation'
import NextStep from '../../patterns/NextStep'
import { DeliveryCheck } from './Prerequisites'
import { useEffect, useState } from 'react'
import { Alert, Button, Input, InputNumber, Select, Switch, Tag } from 'antd'
import type { Project, RepoImpact, RepoPage, RepoSet, RepoSpec } from '../../api/generated'
import { Client, reason } from '../../api/client'
import { LoadState, Panel } from '../../ui'
import Sensitive from '../../patterns/Sensitive'
import CopyableID from '../../patterns/CopyableID'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import s from '../../patterns/Fields.module.css'

const kinds: Record<string, string> = { branch: '分支', tag: 'Tag', sha: '完整 SHA' }
function empty(origin: string): RepoSpec {
  return { alias: '', origin, kind: 'branch', ref: 'main', directory: '', submodules: [], version: 0, credentialId: '', lfs: false }
}
type Row = { client: Client, value: RepoSpec, index: number, page: RepoPage, edit: (v: RepoSpec) => void, remove?: () => void, initial?: boolean }
function Repository({ client, value: r, index, page, edit, remove, initial }: Row) {
  const prefix = '仓库' + (index + 1)
  const update = (v: Partial<RepoSpec>) => edit({ ...r, ...v })
  const origins = page.origins.map(o => ({ value: o.name, label: o.name + ' · ' + o.repository + (o.ssh ? ' · SSH' : '') }))
  const source = page.origins.find(o => o.name === r.origin)
  const restricted = source?.private
  const saved = page.set.items.find(v => v.alias === r.alias && v.origin === r.origin && v.credentialId === r.credentialId && v.version === r.version)
  return <div className={s.stack}>
    <div className={s.actions}><strong>{prefix}</strong>
      <GitConnection client={client} page={page} item={r} choose={update} />
      {!initial && saved && <RepositoryBrowser client={client} compact page={page} item={saved} use={update} />}
      {remove && <Button danger onClick={remove}>移除仓库</Button>}</div>
    <div className={s.fields}>
      <label className={s.field}>稳定别名<Input aria-label={prefix + '别名'} placeholder="app" maxLength={40} value={r.alias} onChange={e => update({ alias: e.target.value })} /></label>
      <div className={s.field}>仓库来源<Select aria-label={prefix + '来源'} options={origins} value={r.origin || undefined} onChange={origin => update({ origin, credentialId: '', version: 0, lfs: false })} /></div>
      <div className={s.field}>引用类型<Select aria-label={prefix + '类型'} options={Object.entries(kinds).map(([value, label]) => ({ value, label }))} value={r.kind} onChange={kind => update({ kind })} /></div>
      <label className={s.field}>引用值<Input aria-label={prefix + '引用'} value={r.ref} onChange={e => update({ ref: e.target.value })} /></label>
      <label className={s.field}>检出目录<Input aria-label={prefix + '目录'} value={r.directory} placeholder="src/app" onChange={e => update({ directory: e.target.value })} /></label>
      {restricted && <>
        <GitCredential client={client} purpose="delivery" target={'git.' + r.origin} credentialId={r.credentialId} version={r.version} change={update} />
        {!initial && !source?.ssh && <>
          <label className={s.field}>凭据标识<Input value={r.credentialId} onChange={e => update({ credentialId: e.target.value })} /></label>
          <div className={s.field}>凭据版本<InputNumber min={1} precision={0} aria-label={prefix + '凭据版本'} value={r.version} onChange={v => update({ version: v || 0 })} /></div>
        </>}
        <div className={s.code}>{source?.ssh && 'SSH 私钥 · '}用途 delivery · 引用 job · 目标 git.{r.origin}</div>
      </>}
    </div>
    {!saved && page.canCheckout && <span className={s.muted}>{restricted && !r.credentialId ? '先选择本人凭据，再测试连接。' : '可先测试连接并选用分支或标签。'}保存仓库后可浏览文件与提交记录。</span>}
    <div className={s.actions}>{source?.ssh ? <span className={s.muted}>SSH 检出保留 Git LFS 指针，需展开大文件时请使用 HTTPS 来源。</span> :
      <>拉取 Git LFS<Switch aria-label={prefix + '启用 LFS'} checked={r.lfs} onChange={lfs => update({ lfs })} /></>}
      <Button onClick={() => update({ submodules: [...r.submodules, { path: '', origin: '' }] })}>添加子模块</Button>
    </div>
    {r.submodules.map((m, i) => <div className={s.fields} key={i}>
      <Input aria-label={prefix + '子模块目录' + (i + 1)} placeholder="子模块相对目录" value={m.path} onChange={e => update({ submodules: r.submodules.with(i, { ...m, path: e.target.value }) })} />
      <Select aria-label={prefix + '子模块来源' + (i + 1)} placeholder="已核准的来源" options={origins.filter(o => !page.origins.find(v => v.name === o.value)?.private)}
        value={m.origin || undefined} onChange={origin => update({ submodules: r.submodules.with(i, { ...m, origin }) })} />
      <Button onClick={() => update({ submodules: r.submodules.filter((_, j) => j !== i) })}>移除子模块</Button>
    </div>)}
  </div>
}

function SourceFacts({ item: v, label }: { item: RepoSpec, label: string }) {
  return <div className={s.note}>
    <strong>{label} · {v.alias}</strong> · {v.origin} · {kinds[v.kind]} {v.ref} → {v.directory}
    {v.lfs && ' · LFS'} {v.credentialId && ' · 凭据 ' + v.credentialId + ' v' + v.version}
    {v.submodules.map(m => <div key={m.path}>子模块 {m.path} · {m.origin}</div>)}
  </div>
}

// A chain adds one repository to the existing set. All other entries remain
// unchanged and participate in the same revision and impact checks.
function appendTo(page: RepoPage, name = ''): RepoSet {
  const item = empty(name || (page.origins.length === 1 ? page.origins[0]!.name : ''))
  if (item.origin) {
    let alias = item.origin
    for (let suffix = 2; page.set.items.some(v => v.alias === alias || v.directory.toLowerCase().split('/')[0] === alias); suffix++)
      alias = item.origin.slice(0, 32) + '_' + suffix
    item.alias = item.directory = alias
  }
  return { ...page.set, items: [...page.set.items, item] }
}

export default function Repositories({ client, project, alias, initial, append, cancel }: {
  client: Client; project: Project; alias: string; initial?: boolean; append?: (page: RepoPage) => void; cancel?: () => void
}) {
  const { replaceQuery } = useNavigation()
  const [page, set] = useState<RepoPage>()
  const [offset, move] = useState(0)
  const [lockId, search] = useState('')
  const exact = /^[A-Z2-7]{26}$/.test(lockId.trim()) ? lockId.trim() : ''
  const paging = !initial && (!!exact || !!offset || page?.locks.length === 50)
  const history = useQuery(client, 'repoHistory', { projectId: project.id, offset, id: exact }, paging, page?.locks[0]?.id)
  const locks = paging ? history.data?.items : page?.locks
  const [draft, edit] = useState<RepoSet>()
  const [review, confirm] = useState<{ set: RepoSet, impact: RepoImpact }>()
  const [failure, fail] = useState('')
  const [registered, report] = useState(false)
  const { busy, run, error, clear } = useAction()
  useDraft(!!draft)
  useEffect(() => {
    let active = true
    void client.call('repositories', { id: project.id }).then(v => {
      if (active) {
        set(v)
        if (append && v.canManage) edit(appendTo(v))
      }
    }, err => { if (active) fail(reason(err)) })
    return () => { active = false }
  }, [client, project.id, append])
  const reload = async () => {
    const next = await client.call('repositories', { id: project.id })
    move(0); search(''); set(next); history.reload()
    if (append && next.canManage) edit(appendTo(next))
  }
  const save = async (value: RepoSet, token?: string) => {
    const updated = await client.call('repoApply', { set: value, token })
    edit(undefined)
    if (append && page) {
      append({ ...page, set: updated, locks: [] })
      return
    }
    if (initial) report(true)
    set(current => current && { ...current, set: updated })
  }
  const prepare = (value: RepoSet) => run(async () => {
    if (value.revision) {
      const impact = await client.call('repoPreview', value)
      if (impact.requiresConfirmation) {
        confirm({ set: value, impact })
        return
      }
    }
    await save(value)
  })
  const back = cancel && <Button disabled={busy} onClick={cancel}>取消</Button>
  if (failure) return <Alert type="error" title={error || failure}
    action={<div className={s.actions}><Button loading={busy} onClick={() => void run(async () => { await reload(); fail('') })}>重试</Button>{back}</div>} />
  if (!page) return <><LoadState state="loading" />{back}</>
  if (initial && !page.canManage) return <Alert type="warning" title="当前项目的仓库配置权限已变更，请刷新项目。" action={back} />
  function selectReference(item: RepoSpec, value: Pick<RepoSpec, 'kind' | 'ref'>) {
    if (!page?.canManage) return
    clear()
    edit({ ...page.set, items: page.set.items.map(v => v.alias === item.alias ? { ...v, ...value } : v) })
    if (alias) replaceQuery(p => p.delete('repository'))
  }
  if (alias) {
    const item = page.set.projectId === project.id && page.set.items.find(v => v.alias === alias)
    return <Panel title="仓库详情" extra={<Button onClick={() => replaceQuery(p => p.delete('repository'))}>全部仓库</Button>}>
      {item ? <div className={s.stack}>
        <strong className={s.wrap}>{item.alias}</strong>
        <div className={s.wrap}>来源 {item.origin} · {kinds[item.kind]} {item.ref}</div>
        <div className={s.wrap}>检出目录 {item.directory} · 子模块 {item.submodules.length} 个</div>
        <div className={s.actions}>
          <RepositoryBrowser client={client} page={page} item={item} use={v => selectReference(item, v)} />
          <ProjectLink project={project.id} panel="hooks" label="变更触发" />
          <ProjectLink project={project.id} panel="chains" label="查看项目执行图" />
        </div>
        <div className={s.muted}>仓库配置修订 {page.set.revision} · 锁定与配置操作会影响整组仓库。</div>
      </div> : <Alert type="warning" title="当前仓库不可用，请重新选择仓库。" />}
    </Panel>
  }
  const valid = draft && page.origins.length > 0 && (draft.items.length > 0 || page.set.items.length > 0) &&
    draft.items.every(r => {
      const origin = page.origins.find(o => o.name === r.origin)
      return origin && /^[a-z][a-z0-9_]{0,39}$/.test(r.alias) && r.ref.trim() && r.directory.trim() &&
        r.submodules.every(m => m.path.trim() && page.origins.some(o => o.name === m.origin && !o.private)) &&
        (!origin.private || r.credentialId && r.version > 0)
    })
  return <div className={s.stack}>
    {error && <Alert type="error" title={error} />}
    {registered && !draft && <Alert type="success" title="仓库配置已保存" closable={{onClose:()=>report(false)}}/>}
    {!initial && <div className={s.actions}><ProjectLink project={project.id} panel="hooks" label="变更触发" /></div>}
    <Panel title={append ? '添加项目仓库' : '代码来源'} extra={!draft && page.canManage && (!!page.origins.length || !!page.set.items.length) && <Button onClick={() => { clear(); edit(page.set) }}>配置仓库</Button>}>
      <div className={s.stack}>
        {page.canManage && <GitSources client={client} initial={initial} projectId={project.id} changed={async name => {
          const next = await client.call('repositories', { id: project.id })
          set(next)
          if (append && next.set.revision !== page.set.revision) return
          if (name && next.origins.some(v => v.name === name)) {
            edit(appendTo({ ...page, set: append ? page.set : draft ?? page.set }, name))
          }
        }} />}
        {!initial && <Capacity client={client} projectId={project.id} lock={page.locks.find(m => m.revision === page.set.revision)} />}
        {!initial && !page.origins.length && <NextStep kind="required" message="暂无可用的代码来源。空间管理员可在本页直接添加 Git 仓库。"
          action={<DeliveryCheck project={project.id} check="git_sources" />} />}
        {draft ? <>
          {append && !!page.set.items.length && <span className={s.muted}>保留原有仓库 {page.set.items.map(v => v.alias).join('、')}。保存会更新整个项目的仓库修订，旧锁定记录不能继续构建。</span>}
          {append && draft.revision !== page.set.revision && <Alert type="warning" title="仓库配置已变化，请取消后重新添加。" />}
          {append && !page.origins.length && <span>请先添加 Git 仓库，或联系项目管理员配置代码来源。</span>}
          {!!page.origins.length && !page.set.items.length && !draft.items.length && <span className={s.muted}>请先添加仓库并填写别名、来源和检出目录。</span>}
          <span className={s.muted}>保存只登记来源。锁定提交会另外拉取代码，两项操作都不会启动构建。</span>
          {draft.items.map((v, i) => (!append || i === draft.items.length - 1 && !!page.origins.length) &&
            <Repository key={i} initial={initial} client={client} value={v} index={i} page={page} edit={r => edit({ ...draft, items: draft.items.with(i, r) })}
              remove={append ? undefined : () => edit({ ...draft, items: draft.items.filter((_, j) => i !== j) })} />)}
          <div className={s.actions}>
            {!append && !!page.origins.length && <Button disabled={busy} onClick={() => edit({ ...draft, items: [...draft.items, empty(page.origins[0]?.name || '')] })}>添加仓库</Button>}
            <Button type="primary" loading={busy} disabled={!valid || draft.revision !== page.set.revision} onClick={() => void prepare(draft)}>保存仓库</Button>
            {append ? back : <Button disabled={busy} onClick={() => { clear(); edit(undefined) }}>取消</Button>}
          </div>
        </> : <>
          {page.set.items.map(v => <div className={s.row} key={v.alias}>
            <div className={s.grow}><strong>{v.alias}</strong> <Tag>{kinds[v.kind]}</Tag>{v.origin} · {v.ref} → {v.directory} {v.lfs && ' · LFS'} · 子模块 {v.submodules.length}
              {!initial && <RepositoryCardRefs key={page.set.revision} client={client} page={page} item={v} choose={value => selectReference(v, value)} />}
            </div>
            {!initial && <div className={s.actions}>
              <Button size="small" onClick={() => replaceQuery(p => p.set('repository', v.alias))}>仓库详情</Button>
              <RepositoryBrowser client={client} page={page} item={v} use={value => selectReference(v, value)} />
            </div>}
          </div>)}
          {!page.set.items.length && !!page.origins.length && <NextStep kind={page.canManage ? "empty" : "readonly"} message={page.canManage ? "点击「配置仓库」选择可信来源，填写别名和检出目录。" : "请联系有仓库配置权限的管理员登记代码来源。"} />}
          {!initial && <div className={s.actions}>
            <Button disabled={busy} onClick={() => void run(reload)}>刷新版本</Button>
            {page.canCheckout && !!page.set.items.length && <Button type="primary" loading={busy} onClick={() => void run(async () => {
              await client.call('repoLock', { projectId: project.id, revision: page.set.revision }).catch(checkoutFailure)
              await reload()
            })}>锁定提交</Button>}
          </div>}
        </>}
      </div>
    </Panel>
    {!initial && <Panel title="锁定记录">
      {!!page.locks.length && <div className={s.actions}>
        <Input className={s.grow} allowClear aria-label="按锁定编号查找" placeholder="输入完整锁定编号查找历史版本"
          value={lockId} onChange={e => { move(0); search(e.target.value) }} />
        {lockId && !exact && <span className={s.muted}>请输入完整的 26 位编号</span>}
      </div>}
      {history.error && <Alert type="warning" title={history.error} action={<Button onClick={history.reload}>重试</Button>} />}
      {paging && !history.data && !history.error && <LoadState state="loading" />}
      {locks && !locks.length && (exact || !!offset) && <p>未找到匹配的历史版本。</p>}
      {!page.locks.length && !exact && <NextStep kind={page.canCheckout ? 'required' : 'readonly'}
        message={page.canCheckout ? '先登记代码来源，再点击「锁定提交」生成提交摘要及锁定记录。' : '需要仓库检出权限。请联系有权限的成员登记来源并锁定提交。'} />}
      {locks?.map(m => <div key={m.id} className={s.row}>
        <div className={s.grow}>
          <strong>{new Date(m.createdAt).toLocaleString()}</strong> · 仓库修订 {m.revision} · {m.bytes} 字节 · {m.files == null ? '文件数待实测' : m.files + ' 个文件'}
          <div>版本 <CopyableID value={m.id} label="复制仓库锁定编号" /></div>
          <div>SHA-256 <CopyableID value={m.digest} label="复制仓库锁定摘要" /></div>
          {m.pins.map(p => <div className={s.note} key={p.alias}>
            <strong>{p.alias} · {p.origin}</strong> · {p.directory} · {p.kind && kinds[p.kind]} {p.ref} {p.credentialVersion > 0 && ' · 凭据版本 ' + p.credentialVersion}
            <div>提交 <CopyableID value={p.commit} label="复制提交编号" /></div>
          </div>)}
        </div>
      </div>)}
      {!exact && (!!offset || history.data?.more) && <div className={s.actions}>
        <Button disabled={!offset} onClick={() => move(offset - 50)}>较新一页</Button>
        <span>第 {offset / 50 + 1} 页</span>
        <Button disabled={!history.data?.more} onClick={() => move(offset + 50)}>更早一页</Button>
      </div>}
    </Panel>}
    {review && <Sensitive client={client} title="确认仓库变更" danger="整组仓库将换版。旧锁定记录仅供查阅，构建前需重新锁定。已启用的变更入口需重新绑定。"
      acknowledge={() => client.call('repoReview', { set: review.set })}
      unchanged={async () => JSON.stringify(await client.call('repoPreview', review.set)) === JSON.stringify(review.impact)}
      submit={token => save(review.set, token)} close={() => confirm(undefined)}>
      <div className={s.stack}>
        <strong>{project.name} · 仓库修订 {review.set.revision} → {review.set.revision + 1}</strong>
        {review.impact.originsChanged && <Alert type="warning" title="已有来源的服务端登记发生变化，请重新核对实际仓库及子模块。" />}
        <div>本修订有 {review.impact.locks} 条锁定记录、{review.impact.bindings.length} 个启用中的入口。</div>
        {review.impact.locks > 0 && <details>
          <summary>查看需重新锁定的记录（最近 50 条内）</summary>
          {review.impact.recentLocks.map(id => <div key={id} className={s.code}>{id}</div>)}
        </details>}
        {review.impact.bindings.map(v => <div className={s.code} key={v.id}>{v.alias} · {v.method === 'poll' ? '轮询' : 'Gitea Hook'} · {v.id} 修订 {v.revision}</div>)}
        {!review.set.items.length && <strong>将清空所有仓库配置</strong>}
        {page.set.items.map(v => {
          const next = review.set.items.find(n => n.alias === v.alias)
          if (!next) return <SourceFacts key={v.alias} item={v} label="移除" />
          if (JSON.stringify(next) === JSON.stringify(v)) return <SourceFacts key={v.alias} item={v} label="保留" />
          return <div key={v.alias} className={s.stack}>
            <SourceFacts item={v} label="变更前" /><SourceFacts item={next} label="变更后" />
          </div>
        })}
        {review.set.items.filter(v => !page.set.items.some(old => old.alias === v.alias))
          .map(v => <SourceFacts key={v.alias} item={v} label="新增" />)}
      </div>
    </Sensitive>}
  </div>
}
