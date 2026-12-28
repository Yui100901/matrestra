import { CapacityNotice, SavedCapacity } from './Capacity'
import NextStep from '../../patterns/NextStep'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Alert, Button, Input, Tag } from 'antd'
import type { GraphSummary, JobInventory, JobMigration, MigrationChange, MigrationPage, Project } from '../../api/generated'
import { Client, reason } from '../../api/client'
import { LoadState, Panel } from '../../ui'
import { newRequestId } from '../../api/requestId'
import { useAction } from '../../patterns/useAction'
import { Review } from '../../patterns/Review'
import Sensitive from '../../patterns/Sensitive'
import type { Context } from '../account/Workspace'
import { draftScope, partialInventory, refill, stage, temporary } from './migrationDraft'
import InventoryForm, { InventorySummary } from './JobInventory'
import { ComparisonFacts, ComparisonForm, HandoverForm, notices } from './JobComparison'
import { blocker, jobDraft, labels, next, recipes, refOf } from './job'
import s from '../../patterns/Fields.module.css'

function Draft({ client, item, canRead }: { client: Client, item: JobMigration, canRead: boolean }) {
  const [open, show] = useState(false)
  const [name, rename] = useState(item.inventory.name)
  const [requestId, renew] = useState(newRequestId)
  const [graph, saved] = useState<GraphSummary>()
  const { busy, run, error, clear } = useAction()
  const draft = jobDraft(item.inventory)
  return <>
    <Button onClick={() => { renew(newRequestId()); show(true) }}>预览迁移草稿</Button>
    {graph && <div className={s.note}>已保存草稿 · {graph.name}
      {canRead && <div><a href={'/console/engine?graph=' + encodeURIComponent(graph.id)}>继续编辑执行图</a></div>}</div>}
    {open && <Review open title="生成迁移草稿" action="仅保存草稿" disabled={busy || !name.trim()} error={error}
      close={() => { if (!busy) { clear(); show(false) } }} confirm={() => void run(async () => {
        saved(await client.call('graphSave', { id: '', revision: 0, name: name.trim(), draft, requestId }))
        show(false)
      })}>
      <label className={s.field}>草稿名称<Input aria-label="迁移草稿名称" maxLength={100} value={name} onChange={e => rename(e.target.value)} /></label>
      <div>仅生成节点和公开输入，触发来源保持为空。请另行绑定经过复核的构建配置和测试目标。保存不会启动、发布或授权。</div>
      {draft.nodes.map(n => <div key={n.id} className={s.note}>
        <strong>{n.id} · {n.type}</strong>
        {n.parameters?.map(p => <div className={s.code} key={p.name}>{p.name} · {p.kind}</div>)}
        {n.inputs?.map(i => <div className={s.code} key={i.name}>{i.name} ← {i.from}.{i.port}</div>)}
      </div>)}
    </Review>}
  </>
}

// Old snapshots grouped credential conflicts and resource estimates under
// one code. Only the credential condition remains actionable.
function outstanding(item: JobMigration) {
  const pending = item.blockers.filter(code => code !== 'capacity')
  if (item.capacity?.checks.some(c => c.code === 'build_credential' && c.blocked) && !pending.includes('build_credential')) pending.push('build_credential')
  return pending
}

function Status({ item, summary }: { item: JobMigration; summary?: boolean }) {
  const pending = outstanding(item)
  const recheck = item.state === 'blocked' && !pending.length && item.blockers.includes('capacity')
  return <>
    <Tag color={pending.length ? 'warning' : 'default'}>{recheck ? '待重新对照' : labels[item.state]}</Tag>
    {summary && item.capacity && !item.capacity.source && <Tag>历史试算</Tag>}
    {summary && pending.includes('build_credential') && <Tag color="warning">作业秘密与导出冲突</Tag>}
    {summary && pending.length > 0 && <span className={s.muted}>{pending.length} 项待解决</span>}
  </>
}

function Risks({ item }: { item: JobMigration }) {
  const pending = outstanding(item)
  return pending.length ? <Alert type="warning" title="交接受阻" description={pending.map(blocker).join('、')} /> : null
}
type Mode = 'list' | 'view' | 'edit' | 'compare' | 'check'

