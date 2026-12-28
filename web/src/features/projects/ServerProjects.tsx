import { useState } from 'react'
import { Alert, Button, Input, Modal, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { DeliveryActivity, ServerProject, ServerProjectQuery, ServerServiceRelease } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { LoadState } from '../../ui'
import { AttemptStatus, health } from './ReleaseLabels'
import s from '../../patterns/Fields.module.css'

const when = (at: number) => new Date(at).toLocaleString()
const context = (row: ServerProject) => ({ project: row.projectId, environment: row.environmentId })

function Deployment({ row, item }: { row: ServerProject; item: ServerServiceRelease }) {
  const base = { ...context(row), tab: 'delivery', focusService: item.service }
  const service = { ...base, panel: 'services' }
  const { active, latest, lastFailure, images } = item
  const same = latest && active?.id === latest.id
  function open(attempt: DeliveryActivity) {
    const run = attempt.run
    return run ? <PageLink to="projects" label="定位部署步骤" params={{ ...base, panel: 'chains',
      chain: run.graphId, version: String(run.version), run: run.runId, attempt: attempt.id }} /> :
      <PageLink to="projects" label="查看部署记录" params={{ ...base, panel: 'deploy', deployment: attempt.id }} />
  }

  return <div className={s.row} role="group" aria-label={item.name}>
    <div className={s.grow}>
      <div className={s.actions}>
        <PageLink to="projects" params={service} label={item.name} />
        <Tag>{item.service}</Tag>
        {item.targetName !== item.name && <span className={s.muted}>{item.targetName}</span>}
        <PageLink to="projects" label="实机版本核对"
          params={{ ...service, versionTarget: item.targetId + '@' + item.revision }} />
      </div>
      {active ? <div className={s.actions}>
        <PageLink to="projects" label={'已激活版本 · ' + active.id.slice(-8)}
          params={{ ...base, panel: 'deploy', deployment: active.id }} />
        <span className={active.health === 'failed' ? s.problem : s.muted}>{health[active.health]}</span>
        <time dateTime={new Date(active.at).toISOString()}>{when(active.at)}</time>
        {same && <AttemptStatus value={latest.status} />}
        {same && latest.run && open(latest)}
      </div> : !images?.length && <span className={s.muted}>暂无可见的激活记录</span>}
      {latest && !same && <div className={s.actions}>
        <span>最近部署尝试</span><AttemptStatus value={latest.status} />
        <time dateTime={new Date(latest.at).toISOString()}>{when(latest.at)}</time>{open(latest)}
      </div>}
      {lastFailure && <div className={s.actions}>
        <span>最近失败</span><AttemptStatus value={lastFailure.status} />
        <time dateTime={new Date(lastFailure.at).toISOString()}>{when(lastFailure.at)}</time>{open(lastFailure)}
      </div>}
      {!!images?.length && <details>
        <summary>发布镜像记录 · {images.length} 个容器</summary>
        {images.map(image => <div key={image.name} className={s.code}>
          {image.stack && image.stack + '/' + image.service + ' · '}{image.name} · {image.digest}
        </div>)}
        <span className={s.muted}>以上为发布时的预期镜像。请通过实机版本核对查看运行中的镜像。</span>
      </details>}
    </div>
  </div>
}

export default function ServerProjects({ client, source, name, close }: {
  client: Client; source: ServerProjectQuery; name: string; close: () => void
}) {
  const [keyword, filter] = useState('')
  const [offset, page] = useState(0)
  const { links } = useNavigation()
  const delivery = links.some(v => v.id === 'delivery')
  const { data, error, reload } = useQuery(client, 'serverProjects', { ...source, keyword, offset })
  return <Modal open width={850} title={name + ' · 项目与部署'} footer={null} onCancel={close}
    styles={{ body: { maxHeight: '70vh', overflowY: 'auto' } }}>
    <div className={s.stack}>
      <div className={s.actions}>
        <Input.Search allowClear aria-label="筛选项目引用" className={s.grow} placeholder="项目、环境或服务器名称"
          onSearch={value => { filter(value.trim()); page(0) }} />
        <Button onClick={reload}>刷新引用</Button>
        {offset > 0 && <Button onClick={() => page(offset - 20)}>上一页引用</Button>}
        {data?.more && <Button onClick={() => page(offset + 20)}>下一页引用</Button>}
      </div>
      {error ? <Alert type="warning" title={error} description="请确认服务器、分组和项目的读取权限。成员已变更时，请返回清单刷新。" /> :
        !data ? <LoadState state="loading" /> :
          !data.items.length ? <span className={s.muted}>{keyword ? '没有匹配的项目引用。' : '本页没有可见的项目引用。'}</span> :
            data.items.map(row => <section key={[row.projectId, row.environmentId, row.serverId].join('/')} aria-label={row.project + ' · ' + row.environment}>
              <div className={s.actions}>
                <strong>{row.project}</strong> <Tag color="blue">{row.environment}</Tag>
                {source.groupId && <PageLink to="servers" label={row.server} params={{ server: row.serverId }} />}
                <PageLink to="projects" params={{ ...context(row), tab: 'resources' }} label="查看项目引用" />
              </div>
              {delivery && row.services?.map(item => <Deployment key={item.targetId} row={row} item={item} />)}
            </section>)}
    </div>
  </Modal>
}
