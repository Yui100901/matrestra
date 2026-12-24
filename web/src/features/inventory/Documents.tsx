import { useState } from 'react'
import { Alert, Button, Modal } from 'antd'
import type { Account, ResourceDocument, ResourcePin } from '../../api/generated'
import type { Client } from '../../api/client'
import { Review } from '../../patterns/Review'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { useAction } from '../../patterns/useAction'
import { downloadFile } from '../../patterns/file'
import { DocumentEditor, PinEditor, reference } from './DocumentForms'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; account: Account; resource: string; close: () => void }
type Mode = 'list' | 'new' | 'pin' | ResourceDocument

export default function Documents({ client, account, resource, close }: Props) {
  const result = useQuery(client, 'resourceDocuments', { resource })
  const members = useRead(client, 'members', account.permissions.includes('iam.members'))
  const [mode, show] = useState<Mode>('list')
  const [notice, notify] = useState('')
  const [archive, ask] = useState<ResourceDocument>()
  const [remove, unlink] = useState<ResourcePin>()
  const action = useAction()
  const data = result.data
  const groups = new Map<string, ResourceDocument[]>()
  for (const v of data?.versions ?? []) {
    const versions = groups.get(v.id) ?? []
    versions.push(v)
    groups.set(v.id, versions)
  }
  function open(next: Mode) { notify(''); action.clear(); show(next) }
  function cancel() { ask(undefined); unlink(undefined); action.clear() }
  function done(message: string) {
    cancel()
    show('list')
    notify(message)
    result.reload()
  }
  function confirm() {
    if (!data) return
    void action.run(async () => {
      if (archive) {
        await client.call('resourceArchiveDocument', reference(archive))
        done('已归档「' + archive.title + '」，历史版本仍可查看')
      } else if (remove) {
        await client.call('resourceUnpin', { destination: resource, revision: data.item.revision, id: remove.id })
        done('已解除引用，原资料保留')
      }
    })
  }
  function version(v: ResourceDocument, pin = '') {
    const author = v.memberId === account.member.id ? account.member : members.data?.find(m => m.id === v.memberId)
    return <div className={s.row} key={v.version}>
      <div className={s.grow}>
        <strong>{v.title} · 第 {v.version} 版{v.archived && ' · 已归档'}</strong>
        <div>{v.change}</div>
        <div className={s.muted}>{author?.displayName || v.memberId} · {new Date(v.at).toLocaleString()}</div>
        {v.note && <div style={{ whiteSpace: 'pre-wrap' }}>{v.note}</div>}
        {v.file && <div className={s.code}>{v.file} · {v.size} 字节</div>}
      </div>
      {v.file && <Button disabled={action.busy} onClick={() => void action.run(async () => {
        const file = await client.call('resourceFile', { ...reference(v), pin })
        downloadFile(file.file, file.content)
      })}>下载附件</Button>}
    </div>
  }
  const form = data && { client, item: data.item, back: () => open('list'), done }
  const editing = mode === 'new' || typeof mode === 'object'
  return <Modal open title="说明与附件" width={680} footer={null} onCancel={close} mask={{ closable: mode === 'list' }}
    keyboard={!editing} closable={!editing}>
    <div className={s.stack} style={{ overflowWrap: 'anywhere' }}>
      {result.error ? <Alert type="error" title={result.error} action={<Button onClick={result.reload}>重新加载</Button>} /> :
        !data ? <span>正在读取资料…</span> : <div>{data.item.name} · {resource}</div>}
      {notice && <Alert type="success" title={notice} />}
      {data && mode === 'list' && <>
        <div className={s.actions}>
          {data.editable && <>
            <Button type="primary" onClick={() => open('new')}>新增资料</Button>
            <Button onClick={() => open('pin')}>引用其他资源资料</Button>
          </>}
          <Button onClick={close}>关闭资料</Button>
        </div>
        {action.error && !archive && !remove && <Alert type="error" title={action.error} />}
        {!groups.size && !data.pins.length && <span>该资源还没有可见的说明、附件或引用。</span>}
        {Array.from(groups, ([id, history]) => {
          const first = history[0]!
          return <section className={s.note} key={id}>
            {version(first)}
            {history.length > 1 && <details><summary>查看历史版本（{history.length - 1}）</summary>
              {history.slice(1).map(v => version(v))}</details>}
            {!first.archived && data.editable && <div className={s.actions}>
              <Button onClick={() => open(first)}>发布新版本</Button>
              <Button onClick={() => { action.clear(); ask(first) }}>归档资料</Button>
            </div>}
          </section>
        })}
        {data.pins.map(p => <section className={s.note} key={p.id}>
          {p.document ? <><div>引用自 {p.from} · {p.document.resource}</div>{version(p.document, p.id)}</> :
            <span>已无法查看原资料，只可解除引用。</span>}
          {data.editable && <Button onClick={() => { action.clear(); unlink(p) }}>解除引用</Button>}
        </section>)}
      </>}
      {form && mode === 'pin' && <PinEditor {...form} />}
      {form && (mode === 'new' || typeof mode === 'object') && <DocumentEditor {...form} prior={mode === 'new' ? undefined : mode} />}
      {(archive || remove) && <Review open title={archive ? '归档资料' : '解除引用'} action={archive ? '确认归档' : '确认解除'}
        danger={archive ? '归档后不能发布新版本。任一版本仍被引用时，归档会被阻止。' : '只移除本资源的引用，保留原资料。'}
        error={action.error} close={cancel} disabled={action.busy} confirm={confirm}>
        <span>{archive?.title || remove?.document?.title || '不可见的引用'}</span>
      </Review>}
    </div>
  </Modal>
}
