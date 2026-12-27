import { useState } from 'react'
import { Alert, Button, Input, InputNumber, Modal, Popconfirm, Tag } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import type { DeliverySourceInput } from '../../api/generated'
import type { Client } from '../../api/client'
import { useQuery } from '../../patterns/useQuery'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import s from '../../patterns/Fields.module.css'

function address(value: string) {
  try {
    const url = new URL(value)
    if (!value.startsWith('https://') || url.username || url.password || /[?#%\\\s]/.test(value) ||
      url.pathname.split('/').filter(Boolean).length < 2) return
    const short = url.pathname.replace(/\/$/, '').split('/').pop()?.replace(/\.git$/, '').toLowerCase().replace(/[^a-z0-9_]/g, '_')
    if (short) return (/^[a-z]/.test(short) ? short : 'repo_' + short).slice(0, 40)
  } catch { return }
}

type Props = { client: Client; changed: (name?: string) => Promise<void> }

export default function GitSources({ client, changed }: Props) {
  const { data, error: readError, reload } = useQuery(client, 'deliverySettings', {})
  const [draft, set] = useState<DeliverySourceInput>()
  const [existing, edit] = useState(false)
  const [custom, customize] = useState(false)
  const { busy, run, clear, error } = useAction()
  useDraft(!!draft)
  if (readError) return <Alert type="error" title={readError} action={<Button onClick={reload}>重试读取来源</Button>} />
  if (!data?.canManage) return null
  const save = (source: DeliverySourceInput, remove = false) => void run(async () => {
    await client.call('deliverySettingsApply', { revision: data.revision, source, remove })
    set(undefined)
    reload()
    await changed(!existing && !remove ? source.name : undefined)
  })
  const valid = !!draft && address(draft.url) && /^[a-z][a-z0-9_]{0,39}$/.test(draft.name)
  const duplicate = draft && !existing && data.sources.some(x => x.name === draft.name)
  return <div className={s.stack}>
    <div className={s.actions}>
      <Button type="primary" icon={<PlusOutlined />} onClick={() => {
        clear(); edit(false); customize(false); set({ url: '', name: '' })
      }}>添加 Git 仓库</Button>
      <span className={s.muted}>粘贴 HTTPS 地址。已有来源可直接选用。</span>
    </div>
    {!!data.sources.length && <details>
      <summary>当前空间的 Git 来源 · {data.sources.length}</summary>
      {data.sources.map(v => <div key={v.name} className={s.row}>
        <div className={s.grow}><strong>{v.name}</strong> · {v.repository}
          {v.managed && <div className={s.code}>{v.url}</div>}</div>
        <Button disabled={busy} onClick={() => void run(() => changed(v.name))}>选用此来源</Button>
        {v.managed ? <>
          <Button disabled={busy} onClick={() => { clear(); edit(true); set({ name: v.name, url: v.url, id: v.id, username: v.username }) }}>编辑来源</Button>
          <Popconfirm title="停用这个空间的仓库来源？" description="引用此来源的项目将无法再次检出，已保存的代码和记录保留。"
            okText="停用" cancelText="取消" onConfirm={() => save({ name: v.name, url: '' }, true)}>
            <Button danger disabled={busy}>停用</Button>
          </Popconfirm>
        </> : <Tag>安装预置</Tag>}
      </div>)}
    </details>}
    {!draft && error && <Alert type="error" title={error} action={<Button onClick={reload}>刷新来源</Button>} />}
    {draft && <Modal open title={existing ? '编辑来源' : '添加 Git 仓库'} okText={existing ? '保存修改' : '保存并选用'}
      okButtonProps={{ disabled: !valid || !!duplicate }} confirmLoading={busy} onOk={() => save({ ...draft, url: draft.url.replace(/\/$/, '') })}
      cancelText="取消" onCancel={() => { if (!busy) { clear(); set(undefined) } }}>
      <div className={s.stack}>
        <label className={s.field}>Git 仓库地址<Input aria-label="Git 仓库地址" autoFocus disabled={existing} placeholder="https://github.com/team/app.git"
          value={draft.url} onChange={e => {
            const url = e.target.value.trim()
            set({ ...draft, url, name: custom ? draft.name : address(url) || '' })
          }} /></label>
        {draft.url && !address(draft.url) && <span className={s.problem}>请使用 HTTPS 克隆地址，去掉账号、密码、查询参数和片段。</span>}
        <label className={s.field}>来源别名<Input aria-label="来源别名" disabled={existing} maxLength={40} value={draft.name}
          onChange={e => { customize(true); set({ ...draft, name: e.target.value }) }} /></label>
        {duplicate ? <span className={s.problem}>别名已登记。可以直接选用已有来源，或为新地址换一个别名。</span> :
          <span className={s.muted}>以小写字母开头，可含数字和下划线。别名始终对应同一地址。</span>}
        <label className={s.field}>私有仓库用户名（选填）<Input autoComplete="off" value={draft.username || ''} placeholder="公开仓库留空，勿粘贴令牌"
          onChange={e => set({ ...draft, username: e.target.value.trim() })} /></label>
        {draft.username && <span>在凭据库中创建用途 delivery、类型 job、目标 git.{draft.name} 的引用，在下一步绑定版本。</span>}
        <label className={s.field}>Gitea 仓库数字 ID（可选）<InputNumber precision={0} min={0} value={draft.id}
          onChange={v => set({ ...draft, id: v ?? 0 })} /></label>
        <div className={s.muted}>保存到当前空间{existing ? '，相关项目需重新核对锁定提交。' : '，自动带入当前项目草稿。核对分支和目录后保存仓库。'}</div>
        {error && <Alert type="error" title={error} />}
      </div>
    </Modal>}
  </div>
}
