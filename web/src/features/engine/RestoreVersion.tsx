import { useState } from 'react'
import { Alert, Button } from 'antd'
import type { Client } from '../../api/client'
import type { GraphRecord, PublishedGraph } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import CopyableID from '../../patterns/CopyableID'
import { Panel } from '../../ui'
import Compare from './Compare'
import { restoreRequest } from './versionRestore'
import s from '../../patterns/Fields.module.css'

export function useRestoration(reload: () => void) {
  const [busy, pending] = useState(false)
  const [result, report] = useState<{ id: string; revision: number; version: number }>()
  return {
    busy, pending, result,
    refresh: (next?: typeof result) => { report(next); reload() },
  }
}

export default function RestoreVersion({ client, graph, source, close, flow }: {
  client: Client; graph: GraphRecord; source: PublishedGraph; close: () => void; flow: ReturnType<typeof useRestoration>
}) {
  const current = useQuery(client, 'graphDetail', { id: graph.id, version: 0 })
  const request = restoreRequest(graph, source, current.data)
  const { version, revision, digest } = source.release
  const action = useAction()
  const save = () => action.run(async () => {
    if (!request) return
    flow.pending(true)
    try {
      const result = await client.call('graphRestore', request)
      flow.refresh({ id: result.id, version, revision: result.revision })
    } finally {
      flow.pending(false)
    }
  })
  return <Panel title={'核对恢复 · v' + version + ' → 草稿修订 ' + (graph.revision + 1)}>
    <div className={s.stack}>
      <Alert type="warning" title={'将替换「' + graph.name + '」当前草稿修订 ' + graph.revision}
        description={'保留当前名称和最新发布版 v' + graph.latest + '。这次操作不会发布、运行或更改触发规则。'} />
      <div>来源 · v{version} · 修订 {revision} · {source.release.name} · {new Date(source.release.publishedAt).toLocaleString()}</div>
      <div>版本摘要 <CopyableID value={digest} label="复制恢复版本摘要" /></div>
      <div className={s.note}>只保留一个替换前的草稿，原有恢复点会被覆盖。下次保存或发布前，可在画布中取回。历史资源引用保持原版本，发布前请重新核对权限和绑定。</div>
      <strong>当前草稿 → 恢复后的草稿</strong>
      <Compare before={graph.draft} draft={source.plan.draft} />
      {!current.error && !current.data && <span role="status">正在核对草稿修订和项目权限…</span>}
      {(action.error || current.error || current.data && !request) && <Alert type="warning"
        title={action.error || current.error || '草稿、发布版本或权限已变化，请刷新后重新比较。'}
        description={action.error && '请先刷新核对当前修订、步骤版本和配置权限。'}
        action={<Button onClick={() => flow.refresh()}>刷新并重新比较</Button>} />}
      <div className={s.actions}>
        <Button onClick={close} disabled={action.busy}>取消恢复</Button>
        <Button danger type="primary" loading={action.busy} disabled={!request || !!action.error} onClick={save}>确认恢复到草稿</Button>
      </div>
    </div>
  </Panel>
}
