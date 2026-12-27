import { Alert, Button, Modal } from 'antd'
import type { Client } from '../../api/client'
import type { ProjectLink } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { LoadState } from '../../ui'
import { canInspect, memberName } from '../account/member'
import { useCapabilityClock } from '../authorization/useCapabilityClock'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; link: ProjectLink; environment?: string; close: () => void }

export default function ReferenceAccess({ client, link, environment, close }: Props) {
  const query = useQuery(client, 'effectivePermissions', { memberId: '', target: { module: 'projects', id: link.id } })
  const { expired } = useCapabilityClock(query.data, query.reload)
  const directory = useRead(client, 'members', !!query.data?.length && !expired, link.id)
  const members = new Map(directory.data?.filter(canInspect).map(m => [m.id, memberName(m)]))
  const results = expired ? undefined : query.data
  return <Modal open title="引用授权" footer={null} onCancel={close}>
    <div className={s.stack}>
      <div className={s.wrap}>{link.resource.name} · {environment} · {link.entry} <CopyableID value={link.id} label="复制引用编号" /></div>
      {query.denied ? <Alert type="warning" showIcon title="当前无法反查该引用，请核对成员管理权限与可委派范围。" /> :
        query.error ? <LoadState state="error" retry={query.reload} /> :
        !results ? <LoadState state="loading" /> : !results.length ? <LoadState state="empty" /> :
        results.map(result => {
          const object = result.objects.find(o => o.module === 'projects' && o.id === link.id)
          if (!object) return null
          const labels = new Map(result.labels.map(p => [p.id, p.label]))
          return <div className={s.row} key={result.memberId}>
            <div className={s.grow}>
              <strong className={s.wrap}>{members.get(result.memberId) || '成员'}</strong> <CopyableID value={result.memberId} label="复制成员编号" />
              {object.sources.map((source, index) => <div key={index} className={s.wrap}>
                <div>{labels.get(source.permission)} <code className={s.code}>{source.permission}</code></div>
                <div className={s.muted}>{source.groupId ? '组授权' : '直接授权'} · 来源 <CopyableID value={source.bindingId} label="复制授权来源编号" /></div>
              </div>)}
            </div>
          </div>
        })}
      {!!results?.length && !directory.data && !directory.error && <span role="status">正在读取可见成员名称…</span>}
      {directory.error && !query.error && <Alert type="warning" title="暂时无法读取成员名称，请按编号核对。"
        action={<Button onClick={() => void directory.reload()}>重试读取名称</Button>} />}
    </div>
  </Modal>
}
