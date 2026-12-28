import { useNavigation } from '../../patterns/Navigation'
import { ProjectLink } from './ProjectLink'
import { excludedWorkspace, WorkspaceArchive } from './WorkspaceArchive'
import { Fragment, lazy, Suspense, useEffect, useState } from 'react'
import { Alert, Button, Popconfirm, Tag } from 'antd'
import ArtifactRetention from './ArtifactRetention'
import ArtifactCleanup from './ArtifactCleanup'
import type { ArtifactEntry, ArtifactFilter, ArtifactPage, Project } from '../../api/generated'
import { reason } from '../../api/client'
import type { Context } from '../account/Workspace'
import type { ArtifactLaunch } from '../engine/artifactLaunch'
import ArtifactFilters, { states } from './ArtifactFilters'
import ArtifactInputs from './ArtifactInputs'
import { LoadState, Panel } from '../../ui'
import Sensitive from '../../patterns/Sensitive'
import CopyableID from '../../patterns/CopyableID'
import { useAction } from '../../patterns/useAction'
import s from '../../patterns/Fields.module.css'

const ProjectChains = lazy(() => import('./ProjectChains'))
const stamp = (n: number) => new Date(n).toLocaleString()
const labels: Record<string, string> = { file: '文件', directory: '目录', receive: '登记', verify: '复核', send: '发送前', deployed: '部署后' }

const retention: Record<string, string> = {
  age: '原件仍在保留策略范围内', manual: '原件已手动固定', held: '原件已有部署或迁移记录引用', plan: '有效的测试部署计划正在使用原件',
  graph: '执行图、规则或运行记录仍在引用原件',
}

