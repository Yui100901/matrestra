import { useState } from 'react'
import { Alert, Button, Input, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { ServiceNetworks } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import { Review } from '../../patterns/Review'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { useRead } from '../../patterns/useRead'
import { LoadState, PageHeader, Panel } from '../../ui'
import s from '../../patterns/Fields.module.css'

function Editor({ client, initial, reload }: { client: Client; initial: ServiceNetworks; reload: () => void }) {
  const [current, setCurrent] = useState(initial)
  const [raw, type] = useState(initial.networks.join('\n'))
  const [preview, show] = useState(false)
  const [saved, notify] = useState(false)
  const { busy, run, error, clear } = useAction()
  const entries = raw.split(/[\s,，]+/).filter(Boolean).map(v => v.includes('/') ? v : v + '/32')
  const added = entries.filter(v => !current.networks.includes(v))
  const removed = current.networks.filter(v => !entries.includes(v))
  const dirty = added.length + removed.length > 0
  useDraft(dirty)
  const invalid = entries.length > 128 ? '一次最多保存 128 项。' :
    new Set(entries).size !== entries.length ? '有重复的地址，请合并后再保存。' :
      entries.some(v => !/^(10\.|172\.(1[6-9]|2\d|3[01])\.|192\.168\.)[\d.]+\/\d+$/.test(v))
        ? '仅支持私有 IPv4 地址或其 CIDR 网段。' : ''
  return <Panel title="内网放行" extra={<Tag>当前空间 · {current.networks.length} 项</Tag>}>
    <div className={s.stack}>
      <span>允许本空间的 HTTP 和 HTTPS 探测访问指定内网目标。优先填写单个 IP，只有同一网段的服务都需要探测时才填写 CIDR。</span>
      <label className={s.field}>内网地址或网段
        <Input.TextArea aria-label="内网地址或网段" rows={6} spellCheck={false} value={raw} disabled={busy}
          placeholder={'192.168.1.20\n10.10.0.0/24'} onChange={e => { type(e.target.value); notify(false); clear() }} />
      </label>
      <span className={s.muted}>一行一个，支持 10.0.0.0/8、172.16.0.0/12、192.168.0.0/16 内的地址。网段从网络地址开始，不能互相重叠。留空保存可撤销所有空间放行。</span>
      {current.installed > 0 && <Alert type="info" title={'另有 ' + current.installed + ' 项宿主预设，修改本页不影响这些预设。'} />}
      {invalid && <Alert type="warning" title={invalid} />}
      {saved && <Alert type="success" title="已更新内网放行，下次探测直接生效。" />}
      {error && !preview && <Alert type="warning" title={error} action={<Button onClick={reload}>重新读取</Button>} />}
      <div className={s.actions}>
        <Button type="primary" disabled={busy || !dirty || !!invalid} onClick={() => show(true)}>预览放行变更</Button>
        <Button disabled={busy} onClick={() => { type(current.networks.join('\n')); clear(); notify(false) }}>撤销编辑</Button>
      </div>
    </div>
    <Review open={preview} title="确认探测范围" action="确认保存" danger="变更将影响当前空间中已有的定时策略和手动探测。保存不会直接连接目标。"
      disabled={busy} error={error && error + '。请核对地址、网段边界和重叠情况。其他人已修改时请重新读取。'}
      close={() => { if (!busy) show(false) }} confirm={() => void run(async () => {
        const next = await client.call('serviceNetworksApply', { revision: current.revision, networks: entries })
        setCurrent(next)
        type(next.networks.join('\n'))
        notify(true)
        show(false)
      })}>
      <strong>新增 {added.length} 项，撤销 {removed.length} 项</strong>
      {added.map(v => <div key={v} className={s.code}>新增　{v}</div>)}
      {removed.map(v => <div key={v} className={s.code}>撤销　{v}</div>)}
    </Review>
  </Panel>
}

export default function Networks({ client, allowed }: { client: Client; allowed: boolean }) {
  const { data, error, reload } = useRead(client, 'serviceNetworks', allowed)
  return <div className={s.stack}>
    <PageHeader title="服务监控" actions={<PageLink to="services" label="返回服务目录" />} />
    {!allowed ? <Alert type="warning" title="仅获准管理模块的管理员可维护本空间的内网放行。" /> :
      error ? <Alert type="error" title={error} action={<Button onClick={reload}>重试</Button>} /> :
      data ? <Editor key={data.revision} client={client} initial={data} reload={() => void reload()} /> : <LoadState state="loading" />}
  </div>
}
