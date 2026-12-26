import { lazy, useState } from 'react'
import { Alert, Button } from 'antd'
import type { GraphRecord } from '../../api/generated'
import { LoadState } from '../../ui'
import { targetParam } from '../../patterns/targetParam'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import type { Context } from '../account/Workspace'
import { blank } from './model'
import GraphDirectory from './GraphDirectory'
import GraphOverview from './GraphOverview'

const GraphEditor = lazy(() => import('./GraphEditor'))

export default function Graphs(context: Context) {
  const { params, replaceQuery } = useNavigation()
  const create = context.account.permissions.includes('engine.create')
  const [newGraph, start] = useState(false)
  // The visit owns its initial target. Saving or cloning a draft updates
  // its bookmark in place without remounting the working canvas.
  const [target, open] = useState(() => params.get('graph') ?? '')
  const mode = params.get('view')
  const record = params.has('run') || params.has('rule')
  const invalid = ['graph', 'view', 'run', 'rule', 'version'].some(key => targetParam(params, key) === null) ||
    params.has('run') && params.has('rule') ||
    !params.has('graph') && (record || mode || params.has('version')) ||
    mode && !['overview', 'edit', 'canvas'].includes(mode) ||
    (mode === 'edit' || mode === 'canvas') && (record || params.has('version')) ||
    params.has('version') && (!/^[1-9]\d*$/.test(params.get('version')!) || !Number.isSafeInteger(Number(params.get('version'))))
  if (invalid) return <Alert type="warning" title="执行图链接不明确，请从目录重新选择。"
    action={<PageLink to="engine" label="返回目录" />} />
  function close() {
    replaceQuery(q => { for (const k of ['graph', 'view', 'run', 'rule', 'version']) q.delete(k) })
    start(false)
    open('')
  }
  if (!target && !newGraph) return <GraphDirectory context={context} create={create ? () => start(true) : undefined} />
  // Preserve old ?graph= bookmarks. New collection links lead to the
  // overview and only load the editor and step catalogue on demand.
  if (target && (mode === 'overview' || record || params.has('version'))) return <GraphOverview context={context} id={target} />
  return <CanvasPage context={context} id={target} mode={mode} create={create} close={close} />
}

function CanvasPage({ context, id, create, close, mode }: {
  context: Context; id: string; create: boolean; close: () => void; mode: string | null
}) {
  const { client } = context
  const detail = useQuery(client, 'graphDetail', { id, version: 0 }, !!id)
  const canEdit = !!detail.data?.actions.includes('engine.edit')
  const blocked = !!id && !!detail.data && mode === 'edit' && !canEdit
  const catalog = useRead(client, 'graphSteps', !id || !!detail.data && !blocked)
  if (blocked) return <Alert type="warning" title="没有此执行图的编辑权限。"
    action={<PageLink to="engine" params={{ graph: id, view: 'overview' }} label="查看执行图概览" />} />
  const error = detail.error || catalog.error
  if (error) return <Alert type="error" title={error} action={<Button onClick={() => {
    if (detail.error) detail.reload()
    else void catalog.reload()
  }}>重试</Button>} />
  if (!catalog.data || id && !detail.data) return <LoadState state="loading" />
  const base = detail.data
  const initialRecord: GraphRecord = base ? {
    ...base, draft: { nodes: base.draft.nodes ?? [], edges: base.draft.edges ?? [] },
    actions: mode === 'canvas' ? base.actions.filter(k => k !== 'engine.edit') : base.actions,
  } : blank()
  return <GraphEditor context={context} initialRecord={initialRecord} catalog={catalog.data} create={create} close={close} />
}
