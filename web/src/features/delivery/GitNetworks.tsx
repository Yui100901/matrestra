import { useState } from 'react'
import { Alert, Button, Input } from 'antd'
import type { Client } from '../../api/client'
import type { GitNetworkImpact, GitNetworks as Policy } from '../../api/generated'
import { useRead } from '../../patterns/useRead'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import EditorModal from '../../patterns/EditorModal'
import { LoadState } from '../../ui'
import s from '../../patterns/Fields.module.css'

const effects: Record<string, string> = { allow: '允许连接', deny: '阻止连接', preset: '仍由安装预设放行' }

function Editor({ client, initial, close, reload }: { client: Client; initial: Policy; close: () => void; reload: () => void }) {
  const [raw, type] = useState(initial.networks.join('\n'))
  const [preview, review] = useState<GitNetworkImpact>()
  const [current, update] = useState(initial)
  const [saved, notify] = useState(false)
  const { run, busy, error, clear } = useAction()
  const entries = raw.split(/[\n,，]+/).map(v => v.trim()).filter(Boolean)
  const dirty = entries.join('\n') !== current.networks.join('\n')
  useDraft(dirty)
  return <EditorModal title="Git SSH 内网放行 · 当前空间" confirmLoading={busy} onCancel={close}
    footer={<div className={s.actions}>
      {!preview ? <>
        <Button type="primary" loading={busy} disabled={!dirty || entries.length > 128} onClick={() => void run(async () => {
          review(await client.call('gitNetworksPreview', { revision: current.revision, networks: entries }))
        })}>预览放行变更</Button>
        <Button disabled={busy} onClick={close}>{dirty ? '放弃修改' : '关闭放行设置'}</Button>
      </> : <>
        <Button type="primary" danger loading={busy} onClick={() => void run(async () => {
          const next = await client.call('gitNetworksApply', { revision: current.revision, networks: preview.networks, token: preview.token })
          update(next); type(next.networks.join('\n')); review(undefined); notify(true)
        })}>确认保存</Button>
        <Button disabled={busy} onClick={() => { clear(); review(undefined) }}>返回编辑</Button>
      </>}
    </div>}>
    <div className={s.stack}>
      <span>仅适用于当前空间的 Git SSH 指纹读取、测试、浏览和检出。不会更改服务器管理、服务监控或 HTTPS 的网络设置。</span>
      {current.installed.length > 0 && <span className={s.code}>安装预设（只读） · {current.installed.join('、')}</span>}
      {!preview ? <>
        <label className={s.field}>私网 IP 或网段
          <Input.TextArea aria-label="Git SSH 私网 IP 或网段" value={raw} disabled={busy} rows={5}
            placeholder={'10.2.0.15\n192.168.20.0/24\nfd12:3456::42'}
            onChange={e => { clear(); notify(false); type(e.target.value) }} />
        </label>
        <span className={s.muted}>每行一项，最多 128 项。仅允许私有 IPv4 与 IPv6 ULA 的单个 IP 或边界对齐的网段。禁止重叠、回环、链路本地和元数据地址。留空将移除控制台添加的放行范围。</span>
        {entries.length > 128 && <Alert type="error" title="放行范围超过 128 项" />}
        {saved && <Alert type="success" title="Git SSH 内网放行已更新，下次连接生效。" />}
      </> : <>
        <Alert type="warning" title="请核对当前空间的整个变更范围" description="保存不会立即连接服务器。正式连接时重新检查全部 DNS 结果、已核验的 IP 和主机指纹。" />
        <strong>新增 {preview.added.length} 项，撤销 {preview.removed.length} 项</strong>
        {preview.added.map(ip => <div className={s.code} key={ip}>新增　{ip}</div>)}
        {preview.removed.map(ip => <div className={s.code} key={ip}>撤销　{ip}</div>)}
        {!!preview.overlaps.length && <span>与安装预设重叠　{preview.overlaps.join('、')}</span>}
        <strong>受影响的可见来源</strong>
        <span className={s.muted}>根据已核验的 IP 预览，仅列出本人可维护的项目来源。</span>
        {!preview.sources.length && <span>没有匹配的可见来源。</span>}
        {preview.sources.map(v => <div key={v.name} className={s.code}>{v.project} · {v.name} · {v.address}　{effects[v.effect]}</div>)}
      </>}
      {error && <Alert type="error" title={error} description="请核对私网地址与网段边界。如配置或权限发生变化，请重新读取后预览。"
        action={<Button onClick={reload}>重新读取</Button>} />}
    </div>
  </EditorModal>
}

export default function GitNetworks({ client }: { client: Client }) {
  const [opened, open] = useState(false)
  const { data, error, reload } = useRead(client, 'gitNetworks', opened)
  const close = () => open(false)
  return <>
    <Button onClick={() => open(true)}>Git SSH 内网放行</Button>
    {opened && (data ? <Editor key={data.revision} client={client} initial={data} reload={reload} close={close} /> :
      <EditorModal title="Git SSH 内网放行" onCancel={close} footer={null}>
        {error ? <Alert type="error" title={error} action={<Button onClick={reload}>重试读取</Button>} /> : <LoadState state="loading" />}
      </EditorModal>)}
  </>
}
