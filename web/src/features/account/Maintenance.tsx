import { useState } from 'react'
import { Input } from 'antd'
import type { Member, Space } from '../../api/generated'
import { Details, Review } from '../../patterns/Review'
import Sensitive from '../../patterns/Sensitive'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import type { Context } from './Workspace'
import s from '../../patterns/Fields.module.css'

type Props = Pick<Context, 'client' | 'refresh'> & { close: () => void }

export function Rename({ client, refresh, close, target }: Props & { target: Member | Space }) {
  const member = 'handle' in target
  const previous = member ? target.displayName : target.name
  const [value, edit] = useState(previous)
  const { error, busy, run } = useAction()
  const name = value.trim()
  async function submit() {
    if (member) await client.call('renameMember', { id: target.id, revision: target.revision, previous, displayName: name })
    else await client.call('renameSpace', { id: target.id, previous, name })
    close()
    refresh(member ? '已更新成员显示名称' : '已更新空间名称')
  }
  return <Review open title={member ? '修改显示名称' : '空间重命名'} action="保存名称"
    error={error} disabled={busy || !name || name === previous} close={() => { if (!busy) close() }} confirm={() => void run(submit)}>
    <Details values={[[member ? '账号' : '空间标识', member ? target.handle : target.slug], ['原名称', previous]]} />
    <label className={s.field}>新名称
      <Input aria-label="新名称" autoComplete="off" maxLength={64} value={value} onChange={e => edit(e.target.value)} disabled={busy} />
    </label>
    <span className={s.muted}>仅更新显示名称，标识、授权和关联资源保持不变。</span>
  </Review>
}

type ResetProps = Props & { target: Member; space: Space }

function ResetTarget({ space, target }: Pick<ResetProps, 'space' | 'target'>) {
  return <Details values={[
    ['当前空间', space.name + ' · ' + space.slug],
    ['成员', target.displayName], ['账号', target.handle], ['成员编号', target.id],
  ]} />
}

export function ResetPassword(props: ResetProps) {
  const { client, close, target, space } = props
  const { id, revision } = target
  const preview = useQuery(client, 'memberPasswordPreview', { id, revision })
  if (preview.data?.ok) return <IssuePassword key={id + '/' + revision} {...props} />
  const error = preview.error || (preview.data ? '暂时无法重置该成员的密码' : '')
  return <Review open title="核对密码重置资格" action="重新核对" close={close}
    error={error} confirm={preview.reload} disabled={!error}>
    <ResetTarget space={space} target={target} />
    {!error && <span role="status">正在核对当前权限和成员状态…</span>}
  </Review>
}

function IssuePassword({ client, refresh, close, target, space }: ResetProps) {
  // Generate once per dialog. Never put the value in a response, location,
  // persistent store, notification or clipboard.
  const [change] = useState(() => ({ id: target.id, revision: target.revision,
    temporary: Array.from(crypto.getRandomValues(new Uint8Array(16)), v => v.toString(16).padStart(2, '0')).join('') }))
  return <Sensitive client={client} title="签发一次性临时密码" close={close}
    danger="确认后立即撤销该成员的旧会话。绑定旧身份修订的引用和待执行操作需要重新核对。原有动态验证器保留。"
    verify={proof => client.call('memberPasswordReview', { change, proof })}
    submit={async token => {
      await client.call('memberPasswordApply', { change, token })
      refresh('已签发临时密码，旧会话已撤销')
    }}>
    <ResetTarget space={space} target={target} />
    <label className={s.field}>一次性临时密码
      <Input.Password aria-label="一次性临时密码" readOnly autoComplete="off" value={change.temporary} />
    </label>
    <div>请在确认前安全记录，成功后通过独立安全渠道交给本人。关闭后无法再查看。24 小时内仅可登录一次，登录后须立即修改密码。</div>
  </Sensitive>
}