export default function Migrations({ client, account, project }: Context & { project: Project }) {
  const projectId = project.id
  const scope = draftScope(account, project)
  const pending = temporary(client, scope)
  const [resumed, resume] = useState<JobInventory>()
  const restoring = useRef<AbortController | undefined>(undefined)
  // A late response from a closed panel must not consume its saved draft.
  useLayoutEffect(() => () => restoring.current?.abort(), [client, scope])
  const [, tick] = useState(0)
  useEffect(() => {
    if (!pending) return
    const timeout = setTimeout(() => tick(n => n + 1), Math.max(1, pending.expires - Date.now()))
    return () => clearTimeout(timeout)
  }, [pending])
  const [page, list] = useState<MigrationPage>()
  const [offset, move] = useState(0)
  const [mode, screen] = useState<Mode>('list')
  const [action, step] = useState('')
  const [item, select] = useState<JobMigration>()
  const [change, review] = useState<MigrationChange>()
  const [requestId, renew] = useState(newRequestId)
  const [revision, refresh] = useState(0)
  const [failure, fail] = useState('')
  const { busy, error, run, clear } = useAction()
  useEffect(() => {
    let active = true
    list(undefined)
    void client.call('migrationList', { projectId, offset }).then(v => {
      if (active) { list(v); fail('') }
    }, e => { if (active) fail(reason(e)) })
    return () => { active = false }
  }, [client, offset, projectId, revision])
  const reload = () => { resume(undefined); clear(); select(undefined); screen('list'); refresh(v => v + 1) }
  const back = () => { resume(undefined); clear(); screen(item ? 'view' : 'list') }
  const discard = () => { stage(client, scope); tick(n => n + 1) }
  const current = item ?? { projectId, id: '', revision: 0 }
  const park = (form: JobInventory) => {
    stage(client, scope, partialInventory(current, project, form))
    reload()
  }
  const restore = async () => {
    if (!pending || temporary(client, scope) !== pending) return
    fail('')
    restoring.current = new AbortController()
    const { signal } = restoring.current
    const latest = (await client.call('projectDetail', { id: projectId }, undefined, signal)).project
    const row = pending.id ? await client.call('migrationDetail', { projectId, id: pending.id, revision: 0 }, undefined, signal) : undefined
    const access = await client.call('migrationList', { projectId, offset }, undefined, signal)
    if (signal.aborted) return
    if (!access.canEdit) {
      discard()
      list(access)
      fail('盘点权限已变化，请刷新列表。')
      return
    }
    if (temporary(client, scope) !== pending || latest.id !== projectId || latest.retired || latest.revision !== pending.projectRevision ||
      (row && (row.id !== pending.id || row.projectId !== projectId || row.revision !== pending.revision || !['inventory', 'blocked', 'ready'].includes(row.state)))) {
      fail('暂存已过期或项目、作业修订已变化。请放弃暂存并按最新盘点登记。')
      return
    }
    renew(newRequestId())
    select(row)
    resume(refill(pending))
    discard()
    screen('edit')
  }
  const save = async (command: MigrationChange, token?: string) => {
    await client.call('migrationApply', { change: command, token, requestId: command.id ? undefined : requestId })
    // Two unsaved jobs both have an empty ID. Saving a different new job
    // must not consume the draft that was left in the list.
    if (command.action === 'save' && command.id && pending?.id === command.id) discard()
    move(0)
    reload()
  }
  const inventory = (command: MigrationChange) => {
    if (item?.comparison || item?.witness) review(command)
    else void run(() => save(command))
  }
  const view = (id: string) => run(async () => {
    select(await client.call('migrationDetail', { projectId, id, revision: 0 }))
    screen('view')
  })
  const editable = page?.canEdit && item && ['inventory', 'blocked', 'ready'].includes(item.state)
  return <div className={s.stack}>
    {(failure || error) && <Alert type="error" title={failure || error} action={<Button onClick={reload}>刷新盘点</Button>} />}
    {mode === 'list' && <Panel title="Jenkins 作业迁移" extra={<Button disabled={busy} onClick={reload}>刷新盘点</Button>}>
      <div className={s.stack}>
        <div className={s.note}>逐作业盘点、生成草稿、核对双跑，再进行隔离交接演练。旧入口与外部写权由作业负责人操作，系统不会登录 Jenkins。</div>
        <CapacityNotice />
        {page?.canEdit && pending && <div className={s.note}>
          <strong>有一份未提交的{pending.id ? '修订' : '新作业'}暂存</strong>
          <div>仅本页会话可恢复，有效至 {new Date(pending.expires).toLocaleTimeString()}。恢复前将核对权限、项目与作业修订。</div>
          <div className={s.actions}>
            <Button disabled={busy} onClick={() => void run(restore)}>恢复暂存</Button>
            <Button danger disabled={busy} onClick={discard}>放弃暂存</Button>
          </div>
        </div>}
        {page?.canEdit && <div className={s.actions}><Button type="primary" disabled={busy} onClick={() => { clear(); renew(newRequestId()); select(undefined); screen('edit') }}>登记作业</Button></div>}
        {!page && !failure && <LoadState state="loading" />}
        {page && !page.items.length && <><span className={s.muted}>暂无作业盘点</span>
          <NextStep kind={page.canEdit ? 'empty' : 'readonly'} message={page.canEdit ?
            '先登记 Jenkins 作业及依赖，再预览迁移草稿，保留原作业并行核验结果。' : '请申请作业盘点权限，或联系项目管理员登记迁移作业。'} /></>}
        {page?.items.map(v => <div key={v.id} className={s.row}>
          <div className={s.grow}>
            <strong>{v.inventory.name}</strong>　<Status item={v} summary />
            <div>{recipes[v.inventory.recipe]} · {v.inventory.owner} · 修订 {v.revision}</div>
          </div>
          <Button disabled={busy} onClick={() => void view(v.id)}>查看盘点</Button>
        </div>)}
        {page && (!!offset || page.more) && <div className={s.actions}>
          <Button disabled={busy || !offset} onClick={() => move(offset - 20)}>上一批作业</Button>
          <Button disabled={busy || !page.more} onClick={() => move(offset + 20)}>下一批作业</Button>
        </div>}
      </div>
    </Panel>}
    {mode === 'edit' && <InventoryForm client={client} initial={item?.inventory} current={current} resumed={resumed} park={park} pending={!!pending}
      close={back} submit={inventory} busy={busy} compared={!!(item?.comparison || item?.witness)} />}
    {mode === 'compare' && item && <ComparisonForm client={client} item={item} close={back} busy={busy} review={command => void run(() => save(command))} />}
    {mode === 'check' && item && <HandoverForm item={item} action={action} close={back} review={review} />}
    {mode === 'view' && item && <Panel title={item.inventory.name} extra={<Button onClick={reload}>返回作业列表</Button>}>
      <div className={s.stack}>
        <div className={s.row}>
          <span className={s.grow}><Status item={item} />修订 {item.revision}</span>
          {editable && <Button onClick={() => screen('edit')}>修订盘点</Button>}
          {account.permissions.includes('engine.create') && <Draft client={client} item={item} canRead={account.scoped.includes('engine.read')} />}
          {editable && <Button onClick={() => screen('compare')}>登记双跑结果</Button>}
        </div>
        <Risks item={item} />
        {item.capacity ? <SavedCapacity key={item.id + '.' + item.revision} value={item.capacity} inventory={item.inventory} projectId={projectId} client={client} /> : <>
          <CapacityNotice />
          <span className={s.muted}>容量待实测。修订盘点时可补填归档及产物计量。</span>
        </>}
        {item.comparison && <ComparisonFacts value={item.comparison} witness={item.witness} />}
        {page?.canHandover && !!next[item.state]?.length && <div className={s.actions}>
          {next[item.state]?.map(k => <Button danger={k !== 'freeze_old'} key={k} onClick={() => {
            if (k === 'freeze_new') review({ ...refOf(item), action: k })
            else { step(k); screen('check') }
          }}>{labels[k]}</Button>)}
        </div>}
        <InventorySummary value={item.inventory} />
        <div><strong>交接历史与审计索引</strong>
          {item.history.map(e => <div className={s.row} key={e.revision}>
            <div className={s.grow}>
              {new Date(e.at).toLocaleString()} · {labels[e.action]} · {labels[e.state]} · {e.actor}
              {e.evidence && <div>{e.version} · {e.evidence}</div>}
              <div className={s.code}>{item.id}.{e.revision}</div>
            </div>
          </div>)}
        </div>
      </div>
    </Panel>}
    {change && <Sensitive client={client} title={labels[change.action] ?? '复核作业'} danger={notices[change.action] ?? '核对操作范围。'}
      acknowledge={() => client.call('migrationReview', { change })}
      submit={token => save(change, token)} close={() => review(undefined)}>
      <strong>{project.name} · {item?.inventory.name} · 修订 {change.revision} → {change.revision + 1}</strong>
      <div className={s.code}>迁移作业 {change.id}</div>
      {item?.comparison && <ComparisonFacts value={item.comparison} witness={item.witness} />}
      {change.inventory && <InventorySummary value={change.inventory} />}
      {change.check && <div className={s.note}>实际版本 {change.check.version} · 证据 {change.check.evidence}</div>}
    </Sensitive>}
  </div>
}
