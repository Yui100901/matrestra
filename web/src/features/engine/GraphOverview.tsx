import { useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { GraphRecord } from '../../api/generated'
import type { Context } from '../account/Workspace'
import { PageHeader, Panel, LoadState } from '../../ui'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { useQuery } from '../../patterns/useQuery'
import CopyableID from '../../patterns/CopyableID'
import EditorModal from '../../patterns/EditorModal'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { runStatus } from '../../patterns/runStatus'
import Runs from './Runs'
import Compare from './Compare'
import RestoreVersion, { useRestoration } from './RestoreVersion'
import { sameDraft } from './versionRestore'
import s from '../../patterns/Fields.module.css'

type Props = { context: Context; graph: GraphRecord }

function Rename({ context, graph, close, saved }: Props & { close: () => void; saved: () => void }) {
  const [name, change] = useState(graph.name)
  const { run, busy, error } = useAction()
  const dirty = name.trim() !== graph.name
  const discard = useDraft(dirty)
  return <EditorModal title="重命名执行图" okText="保存名称" confirmLoading={busy}
    onCancel={() => dirty ? discard(close, '放弃本次名称修改？', '放弃修改') : close()}
    okButtonProps={{ disabled: !name.trim() || !dirty }} onOk={() => void run(async () => {
      await context.client.call('graphSave', { id: graph.id, name: name.trim(), revision: graph.revision, draft: graph.draft })
      saved()
    })}>
    <div className={s.stack}>
      <label className={s.field}>执行图名称<Input aria-label="执行图名称" autoFocus maxLength={100}
        value={name} disabled={busy} onChange={e => change(e.target.value)} /></label>
      <span>修改草稿修订 {graph.revision} 的名称。已发布的版本和在途运行保留原名。</span>
      {error && <Alert type="error" title={error} />}
    </div>
  </EditorModal>
}

export function Versions({ context: { client }, graph, initial, baseline, flow }: Props & {
  initial: number; baseline?: number; flow: ReturnType<typeof useRestoration>
}) {
  const [left, from] = useState(baseline ?? (initial ? Math.max(0, initial - 1) : graph.latest))
  const [right, to] = useState(initial)
  const [review, check] = useState(false)
  const previous = useQuery(client, 'graphVersion', { id: graph.id, version: left }, left > 0)
  const target = useQuery(client, 'graphVersion', { id: graph.id, version: right }, right > 0)
  const versions = graph.versions.map(v => ({ value: v.version, label: 'v' + v.version + ' · 修订 ' + v.revision + ' · ' + v.name }))
  const error = previous.error || target.error
  const source = right ? target.data : previous.data
  const version = source?.release.version
  const identical = source && sameDraft(source.plan.draft, graph.draft)
  if (review && source) return <RestoreVersion client={client} source={source} graph={graph} close={() => check(false)} flow={flow} />
  return <Panel title="版本比较">
    <div className={s.stack}>
      {flow.result?.id === graph.id && flow.result.revision === graph.revision && <Alert type="success"
        title={'已将 v' + flow.result.version + ' 恢复到草稿修订 ' + graph.revision + '，发布版仍为 v' + graph.latest}
        description="没有启动运行。请打开草稿核对配置。" />}
      <div className={s.fields}>
        <label className={s.field}>对照版本<Select aria-label="对照版本" value={left} onChange={from}
          options={[{ value: 0, label: '空白起点' }, ...versions]} /></label>
        <label className={s.field}>目标版本<Select aria-label="目标版本" value={right} onChange={to}
          options={[{ value: 0, label: '当前草稿 · 修订 ' + graph.revision }, ...versions]} /></label>
      </div>
      {graph.canRestore && source && !error && (identical
        ? <span className={s.muted}>v{version} 与当前草稿配置一致，无需恢复。</span>
        : source.available ? <div className={s.actions}>
          <Button onClick={() => check(true)}>恢复 v{version} 到草稿</Button>
          <span className={s.muted}>先比较将替换的内容，确认后再写入新修订。</span>
        </div> : <Alert type="warning" title="该版本的步骤或摘要不可用，无法恢复。" />)}
      {error ? <Alert type="error" title={error} action={<Button onClick={() => {
        if (previous.error) previous.reload()
        if (target.error) target.reload()
      }}>重试</Button>} /> : left && !previous.data || right && !target.data ? <LoadState state="loading" /> :
        <Compare before={previous.data?.plan.draft} draft={target.data?.plan.draft ?? graph.draft} />}
    </div>
  </Panel>
}

export default function GraphOverview({ context, id }: { context: Context; id: string }) {
  const { params, hasReturn, replaceQuery } = useNavigation()
  const detail = useQuery(context.client, 'graphDetail', { id, version: 0 })
  const flow = useRestoration(detail.reload)
  const history = useQuery(context.client, 'graphHistory', { id, version: 0 }, !!detail.data?.latest)
  const [rename, show] = useState(false)
  const [panel, open] = useState(params.has('rule') ? 'rules' : params.has('run') ? 'runs' : '')
  const [compare, select] = useState<number | undefined>(() => params.has('version') && !params.has('run') ?
    Number(params.get('version')) : undefined)
  const directory = !hasReturn && <PageLink to="engine" label="返回目录" />
  if (detail.error) return <Alert type="error" title={detail.error} action={<Button onClick={detail.reload}>重试</Button>} />
  if (!detail.data) return <LoadState state="loading" />
  const graph = { ...detail.data, draft: {
    nodes: detail.data.draft.nodes ?? [], edges: detail.data.draft.edges ?? [],
  } }
  const edit = graph.actions.includes('engine.edit')
  const props = { graph, context }
  const latest = graph.versions[0]
  const recent = history.data?.[0]
  function close() {
    open('')
    replaceQuery(q => { q.delete('run'); q.delete('rule'); q.delete('version'); q.set('view', 'overview') })
    history.reload()
  }
  if (compare && !graph.versions.some(v => v.version === compare) || panel && !graph.latest) {
    return <Alert type="warning" title="指定的发布版本或运行不可用。"
      action={<PageLink to="engine" params={{ graph: id, view: 'overview' }} label="返回实例" />} />
  }
  return <div className={s.stack} style={{ overflowWrap: 'anywhere' }}>
    <PageHeader title={graph.name} description={'执行图 · 草稿修订 ' + graph.revision + (latest ?
      ' · 已发布 v' + latest.version + (graph.revision !== latest.revision ? ' · 有新草稿' : '') : ' · 未发布')}
      actions={<>
        {directory}
        {graph.projectId && <PageLink to="projects" params={{ project: graph.projectId, tab: 'delivery', panel: 'chains', chain: id }} label="在项目中打开" />}
        <PageLink to="engine" params={{ graph: id, view: edit ? 'edit' : 'canvas' }} label={edit ? '编辑画布' : '查看画布'} />
        {edit && <Button onClick={() => show(true)}>重命名</Button>}
      </>} />
    <Panel title="实例概览" extra={<Button onClick={() => { detail.reload(); history.reload() }}>刷新概览</Button>}>
      <div className={s.stack}>
        <div>执行图标识 <CopyableID value={id} label="复制执行图标识" /></div>
        <div>当前草稿有 {graph.draft.nodes?.length ?? 0} 个节点、{graph.draft.edges?.length ?? 0} 条连线</div>
        {latest ? <>
          <div className={s.actions}>
            <Button type="primary" onClick={() => open('runs')}>运行记录</Button>
            <Button onClick={() => open('rules')}>触发规则</Button>
            <Button aria-expanded={compare != null} onClick={() => select(compare == null ? 0 : undefined)}>
              {compare == null ? '比较版本' : '收起比较'}</Button>
          </div>
          {history.error ? <Alert type="error" title={history.error} /> : !history.data ? <LoadState state="loading" /> :
            recent ? <div className={s.actions}>
              <span>最近运行 v{recent.version} · {runStatus(recent.status)} · {new Date(recent.startedAt).toLocaleString('zh-CN')}</span>
              <PageLink to="engine" params={{ graph: id, run: recent.id }} label="查看该次运行" />
            </div> : <span>暂无运行记录</span>}
        </> : <span className={s.muted}>首次发布后可查看发布历史、运行记录和触发规则。</span>}
      </div>
    </Panel>
    {compare != null && <Versions key={compare} {...props} initial={compare} flow={flow} />}
    {latest && <Panel title="发布版本">
      {graph.versions.map(v => <div className={s.row} key={v.version}>
        <div className={s.grow}>
          <strong>v{v.version} · {v.name}</strong>
          <div>草稿修订 {v.revision} · {new Date(v.publishedAt).toLocaleString('zh-CN')}</div>
          <div>版本摘要 <CopyableID value={v.digest} label="复制版本摘要" /></div>
        </div>
        <PageLink to="engine" params={{ graph: id, version: String(v.version), view: 'overview' }}
          label={'比较 v' + v.version} />
      </div>)}
    </Panel>}
    {rename && <Rename {...props} close={() => show(false)} saved={() => { show(false); detail.reload() }} />}
    {panel && <Runs context={context} base={graph} close={close} tab={panel}
      compareVersion={version => { close(); select(version) }} />}
  </div>
}
