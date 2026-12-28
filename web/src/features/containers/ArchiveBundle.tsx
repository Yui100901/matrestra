import { useState } from 'react'
import { Alert, Button, Checkbox, Modal, Tag } from 'antd'
import { DownloadOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { ContainerOperation, ImageArchivePreview } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import { Code, stamp } from './Common'
import s from '../../patterns/Fields.module.css'

export const bundleLimit = 2 * 1024 ** 3
export const shortImage = (s: string) => s.replace(/^sha256:/, '').slice(0, 12)

export function useArchiveGrant(client: Client, item: ContainerOperation) {
  const grants = useRead(client, 'capabilities', !!item.projectId)
  const server = useQuery(client, 'serverDocker', { id: item.host.targetId.slice('server.'.length) }, !item.projectId)
  return item.projectId ? grants.data?.objects.some(v => v.module === 'containers' && v.id === item.projectId &&
    v.actions.includes('containers.archive')) : server.data?.canArchive
}

export function saveArchive(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = name
  link.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 60000)
}

export function BundleContents({ checked, value, change, busy }: {
  checked: string[]; value: ImageArchivePreview; change: (items: string[]) => void; busy: boolean
}) {
  const ids = value.items.flatMap(v => v.packageId ? [v.packageId] : [])
  return <div className={s.stack}>
    <div className={s.note}>
      <strong>归档中的镜像 · {value.items.length} 项</strong> · {value.gzip ? 'tar.gz' : 'tar'} · {value.bytes.toLocaleString()} 字节
      <Code label="文件 SHA-256" value={value.digest} />
      <div>已加密保存可用镜像，尚未写入服务器。原标签仅供核对，导入后可另行添加。</div>
    </div>
    <Checkbox disabled={busy || !ids.length} checked={!!ids.length && checked.length === ids.length}
      onChange={e => change(e.target.checked ? ids : [])}>选择全部兼容镜像 · {ids.length} 项</Checkbox>
    {value.items.map(item => <div key={item.image} className={s.row}>
      <Checkbox disabled={busy || !item.packageId} checked={!!item.packageId && checked.includes(item.packageId)}
        aria-label={'导入镜像 ' + shortImage(item.image)}
        onChange={e => { if (item.packageId) change(e.target.checked ? [...checked, item.packageId] : checked.filter(id => id !== item.packageId)) }} />
      <div className={s.grow}>
        <strong>{item.tags.join('、') || '无标签镜像'}</strong> · {item.platform}
        {!item.packageId && <Tag color="warning">与当前服务器架构不符</Tag>}
        <Code label="镜像 ID" value={item.image} />
        <Code label="清单摘要" value={item.manifest} />
      </div>
    </div>)}
  </div>
}

type Download = { client: Client; items: ContainerOperation[] }

export function BundleDownload({ client, items }: Download) {
  const success = items.filter(v => v.kind === 'export' && v.state === 'success' && !!v.packageId)
  return success.length ? <Selection key={success.map(v => v.id).join()} client={client} items={success} /> : null
}

function Selection({ client, items }: Download) {
  const allowed = useArchiveGrant(client, items[0]!)
  const [visible, show] = useState(false)
  const [checked, choose] = useState<string[]>([])
  const [gzip, zip] = useState(true)
  const { busy, error, run, clear } = useAction()
  if (!allowed) return null
  const selected = items.filter(v => checked.includes(v.id))
  const duplicate = new Set(selected.map(v => v.image)).size !== selected.length
  const size = selected.reduce((n, v) => n + v.bytes, 0)
  function download(rows: ContainerOperation[]) {
    void run(async () => {
      const items = rows.map(v => ({ projectId: v.projectId, id: v.id, revision: v.revision }))
      const file = await client.call('imageBundleDownload', { items, gzip })
      const name = rows.length === 1 ? 'image-' + shortImage(rows[0]!.image) : 'images-' + rows.length
      saveArchive(file, name + (gzip ? '.tar.gz' : '.tar'))
    })
  }
  return <>
    <Button icon={<DownloadOutlined aria-hidden />} onClick={() => { show(true); clear(); choose(items.length === 1 ? [items[0]!.id] : []) }}>
      下载合并或独立归档
    </Button>
    {visible && <Modal open width={680} title="下载镜像包" onCancel={() => { if (!busy) show(false) }}
      keyboard={!busy} closable={!busy} mask={{ closable: false }} footer={<div className={s.actions}>
        <Button type="primary" loading={busy} disabled={!selected.length || duplicate || size > bundleLimit || selected.length > 128}
          onClick={() => download(selected)}>{selected.length > 1 ? '合并下载 ' + selected.length + ' 项' : '下载所选镜像'}</Button>
        <Button disabled={busy} onClick={() => show(false)}>关闭</Button>
      </div>}>
      <div className={s.stack}>
        <div className={s.note}>可将本页已核验的镜像包合并为一个 Docker 归档，或逐个下载。共享镜像层只写入一次。合并前总大小和展开后的镜像层均须在 2 GiB 以内，最多 128 项。</div>
        <Checkbox disabled={busy} checked={gzip} onChange={e => zip(e.target.checked)}>gzip 压缩（.tar.gz）</Checkbox>
        <Checkbox disabled={busy} checked={selected.length === items.length}
          onChange={e => choose(e.target.checked ? items.map(v => v.id) : [])}>选择全部镜像包 · {items.length} 项</Checkbox>
        {duplicate && <Alert type="warning" title="同一镜像只能选择一个镜像包。" />}
        {size > bundleLimit && <Alert type="warning" title="合并前总大小超过 2 GiB，请减少选择。单个大包可在操作详情中下载原归档。" />}
        {error && <Alert type="error" title={error} />}
        {items.map(v => <div className={s.row} key={v.id}>
          <Checkbox disabled={busy} checked={checked.includes(v.id)} aria-label={'选择镜像包 ' + shortImage(v.image)}
            onChange={e => choose(e.target.checked ? [...checked, v.id] : checked.filter(id => id !== v.id))} />
          <div className={s.grow}>{v.host.name} · {v.host.platform} · {v.bytes.toLocaleString()} 字节
            <div className={s.muted}>{stamp(v.createdAt)}</div>
            <Code label="镜像" value={v.image} />
          </div>
          <Button disabled={busy || v.bytes > bundleLimit} onClick={() => download([v])}>单独下载</Button>
        </div>)}
      </div>
    </Modal>}
  </>
}
