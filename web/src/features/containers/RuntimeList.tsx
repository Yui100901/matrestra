import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Input, Select, Tag } from 'antd'
import { CaretRightOutlined, RedoOutlined, SearchOutlined, StopOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { ContainerHost, ContainerInventory, ContainerItem } from '../../api/generated'
import Recreate from './Recreate'
import Config from './Config'
import { PageLink } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import { Code, kind, Mounts, stamp, status, target } from './Common'
import s from '../../patterns/Fields.module.css'
import c from './RuntimeList.module.css'

type Props = {
  client: Client; hosts?: ContainerHost[]; inventory: ContainerInventory; control: boolean; canImage:boolean
  review: (record: string) => void; capture?: (item: ContainerItem) => void
  current: string; select: (id: string) => void
}
const affected = (v: ContainerItem) => v.health === 'unhealthy' || ['dead', 'restarting'].includes(v.state) ||
  v.state === 'exited' && v.exitCode !== 0

export default function RuntimeList({ client, hosts, inventory, control, canImage, review, capture, current, select }: Props) {
  const [query, search] = useState('')
  const [scope, filter] = useState('all')
  const { busy, error, run } = useAction()
  const live = useRef(true)
  useEffect(() => {
    live.current = true
    return () => { live.current = false }
  }, [])
  const { host, containers, images } = inventory
  const tags = new Map(images.map(i => [i.id, i.tags]))
  const match = query.trim().toLowerCase()
  const states = new Set(containers.map(v => v.state))
  const visible = containers.filter(v => current ? v.id === current :
    (scope === 'all' || scope === v.state || scope === 'attention' && affected(v)) &&
    (!match || [v.id, v.name, v.image, ...v.ports, ...(tags.get(v.image) ?? [])].some(t => t.toLowerCase().includes(match))))
  function prepare(item: ContainerItem, action: 'start' | 'stop' | 'restart') {
    void run(async () => {
      const preview = await client.call('containerPreview', {
        target: target(host), kind: action, reason: '控制台 · ' + kind[action], name: '', packageId: '', containerId: item.id,
      })
      if (live.current) review(preview.id)
    })
  }
  return <div className={s.stack}>
    {current ? <div className={s.actions}>
      <Button onClick={() => select('')}>全部容器</Button>
      {!visible.length && <span>指定容器已不存在或当前不可见，请重新选择。</span>}
    </div> : <>
      <div className={c.stats}>
        <button type="button" onClick={() => filter('all')} aria-pressed={scope === 'all'}>全部容器 <strong>{containers.length}</strong></button>
        <button type="button" onClick={() => filter('running')} aria-pressed={scope === 'running'}>运行中 <strong>{containers.filter(v => v.state === 'running').length}</strong></button>
        <button type="button" onClick={() => filter('attention')} aria-pressed={scope === 'attention'}>需关注 <strong>{containers.filter(affected).length}</strong></button>
      </div>
      <div className={s.actions}>
        <Input className={s.grow} prefix={<SearchOutlined />} placeholder="容器名、镜像、编号或端口" aria-label="查找容器" allowClear
          value={query} onChange={e => search(e.target.value)} />
        <Select aria-label="容器状态" value={scope} onChange={filter} className={c.state}
          options={[{ label: '全部状态', value: 'all' }, { label: '需关注', value: 'attention' },
            ...[...new Set(['running', ...states])].map(v => ({ value: v, label: status[v] ?? v }))]} />
      </div>
      {!visible.length && <div className={s.actions}>没有匹配项<Button onClick={() => { search(''); filter('all') }}>清空筛选</Button></div>}
    </>}
    {error && <Alert type="error" title="无法准备容器操作" description={error + '。请刷新清单并核对容器状态和当前权限。'} />}
    {visible.map(v => <article className={c.row} key={v.id} aria-label={v.name}>
      <div className={c.identity}>
        <div className={s.actions}>
          <button className={c.name} onClick={() => select(v.id)}>{v.name}</button>
          <Tag color={v.state === 'running' ? 'success' : 'default'}>{status[v.state] ?? v.state}</Tag>
          {v.health && <Tag color={v.health === 'healthy' ? 'success' : 'warning'}>{status[v.health] ?? v.health}</Tag>}
          {v.privileged && <Tag color="warning">特权容器</Tag>}
        </div>
        <div className={c.image}>{tags.get(v.image)?.[0] ?? v.image}</div>
        {!!v.ports.length && <div className={s.code}>{v.ports.join(' · ')}</div>}
        <small className={s.muted}>{v.id.slice(0, 12)} · 重启 {v.restartCount} 次
          {v.state === 'exited' ? ' · 退出码 ' + v.exitCode : v.startedAt > 0 && ' · 启动于 ' + stamp(v.startedAt)}</small>
      </div>
      <div className={s.actions}>
        {control && canImage && <Recreate client={client} inventory={inventory} item={v} open={review}/>}
        <Config client={client} item={v} hosts={hosts} inventory={inventory} />
        <PageLink to="logs" label="查看日志" params={host.targetId.startsWith('server.') ?
          { server: host.targetId.slice('server.'.length), container: v.name } :
          { project: host.projectId, target: host.targetId, container: v.name }} />
        {control && !v.autoRemove && <>
          {v.state === 'running' && <>
            <Button aria-label="重启" icon={<RedoOutlined />} disabled={busy} onClick={() => prepare(v, 'restart')}>重启</Button>
            <Button aria-label="停止" icon={<StopOutlined />} danger disabled={busy} onClick={() => prepare(v, 'stop')}>停止</Button>
          </>}
          {(v.state === 'exited' || v.state === 'created') &&
            <Button aria-label="启动" icon={<CaretRightOutlined />} disabled={busy} onClick={() => prepare(v, 'start')}>启动</Button>}
        </>}
        {capture && <Button disabled={busy} onClick={() => capture(v)}>预览打包</Button>}
      </div>
      <details key={current} className={c.details} open={!!current}>
        <summary>配置与挂载 · {v.mounts.length}</summary>
        <Code label="容器" value={v.id} />
        <Code label="镜像" value={v.image} />
        <div>用户 {v.user || '默认'} · 工作目录 {v.workingDir || '/'} · 网络 {v.network || '默认'}</div>
        <div>{v.readOnly ? '只读根目录' : '可写根目录'} · {v.privileged ? '特权容器' : '非特权'} · 重启策略 {v.restart || 'no'}</div>
        {v.autoRemove && <div>此容器退出后会自动删除，已禁用启停。</div>}
        {v.state === 'exited' && v.finishedAt > 0 && <div>退出于 {stamp(v.finishedAt)}</div>}
        <div className={s.muted}>启动参数 {v.arguments} 项 · 环境变量 {v.environment} 项，隐藏具体值</div>
        <Mounts items={v.mounts} />
      </details>
    </article>)}
  </div>
}
