import { requestLeave } from '../../patterns/useDraft'
import { useNavigation } from '../../patterns/Navigation'
import NextStep from '../../patterns/NextStep'
import { DeliveryLink } from './Prerequisites'
import { useEffect, useState } from 'react'
import { Alert, Button } from 'antd'
import type { ProductionRelease, Project, ReleaseDetail, ReleasePage, ReleaseRef } from '../../api/generated'
import { Client, reason } from '../../api/client'
import { LoadState, Panel } from '../../ui'
import ReleaseForm from './ReleaseForm'
import ReleaseRecord, { ReleaseSummary } from './ReleaseRecord'
import s from '../../patterns/Fields.module.css'

type Screen = { kind: 'list' } | { kind: 'new', restore?: ReleaseDetail } | { kind: 'detail', ref: ReleaseRef }

export default function Releases({ client, project, canRollback }: { client: Client, project: Project, canRollback: boolean }) {
  const projectId = project.id
  const { params, replaceQuery } = useNavigation()
  const [screen, show] = useState<Screen>(() => {
    const id = params.get('release')
    // The receiving project has already been resolved. Detail loads the live
    // revision, and only the returned record can be used to start a review.
    return id && params.getAll('release').length === 1 && params.get('project') === projectId
      ? { kind: 'detail', ref: { projectId, id, revision: 0 } } : { kind: 'list' }
  })
  const [page, set] = useState<ReleasePage>()
  const [offset, move] = useState(0)
  const [current, select] = useState<ReleaseDetail>()
  const [error, fail] = useState('')
  const back = () => {
    replaceQuery(q => { q.delete('release'); q.set('panel', 'releases') })
    select(undefined)
    show({ kind: 'list' })
  }
  const open = ({ id, revision }: ProductionRelease) => {
    replaceQuery(q => {
      q.set('project', projectId)
      q.set('panel', 'releases')
      q.set('release', id)
    })
    select(undefined)
    show({ kind: 'detail', ref: { projectId, id, revision } })
  }
  useEffect(() => {
    let active = true
    let timer: number | undefined
    fail('')
    if (screen.kind === 'list') {
      set(undefined)
      void client.call('releaseList', { projectId, offset }).then(v => {
        if (active) set(v)
      }, e => { if (active) fail(reason(e)) })
    } else if (screen.kind === 'detail') {
      const ref = screen.ref
      const load = async () => {
        try {
          const result = await client.call('releaseDetail', ref)
          if (!active) return
          if (result.id !== ref.id || result.projectId !== projectId) {
            select(undefined)
            fail('申请记录与当前请求不一致。')
            return
          }
          select(result)
          if (result.state === 'running') timer = window.setTimeout(load, 2500)
        } catch (e) {
          if (active) { select(undefined); fail(reason(e)) }
        }
      }
      void load()
    }
    return () => { active = false; window.clearTimeout(timer) }
  }, [client, projectId, screen, offset])
  if (error) return <div className={s.stack}><Alert type="error" title={error} /><Button onClick={back}>重新加载发布列表</Button></div>
  if (screen.kind === 'new') return <ReleaseForm client={client} projectId={projectId} restore={screen.restore} cancel={back} preview={open} />
  if (screen.kind === 'detail') return current ? <ReleaseRecord client={client} item={current} key={current.id}
    canRollback={page?.canRollback ?? canRollback} restore={() => show({ kind: 'new', restore: current })} refresh={open} close={() => requestLeave(back)} />
    : <LoadState state="loading" />
  return <Panel title="生产发布与回滚" extra={<Button onClick={back}>刷新发布列表</Button>}>
    <div className={s.stack}>
      <div className={s.note}>申请人提交，另一人审批，原申请人执行。回滚请在历史记录中选择已验证的原件。</div>
      {page?.canRequest && <div className={s.actions}><Button type="primary" onClick={() => show({ kind: 'new' })}>新建发布申请</Button></div>}
      {!page && <LoadState state="loading" />}
      {page && !page.items.length && <><span className={s.muted}>暂无生产发布记录</span>
        <NextStep kind={page.canRequest ? 'required' : 'readonly'} message={page.canRequest ?
          '先准备已核验的产物和生产部署目标。申请发布后需另一位审批人独立复核。' : '当前无可见的发布申请。发起变更需要申请发布权限。'}
          action={page.canRequest && <DeliveryLink project={projectId} panel="deploy" />} /></>}
      {page?.items.map(v => <div key={v.id} className={s.row}>
        <ReleaseSummary item={v} />
        <Button onClick={() => open(v)}>查看变更</Button>
      </div>)}
      {page && (!!offset || page.more) && <div className={s.actions}>
        <Button disabled={!offset} onClick={() => move(offset - 50)}>上一批申请</Button>
        <Button disabled={!page.more} onClick={() => move(offset + 50)}>下一批申请</Button>
      </div>}
    </div>
  </Panel>
}
