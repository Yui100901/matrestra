import { useState } from 'react'
import { Alert, Button, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { RepoChoice, RepoPage, RepoSpec } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { useAction } from '../../patterns/useAction'
import RepositoryBrowser from './RepositoryBrowser'
import { checkoutFailure } from './Capacity'
import s from '../../patterns/Fields.module.css'

const labels: Record<string, string> = { branch: '分支', tag: '标签', sha: '提交' }

export function RepositoryCheckout({ client, page, busy, locked }: {
  client: Client; page: RepoPage; busy: boolean; locked: (id: string) => void
}) {
  const [open, show] = useState(false)
  const [choices, change] = useState<RepoChoice[]>([])
  const action = useAction()
  const disabled = busy || action.busy
  if (!page.canManage || !page.canCheckout || !page.set.items.length) return null
  function update(alias: string, value?: RepoChoice) {
    change(items => [...items.filter(v => v.alias !== alias), ...(value ? [value] : [])])
    action.clear()
  }
  async function checkout() {
    const { projectId, revision } = page.set
    const value = await client.call('repoLock', { projectId, revision, choices }).catch(checkoutFailure)
    locked(value.id)
    show(false)
  }
  return <div className={s.stack}>
    <Button aria-expanded={open} size="small" disabled={disabled} onClick={() => show(!open)}>{open ? '收起本次仓库选择' : '按分支或提交锁定'}</Button>
    {open && <div className={s.note}>
      <p>为本次执行选择版本。未调整的仓库沿用项目配置，其他执行链不受影响。</p>
      {page.set.items.map(item => {
        const value = choices.find(v => v.alias === item.alias)
        return <div key={item.alias} className={s.row}>
          <div className={s.grow}>
            <strong>{item.alias}</strong> · {item.directory} <Tag>{value ? '本次选择' : '项目默认'}</Tag>
            <div>{labels[value?.kind || item.kind]} · {value?.ref || item.ref}</div>
            {value && <div className={s.code}>提交 · {value.commit}</div>}
          </div>
          {!disabled && <RepositoryBrowser client={client} page={page} item={item} compact runtime
            use={(ref, commit) => update(item.alias, { alias: item.alias, ...ref, commit })} />}
          {value && <Button disabled={disabled} size="small" onClick={() => update(item.alias)}>恢复默认</Button>}
        </div>
      })}
      {action.error && <Alert type="error" title={action.error} description="分支或标签可能已更新，请重新选择并核对提交。" />}
      <div className={s.actions}>
        <Button type="primary" loading={action.busy} disabled={busy || !choices.length} onClick={() => action.run(checkout)}>锁定并选用本次版本</Button>
        <Button disabled={disabled} onClick={() => { show(false); change([]); action.clear() }}>放弃本次选择</Button>
      </div>
    </div>}
  </div>
}

// Fetch only after the user expands a repository, not once per repository on
// each visit. Keep the result while collapsed until a refresh or revision change.
export function RepositoryCardRefs({ client, page, item, choose }: {
  client: Client; page: RepoPage; item: RepoSpec; choose: (ref: Pick<RepoSpec, 'kind' | 'ref'>) => void
}) {
  const [type, filter] = useState('')
  const [offset, move] = useState(0)
  const [expanded, expand] = useState(false)
  const query = useQuery(client, 'repoBrowse', { projectId: page.set.projectId, alias: item.alias, revision: page.set.revision,
    action: 'refs', refType: type, offset }, !!type && page.canManage && page.canCheckout)
  const data = query.data
  if (!page.canManage || !page.canCheckout) return null
  const success = data && (!data.failure || data.failure === 'reference')
  return <div className={s.stack}>
    <div className={s.actions}>
      {['branch', 'tag'].map(key => <Button key={key} size="small" aria-expanded={expanded && type === key}
        onClick={() => { expand(!expanded || type !== key); filter(key); if (type !== key) move(0) }}>
        {labels[key]}{success && ' · ' + (key === 'branch' ? data.branches : data.tags)}
      </Button>)}
      {success && <span className={s.code}>默认分支 · {data.defaultBranch || '未声明'}</span>}
      {type && <Button size="small" loading={!query.error && !data} onClick={query.reload}>同步引用</Button>}
    </div>
    {(query.error || data && !success) && <span className={s.problem}>{query.error || '无法同步远程引用，请测试连接与分支。'}</span>}
    {expanded && success && <>
      {!data.refs.length && <span className={s.muted}>没有可用的{labels[type]}</span>}
      {data.refs.map(v => <div className={s.actions} key={v.name}>
        <span className={s.grow}>{v.name} <code>{v.commit.slice(0, 10)}</code></span>
        {item.kind === v.kind && item.ref === v.name ? <Tag color="green">当前配置</Tag>
          : <Button size="small" onClick={() => choose({ kind: v.kind, ref: v.name })}>填入配置</Button>}
      </div>)}
      {(offset > 0 || data.more) && <div className={s.actions}>
        <Button size="small" disabled={!offset} onClick={() => move(offset - 50)}>上一页</Button>
        <Button size="small" disabled={!data.more} onClick={() => move(offset + 50)}>下一页</Button>
      </div>}
    </>}
  </div>
}