export default function Artifacts({ context, project, id }: { context: Context, project: Project, id: string }) {
  const { client, account } = context
  const canRead = account.scoped.includes('engine.read')
  const canRun = canRead && account.scoped.includes('engine.run')
  const [filter, setFilter] = useState<ArtifactFilter>({})
  const [activeID, highlight] = useState('')
  const [launch, start] = useState<ArtifactLaunch>()
  const filtered = !!Object.keys(filter).length
  const { replaceQuery } = useNavigation()
  const showOutputs = () => replaceQuery(p => { p.delete('artifact'); p.set('panel','outputs') })
  const [page, set] = useState<ArtifactPage>()
  const [offset, move] = useState(0)
  const [selected, choose] = useState<ArtifactEntry>()
  const [review, confirm] = useState<ArtifactEntry>()
  const [failure, fail] = useState('')
  const [notice, notify] = useState('')
  const [revision, refresh] = useState(0)
  const { busy, run, error } = useAction()
  const projectId = project.id
  useEffect(() => {
    let active = true
    set(undefined); choose(undefined); highlight('')
    void client.call('deliveryArtifacts', { projectId, offset, ...(id ? { id } : filtered && { filter }) }).then(p => {
      if (!active) return
      if (id && (p.items.length !== 1 || p.items[0]?.id !== id || p.items[0]?.projectId !== projectId)) {
        fail('当前产物不可用，请重新选择产物。')
        return
      }
      set(p); fail('')
    }, err => { if (active) fail(reason(err)) })
    return () => { active = false }
  }, [client, projectId, offset, revision, id, filter, filtered])
  const verified = (v: ArtifactEntry) => {
    choose(v)
    set(page => page && { ...page, checks: page.checks?.map(c =>
      c.id === v.id ? { id: v.id, state: v.valid ? 'verified' : 'invalid' } : c) })
  }
  const status = new Map(page?.checks?.map(c => [c.id, c.state]))
  const reload = () => { move(0); refresh(v => v + 1) }
  const keep = (id: string, value: boolean) => void run(async () => {
    await client.call('artifactKeep', { projectId, id, keep: value })
    notify(value ? '已固定原件，清理时将跳过。' : '已取消固定，仍受保留策略和现有引用保护。')
    refresh(v => v + 1)
  })
  const ref = review && { projectId, id: review.id }
  return <div className={s.stack}>
    <div className={s.actions}><ProjectLink project={projectId} panel="chains" label="返回执行图" /></div>
    {id && <div className={s.actions}><strong>指定产物</strong>
      <Button onClick={() => showOutputs()}>全部产物</Button>
    </div>}
    <Panel title="构建产物记录" extra={<div className={s.actions}>
      {page && <ArtifactRetention client={client} projectId={projectId} saved={() => { notify('已保存保留策略，未删除任何原件。'); reload() }} />}
      {page?.canPrune && <ArtifactCleanup client={client} projectId={projectId} name={project.name} done={message => {
        notify(message)
        if (id) showOutputs()
        reload()
      }} />}
      <Button disabled={busy} onClick={reload}>刷新台账</Button>
    </div>}>
      {!id && <ArtifactFilters client={client} projectId={projectId} disabled={busy} canRead={canRead}
        apply={fields => { move(0); setFilter(fields) }} />}
      {notice && <Alert type="success" title={notice} closable={{ afterClose: () => notify('') }} />}
      {(failure || error) && <Alert type="error" title={failure || error} />}
      {!page && !failure && <LoadState state="loading" />}
      {page && <>
        {!page.items.length && !offset && <span className={s.muted}>{filtered ? '没有符合筛选条件的版本。' : '暂无执行图输出的文件或目录。'}</span>}
        {page.items.map(v => <Fragment key={v.id}><div className={s.row}>
          <div className={s.grow}>
            <strong>{v.product.name}</strong>　{page.kept?.includes(v.id) && <Tag color="blue">已固定</Tag>}<Tag>{labels[v.product.kind]}</Tag>{v.platform}
            <Tag color={status.get(v.id) === 'invalid' ? 'error' : undefined}>{states[status.get(v.id) ?? 'received']}</Tag>
            <div className={s.code}>{v.product.path}</div>
            {v.pins?.length > 0 && <div>{v.pins.slice(0, 2).map(p => p.alias + ' · ' + p.ref + ' · ' + p.commit.slice(0, 10)).join('，')}
              {v.pins.length > 2 && ' 等 ' + v.pins.length + ' 个来源'}</div>}
            <div>{v.bytes} 字节 · {stamp(v.createdAt)}</div>
            <div>产物 <CopyableID value={v.id} label="复制产物编号" /></div>
            <div>SHA-256 <CopyableID value={v.digest} label="复制产物摘要" /></div>
          </div>
          {page.canPrune && (page.kept?.includes(v.id)
            ? <Popconfirm title="取消固定此原件？" description="不会删除文件，仍需另行确认清理。" okText="取消固定" cancelText="返回"
              disabled={busy} onConfirm={() => keep(v.id, false)}><Button disabled={busy}>取消固定</Button></Popconfirm>
            : <Button disabled={busy} onClick={() => keep(v.id, true)}>固定原件</Button>)}
          <Button disabled={busy} onClick={() => void run(async () => {
            choose(undefined)
            verified(await client.call('deliveryVerify', { projectId, id: v.id }))
          })}>核验原件</Button>
          {canRun && <Button disabled={busy || status.get(v.id) === 'invalid'} onClick={() => highlight(v.id)}>选择执行链</Button>}
        </div>
          {canRun && activeID === v.id && <ArtifactInputs client={client} artifact={v} verified={verified} select={start} close={() => highlight('')} />}
        </Fragment>)}
        {(offset > 0 || page.more) && <div className={s.actions}>
          <Button disabled={!offset || busy} onClick={() => move(offset - 50)}>上一页</Button>
          <Button disabled={!page.more || busy} onClick={() => move(offset + 50)}>下一页</Button>
        </div>}
      </>}
    </Panel>
    {canRun && launch && <Suspense fallback={<LoadState state="loading" />}>
      <ProjectChains {...context} project={project} canReadArtifacts launch={{ ...launch, close: () => start(undefined) }} />
    </Suspense>}
    {selected && <Panel title={selected.product.name + ' · 验证记录'}>
      <div className={s.stack}>
        <Alert type={selected.valid ? 'success' : 'error'} title={selected.valid ? '原件与登记摘要一致' :
          selected.invalidReason === 'workspace_excluded' ? excludedWorkspace : '原件异常，已阻止部署和清理'} />
        <WorkspaceArchive artifact={selected} rearchive={!selected.valid} />
        <div className={s.note}>
          <div className={s.code}>位置 {selected.location} · {selected.product.path} · {selected.entries} 项</div>
          <div>运行 <CopyableID value={selected.runId} label="复制运行编号" /> · 构建 <CopyableID value={selected.buildId} label="复制构建编号" /></div>
          <div>图 <CopyableID value={selected.graphId} label="复制执行图编号" /> v{selected.version} · 步骤 {selected.step}</div>
          <div>输入摘要 <CopyableID value={selected.inputDigest} label="复制输入摘要" /></div>
          {selected.pins.map(p => <div key={p.alias}>{p.alias} · {p.ref} · <CopyableID value={p.commit} label="复制提交编号" /></div>)}
        </div>
        {selected.checks.map(c => <div className={s.row} key={c.id}>
          <Tag>{c.valid ? '通过' : '异常'}</Tag>{labels[c.action] ?? c.action} · {stamp(c.at)} · {c.actor}
        </div>)}
        {selected.retained && <span>{retention[selected.retention ?? ''] ?? '原件仍受保护'}，禁止清理。</span>}
        {page?.canPrune && !selected.retained && selected.valid && <Button danger onClick={() => confirm(selected)}>清理原件</Button>}
      </div>
    </Panel>}
    {review && ref && <Sensitive client={client} title="确认清理原件" danger="永久删除以下原件，无法再用它部署或恢复。保留核验和审计记录。"
      acknowledge={() => client.call('deliveryPruneReview', { ref })}
      submit={async token => {
        await client.call('deliveryPrune', { ref, token })
        choose(undefined)
        if (id) showOutputs()
        reload()
      }} close={() => confirm(undefined)}>
      <div className={s.note}>
        <strong>{project.name} · {review.product.name} · {review.product.path}</strong> · {review.bytes} 字节 · {stamp(review.createdAt)}
        <div className={s.code}>位置 {review.location} · 构建 {review.buildId}</div>
        <div className={s.code}>原件 {review.id} · SHA-256 {review.digest}</div>
      </div>
    </Sensitive>}
  </div>
}
