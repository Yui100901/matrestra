import { useEffect, useState } from 'react'
import { Alert, Button, Checkbox, Input, InputNumber, Modal, Popconfirm, Tag } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import type { DeliverySourceInput, GitObservation } from '../../api/generated'
import { Failure, type Client } from '../../api/client'
import { useQuery } from '../../patterns/useQuery'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import GitNetworks from './GitNetworks'
import s from '../../patterns/Fields.module.css'

function address(value: string) {
  try {
    if (value.length > 2048 || /[?#%\\\s]/.test(value) || /\/\.{1,2}\//.test(value)) return
    const scp = value.match(/^([a-z0-9_][a-z0-9_.-]*@[a-z0-9.-]+):([^/].+)$/i)
    const ssh = !!scp || value.startsWith('ssh://')
    const url = new URL(scp ? 'ssh://' + scp[1] + '/' + scp[2] : value)
    if ((!ssh && (!value.startsWith('https://') || url.username)) || url.password || !url.hostname) return
    if (ssh && (!/^[a-z0-9_][a-z0-9_.-]{0,63}$/i.test(url.username || 'git') ||
      /^(root|administrator|gh[pousr]_.*|github_pat_.*|glpat-.*|gitea_.*|[0-9a-f]{40,})$/i.test(url.username))) return
    const parts = url.pathname.replace(/\/$/, '').slice(1).split('/')
    if (parts.length < 2 || parts.some(p => !p || (ssh && !/^[a-z0-9_.][a-z0-9_+.-]{0,254}$/i.test(p)))) return
    const short = parts.pop()?.replace(/\.git$/, '').toLowerCase().replace(/[^a-z0-9_]/g, '_')
    if (short) return { ssh, name: (/^[a-z]/.test(short) ? short : 'repo_' + short).slice(0, 40) }
  } catch { return }
}

type Props = { client: Client; projectId: string; changed: (name?: string) => Promise<void>; initial?: boolean }

export default function GitSources({ client, projectId, changed, initial }: Props) {
  const { data, error: readError, reload } = useQuery(client, 'deliverySettings', { projectId })
  const [draft, set] = useState<DeliverySourceInput>()
  const [existing, edit] = useState(false)
  const [custom, customize] = useState(false)
  const [seen, observe] = useState<GitObservation>()
  const [checked, check] = useState(false)
  const { busy, run, clear, error } = useAction()
  const probe = useAction()
  const waiting = busy || probe.busy
  const url = draft?.url.replace(/\/$/, '') || ''
  const parsed = address(url)
  const ssh = parsed?.ssh
  useDraft(!!draft)
  useEffect(() => {
    observe(undefined); check(false)
  }, [url, draft?.name, data?.revision, projectId])
  useEffect(() => {
    if (!seen) return
    const id = window.setTimeout(() => { observe(undefined); check(false) }, 120000)
    return () => clearTimeout(id)
  }, [seen])
  if (readError) return <Alert type="error" title={readError} action={<Button onClick={reload}>重试读取来源</Button>} />
  if (!data?.canManage) return null
  const save = (source: DeliverySourceInput, remove = false) => void run(async () => {
    await client.call('deliverySettingsApply', { revision: data.revision, source, remove })
    set(undefined)
    reload()
    await changed(!existing && !remove ? source.name : undefined)
  })
  const valid = !!draft && !!parsed && /^[a-z][a-z0-9_]{0,39}$/.test(draft.name)
  const duplicate = draft && !existing && data.sources.some(x => x.name === draft.name)
  const expected = existing && data.sources.find(v => v.name === draft?.name)
  const mismatch = expected && seen && (seen.fingerprint !== expected.fingerprint || seen.address !== expected.address)
  return <div className={s.stack}>
    <div className={s.actions}>
      <Button type="primary" icon={<PlusOutlined />} onClick={() => {
        clear(); probe.clear(); edit(false); customize(false); set({ url: '', name: '', projectId })
      }}>添加 Git 仓库</Button>
      {!initial && <GitNetworks client={client} />}
      <span className={s.muted}>粘贴 HTTPS 或 SSH 地址。已有来源可直接选用。</span>
    </div>
    {!!data.sources.length && <details>
      <summary>可选的 Git 来源 · {data.sources.length}</summary>
      {data.sources.map(v => <div key={v.name} className={s.row}>
        <div className={s.grow}><strong>{v.name}</strong> · {v.repository} <Tag>{v.projectId ? '仅当前项目' : '空间可用'}</Tag>
          {v.managed && <div className={s.code}>{v.url}</div>}
          {v.fingerprint && <div className={s.code}>{v.address} · {v.algorithm} · {v.fingerprint}</div>}</div>
        <Button disabled={waiting} onClick={() => void run(() => changed(v.name))}>选用此来源</Button>
        {!initial && (v.managed ? <>
          <Button disabled={waiting} onClick={() => {
            clear(); probe.clear(); edit(true); set({ name: v.name, url: v.url, id: v.id, projectId: v.projectId, username: v.fingerprint ? undefined : v.username })
          }}>编辑来源</Button>
          <Popconfirm title={'停用' + (v.projectId ? '当前项目' : '当前空间') + '的仓库来源？'} description="引用此来源的项目将无法再次检出，已保存的代码和记录保留。"
            okText="停用" cancelText="取消" onConfirm={() => save({ name: v.name, url: '', projectId: v.projectId }, true)}>
            <Button danger disabled={waiting}>停用</Button>
          </Popconfirm>
        </> : <Tag>安装预置</Tag>)}
      </div>)}
    </details>}
    {!draft && error && <Alert type="error" title={error} action={<Button onClick={reload}>刷新来源</Button>} />}
    {draft && <Modal open title={existing ? '编辑来源' : '添加 Git 仓库'} okText={existing ? '保存修改' : '保存并选用'}
      okButtonProps={{ disabled: !valid || !!duplicate || probe.busy || (!!ssh && (!seen || !checked || !!mismatch)) }} confirmLoading={busy}
      onOk={() => save(ssh ? { name: draft.name, id: draft.id, projectId, url, algorithm: seen?.algorithm, fingerprint: seen?.fingerprint, address: seen?.address, observation: seen?.ticket.token } : { ...draft, url })}
      cancelText="取消" onCancel={() => { if (!waiting) { clear(); set(undefined) } }}>
      <div className={s.stack}>
        <label className={s.field}>Git 仓库地址<Input aria-label="Git 仓库地址" autoFocus autoComplete="off" disabled={existing || waiting} placeholder="https://git.example.com/team/app.git 或 git@host:team/app.git"
          value={draft.url} onChange={e => {
            const url = e.target.value.trim()
            clear(); probe.clear()
            set({ ...draft, url, name: custom ? draft.name : address(url)?.name || '', username: undefined })
          }} /></label>
        {draft.url && !parsed && <span className={s.problem}>请输入 HTTPS、ssh://git@主机:端口/组织/仓库.git 或 git@主机:组织/仓库.git 地址，去掉密码、令牌、查询参数和片段。</span>}
        <label className={s.field}>来源别名<Input aria-label="来源别名" disabled={existing || waiting} maxLength={40} value={draft.name}
          onChange={e => { customize(true); set({ ...draft, name: e.target.value }) }} /></label>
        {duplicate ? <span className={s.problem}>别名已登记。可以直接选用已有来源，或为新地址换一个别名。</span> :
          <span className={s.muted}>以小写字母开头，可含数字和下划线。别名始终对应同一地址和项目范围。</span>}
        {initial ? <span className={s.muted}>新来源仅当前项目可选用。</span> :
          <Checkbox disabled={existing || !!ssh || waiting} checked={!!ssh || !!draft.projectId}
            onChange={e => set({ ...draft, projectId: e.target.checked ? projectId : undefined })}>仅当前项目可选用</Checkbox>}
        {ssh ? <>
          <div className={s.actions}>
            <Button disabled={!valid || !!duplicate || busy} loading={probe.busy} onClick={() => void probe.run(async () => {
              observe(undefined); check(false); clear()
              try {
                observe(await client.call('gitObserve', { projectId, name: draft.name, url, revision: data.revision }))
              } catch (e) {
                if (e instanceof Failure && e.code === 'source_fetch') e.message = '读取指纹失败。请核对 SSH 地址、端口和网络。内网 Git 需由安装管理员允许对应网段。'
                throw e
              }
            })}>读取 SSH 指纹</Button>
            <span className={s.muted}>仅核对主机身份，不发送私钥。</span>
          </div>
          {seen && <div className={s.code}>{seen.address} · {seen.algorithm} · {seen.fingerprint}</div>}
          {mismatch ? <Alert type="error" title="IP 或指纹与原登记不符。请核对主机身份，确认变更后使用新别名和新凭据引用。" /> :
            seen && <Checkbox checked={checked} onChange={e => check(e.target.checked)}>我已与仓库管理员核对指纹（两分钟内有效）</Checkbox>}
          {probe.error && <Alert type="error" title={probe.error} action={!initial && <GitNetworks client={client} />} />}
        </> : <label className={s.field}>私有仓库用户名（选填）<Input autoComplete="off" value={draft.username || ''} placeholder="公开仓库留空，勿粘贴令牌"
          onChange={e => set({ ...draft, username: e.target.value.trim() })} /></label>}
        {(ssh || draft.username) && <span>在凭据库中为{ssh ? '只读 SSH 私钥' : '访问令牌'}创建用途 delivery、类型 job、目标 git.{draft.name} 的引用，在下一步绑定版本。</span>}
        {!initial && <label className={s.field}>Gitea 仓库数字 ID（可选）<InputNumber precision={0} min={0} value={draft.id}
          onChange={v => set({ ...draft, id: v ?? 0 })} /></label>}
        <div className={s.muted}>{existing ? '修改后需重新核对锁定提交。' : '将来源带入项目草稿，可先测试连接、选择分支，再保存仓库。'}</div>
        {error && <Alert type="error" title={error} action={<Button onClick={reload}>刷新来源</Button>} />}
      </div>
    </Modal>}
  </div>
}
