import { useState } from 'react'
import ArtifactRetention from './ArtifactRetention'
import { Alert, Button, Input, InputNumber } from 'antd'
import { Failure, type Client } from '../../api/client'
import type { DeliveryOptions, DeliveryRuntime } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { useQuery } from '../../patterns/useQuery'
import EditorModal from '../../patterns/EditorModal'
import { LoadState, Panel } from '../../ui'
import s from '../../patterns/Fields.module.css'

function options(v: DeliveryOptions) {
  return `每批 ${v.parallel} 台 · 构建超时 ${v.buildTimeout} 秒 · 工作目录 ${v.workspaceRoot}`
}

const blank = { parallel: 0, buildTimeout: 0, workspaceRoot: '' }
function validPath(root: string) {
  return !root || new TextEncoder().encode(root).length <= 512 &&
    /^(?:~?\/)[\p{L}\p{N} ._\-/]+$/u.test(root) && !/^\/(?:dev|sys|proc)(?:\/|$)/.test(root) &&
    root.split('/').slice(1).every(part => part && part !== '.' && part !== '..' && part === part.trim() &&
      new TextEncoder().encode(part).length <= 255)
}

function Editor({ client, initial, close, saved }: {
  client: Client; initial: DeliveryRuntime; close: () => void; saved: () => void
}) {
  const [base, update] = useState(initial)
  const [draft, edit] = useState(base.values)
  const [conflict, compare] = useState<DeliveryRuntime>()
  const { run, busy, error, clear } = useAction()
  const dirty = draft.parallel !== base.values.parallel || draft.buildTimeout !== base.values.buildTimeout ||
    draft.workspaceRoot !== base.values.workspaceRoot
  const discard = useDraft(dirty)
  const inherited = base.projectId ? '系统默认值' : '安装默认值'
  const valid = validPath(draft.workspaceRoot)
  const canSave = valid && dirty && base.editable && !conflict
  const save = () => canSave && void run(async () => {
    const { projectId, revision, defaultRevision } = base
    try {
      await client.call('deliveryRuntimeApply', { projectId, revision, defaultRevision, values: draft })
      saved()
    } catch (err) {
      if (!(err instanceof Failure) || err.status !== 409) throw err
      compare(await client.call('deliveryRuntime', { projectId }))
    }
  })
  return <EditorModal title={base.projectId ? '项目执行设置' : '系统执行默认值'} okText="保存设置" confirmLoading={busy}
    okButtonProps={{ disabled: !canSave }} onOk={save} onCancel={() => {
      if (!busy) dirty ? discard(close, '放弃未保存的执行设置？') : close()
    }}>
    <div className={s.stack} inert={busy}>
      <div>留空沿用{inherited}。每批实例数和超时只用于新建执行链和构建配置，已保存的配置保持原值。</div>
      <div className={s.actions}>
        <label className={s.field}>每批并行实例数
          <InputNumber aria-label="默认每批并行实例数" min={1} max={100} precision={0}
            placeholder={String(base.defaults.parallel)} value={draft.parallel || null}
            onChange={v => edit({ ...draft, parallel: v ?? 0 })} />
        </label>
        <label className={s.field}>构建超时（秒）
          <InputNumber aria-label="默认构建超时" min={1} max={1800} precision={0}
            placeholder={String(base.defaults.buildTimeout)} value={draft.buildTimeout || null}
            onChange={v => edit({ ...draft, buildTimeout: v ?? 0 })} />
        </label>
      </div>
      <label className={s.field}>构建工作目录
        <Input aria-label="构建工作目录" allowClear maxLength={512} placeholder={base.defaults.workspaceRoot}
          value={draft.workspaceRoot} status={valid ? undefined : 'error'} onChange={e => edit({ ...draft, workspaceRoot: e.target.value })} />
      </label>
      {!valid && <Alert type="error" title="请填写绝对路径或以 ~/ 开头的目录。目录名可以含文字、数字、空格、点、短横线和下划线，不能跳转到上级目录。" />}
      <div className={s.muted}>下次构建起，在构建服务器的指定目录内按项目、运行分别创建临时目录，结束后清理。请确认连接账号可写，路径中没有符号链接。</div>
      <div className={s.wrap}>{inherited}　{options(base.defaults)}</div>
      <div><Button size="small" onClick={() => { clear(); edit(blank) }}>全部沿用{inherited}</Button></div>
      {error && <Alert type="error" title={error} />}
      {conflict && <Alert type="warning" title="设置已被更新，本次未保存" description={<div className={s.stack}>
        <div className={s.wrap}>最新生效值　{options(conflict.effective)}</div>
        {conflict.editable ? <div className={s.actions}>
          <Button onClick={() => { update(conflict); edit(conflict.values); compare(undefined) }}>载入最新设置</Button>
          <Button onClick={() => { update(conflict); compare(undefined) }}>保留我的草稿并重新核对</Button>
        </div> : '已失去编辑权限，请关闭后刷新。'}
      </div>} />}
    </div>
  </EditorModal>
}

export default function ExecutionSettings({ client, projectId = '' }: { client: Client; projectId?: string }) {
  const { data, error, reload } = useQuery(client, 'deliveryRuntime', { projectId })
  const [edit, open] = useState<DeliveryRuntime>()
  const title = projectId ? '执行设置' : '系统执行默认值'
  if (error) return <Alert type="warning" title={'无法读取' + title} action={<Button onClick={reload}>重新读取</Button>} />
  if (!data || data.projectId !== projectId) return <LoadState state="loading" />
  const source = (key: keyof DeliveryOptions) => data.values[key] ? '' : projectId ? ' · 继承系统' : ' · 安装默认'
  return <Panel title={title} extra={data.editable && <Button onClick={() => open(data)}>编辑{title}</Button>}>
    <div className={s.row}><span className={s.grow}>新建多机部署</span>每批 {data.effective.parallel} 台{source('parallel')}</div>
    <div className={s.row}><span className={s.grow}>新建构建配置</span>超时 {data.effective.buildTimeout} 秒{source('buildTimeout')}</div>
    <div className={s.row}><span className={s.grow}>构建工作目录</span><span className={s.wrap}>{data.effective.workspaceRoot}{source('workspaceRoot')}</span></div>
    {!projectId && <div className={s.row}>
      <span className={s.grow}>适用于当前空间内未单独设置这些选项的项目。</span>
      <ArtifactRetention client={client} />
    </div>}
    {edit && edit.projectId === projectId && <Editor client={client} initial={edit} close={() => open(undefined)}
      saved={() => { open(undefined); reload() }} />}
  </Panel>
}
