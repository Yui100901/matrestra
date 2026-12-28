import { useState } from 'react'
import { endpoints } from '../../api/routes'
import { Alert, Button, Input, Select } from 'antd'
import type { GraphEnvironmentSource, GraphNode } from '../../api/generated'
import type { Context } from '../account/Workspace'
import EditorModal from '../../patterns/EditorModal'
import { useQuery } from '../../patterns/useQuery'
import { composeSources } from './composeRepository'
import { environmentQuery, moveLayer } from './environmentPlan'
import { EnvironmentLayers, sourceName } from './EnvironmentReview'
import s from '../../patterns/Fields.module.css'

type Props = { context: Context; projectId: string; node: GraphNode; apply: (layers: GraphEnvironmentSource[]) => void }

export default function EnvironmentSources(props: Props) {
  const [open, show] = useState(false)
  if (!endpoints.deliveryEnvironmentPreview) return null
  const sources = props.node.environment ?? []
  const manual = props.node.sources?.length === 1 && props.node.sources[0] === 'MANUAL'
  return <>
    <Button disabled={!manual && !sources.length} onClick={() => show(true)}>环境文件与变量集合{sources.length ? ' · ' + sources.length : ''}</Button>
    {!manual && <div className={s.muted}>要按顺序加载项目变量或 Git 文件，请将入口来源仅设为手动。</div>}
    {sources.map((v, index) => <div className={s.code} key={index}>{index + 1}. {sourceName(v)}</div>)}
    {open && <Layers {...props} close={() => show(false)} />}
  </>
}

function Layers({ context: { client, account }, projectId, node, apply, close }: Props & { close: () => void }) {
  const [sources, edit] = useState(node.environment ?? [])
  const [offset, page] = useState(0)
  const [lock, select] = useState<string>()
  const [path, type] = useState('.env')
  const [setId, choose] = useState<string>()
  const can = (point: string) => account.permissions.includes(point) || account.scoped.includes(point)
  const repos = useQuery(client, 'repositories', { id: projectId }, can('delivery.checkout'))
  const available = !!repos.data?.canCheckout && !!repos.data.set.items.length
  const history = useQuery(client, 'repoHistory', { projectId, forRun: true, offset }, available)
  const options = composeSources(projectId, repos.data, history.data?.items ?? [])
  const repo = options.find(v => v.value === lock)
  const sets = useQuery(client, 'variableSets', { id: projectId }, can('projects.settings'))
  const choices = sets.data?.items.filter(v => v.projectId === projectId && !v.archived && v.count > 0) ?? []
  const set = choices.find(v => v.id === setId)
  const preview = useQuery(client, 'deliveryEnvironmentPreview', environmentQuery(node, projectId, sources), !!sources.length)
  const rows = preview.data?.sources ?? sources
  const clearing = !rows.length && !!node.environment?.length
  const canApply = clearing || !!preview.data
  function addFile() {
    if (!repo || !path.trim()) return
    edit([...rows, { kind: 'file', lockId: repo.id, alias: repo.query.alias, commit: repo.query.commit, path: path.trim() }])
    type('')
  }
  function turn(next: number) { page(next); select(undefined) }
  return <EditorModal title="环境文件与变量集合" width={740} onCancel={close} okText={clearing ? '清空来源' : '应用已核验来源'}
    okButtonProps={{ disabled: !canApply }}
    onOk={() => { if (canApply) { apply(rows); close() } }}>
    <div className={s.stack}>
      <div>仅适用于手动入口。构建、部署和服务栈按各自的目标环境解析。凭据请通过凭据入口传入。</div>
      <div className={s.field}>Git 环境文件
        <Select aria-label="环境文件仓库提交" showSearch={{ optionFilterProp: 'description' }} value={lock} onChange={select}
          options={options} placeholder="选择本人已锁定的提交，支持搜索本页提交或锁定编号" disabled={!options.length} />
      </div>
      {(offset > 0 || history.data?.more) && <div className={s.actions}>
        <Button size="small" disabled={!offset} onClick={() => turn(offset - 50)}>上一页提交</Button>
        <Button size="small" disabled={!history.data?.more} onClick={() => turn(offset + 50)}>下一页提交</Button>
      </div>}
      {repo && <div className={s.code}>{repo.description}</div>}
      <div className={s.actions}>
        <Input className={s.grow} aria-label="环境文件路径" value={path} onChange={e => type(e.target.value)} maxLength={4096} placeholder="仓库内相对路径，如 config/prod.env" />
        <Button disabled={!repo || !path.trim() || rows.length >= 40} onClick={addFile}>添加文件</Button>
      </div>
      <div className={s.muted}>UTF-8 普通文件，最多 64 KiB。使用 NAME=value，每行一项。禁止凭据、解释器及加载器变量。</div>
      {(repos.error || history.error || !can('delivery.checkout') || repos.data && !available || history.data && !options.length) &&
        <div className={s.muted}>{repos.error || history.error || '请先确认仓库检出权限，再到项目仓库选择并锁定一个版本。'}</div>}
      <div className={s.field}>项目变量集合
        <div className={s.actions}>
          <Select className={s.grow} aria-label="环境变量集合" value={setId} onChange={choose} placeholder="选择非空的项目变量集合"
            options={choices.map(v => ({ value: v.id, label: v.name + ' · 修订 ' + v.revision + ' · ' + v.count + ' 项' }))} />
          <Button disabled={!set || rows.length >= 40} onClick={() => {
            if (set) { edit([...rows, { kind: 'set', setId: set.id, revision: set.revision }]); choose(undefined) }
          }}>添加集合</Button>
        </div>
      </div>
      {(sets.error || !can('projects.settings')) && <div className={s.muted}>{sets.error || '需要项目变量读取权限。'}</div>}
      <div>
        <strong>来源顺序 · {rows.length} / 40</strong>
        {rows.map((v, i) => <div className={s.row} key={i}>
          <span className={s.grow}>{i + 1}. {sourceName(v, choices)}</span>
          <Button size="small" aria-label={'上移来源 ' + (i + 1)} disabled={!i} onClick={() => edit(moveLayer(rows, i, i - 1))}>上移</Button>
          <Button size="small" aria-label={'下移来源 ' + (i + 1)} disabled={i === rows.length - 1} onClick={() => edit(moveLayer(rows, i, i + 1))}>下移</Button>
          <Button size="small" aria-label={'移除来源 ' + (i + 1)} onClick={() => edit(rows.filter((_, index) => index !== i))}>移除</Button>
        </div>)}
      </div>
      {preview.error && <Alert type="error" showIcon title="变量来源核验失败" description={preview.error + '。请检查路径、文件格式、锁定记录、集合修订和权限。'}
        action={<Button onClick={preview.reload}>重新核验</Button>} />}
      {!!rows.length && !preview.data && !preview.error && <span role="status">正在核验变量来源…</span>}
      {preview.data && <EnvironmentLayers result={preview.data} sets={choices} />}
    </div>
  </EditorModal>
}
