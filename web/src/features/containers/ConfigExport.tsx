import { useLayoutEffect, useMemo, useRef, useState } from 'react'
import { Alert, Button, Modal, Radio, Select } from 'antd'
import type { Client } from '../../api/client'
import type { ContainerHost, ContainerInventory, ContainerItem } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { sameHost, target } from './Common'
import { configDraft, maxExport, type ConfigDraft, type ConfigFormat } from './runtimeConfig'
import s from '../../patterns/Fields.module.css'
import c from './RuntimeList.module.css'

function download(value: string, format: ConfigFormat) {
  const compose = format === 'compose'
  const url = URL.createObjectURL(new Blob([value], { type: (compose ? 'application/yaml' : 'text/plain') + ';charset=utf-8' }))
  const link = document.createElement('a')
  link.href = url
  link.download = compose ? 'compose.template.yaml' : 'docker-run.txt'
  link.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 60000)
}

type PreviewProps = { client: Client; host: ContainerHost; ids: string[]; only?: ConfigFormat }

// Reuse the authorized inventory reader for the preview and for every
// export. The second read must produce the exact same visible draft.
export function ConfigPreview({ client, host, ids, only }: PreviewProps) {
  const scope = JSON.stringify([host, ids])
  const query = useQuery(client, 'containerInventory', target(host), true, scope)
  const [format, choose] = useState<ConfigFormat>(only ?? 'compose')
  const [denied, deny] = useState('')
  const [copied, report] = useState(false)
  const [busy, pending] = useState(false)
  const request = useRef<AbortController | null>(null)
  useLayoutEffect(() => {
    function hide() {
      if (!document.hidden) return
      request.current?.abort()
      pending(false)
      deny('页面已切至后台，请重新读取配置。')
    }
    document.addEventListener('visibilitychange', hide)
    return () => {
      document.removeEventListener('visibilitychange', hide)
      request.current?.abort()
    }
  }, [client, scope])
  const draft = useMemo(() => {
    if (!query.data || !sameHost(host, query.data.host)) return
    try { return configDraft(query.data, ids) } catch { return }
  }, [query.data, host, ids])

  async function exportDraft(preview: ConfigDraft, method: 'copy' | 'file') {
    if (busy || document.hidden) return
    request.current?.abort()
    const controller = new AbortController()
    request.current = controller
    const stale = () => controller.signal.aborted || client.signal.aborted || document.hidden
    pending(true)
    report(false)
    try {
      const current = await client.call('containerInventory', target(host), undefined, controller.signal)
      if (stale()) return
      if (!sameHost(host, current.host) || JSON.stringify(configDraft(current, ids)) !== JSON.stringify(preview)) {
        deny('服务器、容器或可见配置已变化，未导出。请重新读取并核对。')
        return
      }
      const value = preview[format]
      if (method === 'file') download(value, format)
      else {
        try { await navigator.clipboard.writeText(value) }
        catch { if (!stale()) deny('浏览器未允许复制，请重新读取后下载文件。'); return }
        if (!stale()) report(true)
      }
    } catch {
      if (!stale()) deny('无法重新核对清单或权限，未导出。请检查服务器连接和访问权限。')
    } finally {
      if (request.current === controller && !stale()) pending(false)
    }
  }

  const error = denied || query.error || (query.data && !draft ? '当前服务器或容器标识已变化，请刷新清单后重新选择。' : '')
  const reload = <Button disabled={busy} onClick={() => { deny(''); report(false); query.reload() }}>重新读取</Button>
  if (error) return <Alert type="warning" title={error} action={reload} />
  if (!draft) return <span role="status">正在核对服务器和容器配置</span>
  return <div className={s.stack}>
    <div className={s.actions}>
      <strong>可导出 {draft.entries.length} / {ids.length} 个容器</strong>
      {reload}
    </div>
    {draft.issues.map(v => <Alert key={v.id} type="warning" title={v.id.slice(0, 12) + ' · ' + v.reason + '，未纳入草稿'} />)}
    {!!draft.entries.length && <>
      <Alert type="warning" title="仅供编辑参考" description="使用此服务器的镜像 ID。草稿不含启动命令、变量值、宿主机路径、标签和安全设置。请补填实际值，核对网络、端口和命名卷，确认容器名可用后再使用。" />
      {draft.entries.map(v => <div key={v.id} className={s.code}>
        <strong>{v.name}</strong> · {v.id.slice(0, 12)} · 服务 {v.service}
        {v.notes.length > 0 && <div className={s.problem}>{v.notes.join('。')}</div>}
      </div>)}
      <div className={s.actions}>
        {!only && <Radio.Group aria-label="草稿格式" value={format} disabled={busy}
          onChange={e => { choose(e.target.value); report(false) }} optionType="button"
          options={[{ label: 'Compose 草稿', value: 'compose' }, { label: 'docker run 文本', value: 'run' }]} />}
        <Button disabled={busy} onClick={() => void exportDraft(draft, 'copy')}>复制草稿</Button>
        <Button type="primary" disabled={busy} onClick={() => void exportDraft(draft, 'file')}>
          {format === 'compose' ? '下载模板' : '下载 docker run 文本'}
        </Button>
        {busy && <span role="status">正在复核权限和配置</span>}
        {copied && <span role="status">已复制</span>}
      </div>
      <pre className={c.preview} aria-label="配置文本">{draft[format]}</pre>
    </>}
  </div>
}

type Props = { client: Client; inventory: ContainerInventory; visible: ContainerItem[] }

export default function ConfigExport({ client, inventory, visible }: Props) {
  const [open, show] = useState(false)
  const [ids, set] = useState<string[]>([])
  const [submitted, submit] = useState<string[]>()
  function select(next: string[]) { set(next); submit(undefined) }
  return <>
    <Button onClick={() => { select([]); show(true) }}>导出容器配置</Button>
    {open && <Modal open title={'导出容器配置 · ' + inventory.host.name} width={850} footer={null} onCancel={() => show(false)}>
      <div className={s.stack}>
        <label>同一服务器的容器 · 已选 {ids.length} / {maxExport}</label>
        <Select aria-label="导出容器" mode="multiple" allowClear maxCount={maxExport} value={ids} onChange={select}
          placeholder="按容器名或编号查找" showSearch={{ optionFilterProp: 'label' }}
          options={inventory.containers.map(v => ({ value: v.id, label: v.name + ' · ' + v.id.slice(0, 12) }))} />
        <div className={s.actions}>
          <Button disabled={!visible.length || visible.length > maxExport} onClick={() => select(visible.map(v => v.id))}>
            选中筛选结果（{visible.length}）
          </Button>
          <Button type="primary" disabled={!ids.length || ids.length > maxExport || !!submitted} onClick={() => submit([...ids])}>
            读取配置
          </Button>
        </div>
        {submitted && <ConfigPreview client={client} host={inventory.host} ids={submitted} />}
      </div>
    </Modal>}
  </>
}
