import type { Client } from '../../api/client'
import type { ProductChange, ProductDetail, ProductImpact } from '../../api/generated'
import { Details } from '../../patterns/Review'
import Sensitive from '../../patterns/Sensitive'
import { summary } from './Editor'
import { actions } from './policy'

export type Plan = { change: ProductChange; impact: ProductImpact }
const warnings: Record<string, string> = {
  resume: '将重新开放符合当前版本和许可条件的安装。', restore: '将恢复该版本原发布顺序和准入资格。',
  cancel: '取消后该版本将退回草稿，到期时不会自动发布。',
  install: '设备将关联此已发布版本，使用功能仍须满足产品和许可条件。',
  upgrade: '此安装将改用目标版本，停用的安装将重新生效。',
  pause: '所有版本将暂停准入。', disable: '使用该版本的安装将不能通过准入。',
  deprecate: '废弃后此版本无法恢复。', minimum: '早于最低版本的安装将失去准入资格。',
  policy: '将整体替换功能策略，未声明的功能不可用。', uninstall: '当前安装将失效并解除目录引用。',
  schedule: '到期时重新验证发布权限。', publish: '发布后可用于安装。最低版本依据实际发布时间判断。',
}

type Props = {
  client: Client
  plan: Plan
  detail?: ProductDetail
  close: () => void
  save: (change: ProductChange, token: string) => Promise<void>
}

export default function Confirmation({ client, plan, detail, close, save }: Props) {
  return <Sensitive client={client} title={'复核 · ' + actions[plan.change.action]}
    danger={plan.impact.requiresProof ? '将扩大可用功能或放宽准入条件。请核对权益变更并验证身份。'
      : warnings[plan.change.action] ?? '请核对目标和变更范围。操作会记录审计。'}
    close={close}
    unchanged={async () => JSON.stringify(await client.call('productPreview', plan.change)) === JSON.stringify(plan.impact)}
    {...(plan.impact.requiresProof
      ? { verify: proof => client.call('productReview', { change: plan.change, proof }) }
      : { acknowledge: () => client.call('productReview', { change: plan.change }) })}
    submit={token => save(plan.change, token)}>
    <Details values={[...summary(detail, plan.change, plan.impact.deviceName),
      ['产品修订', plan.change.revision + ' → ' + plan.impact.nextRevision],
      ['影响安装', plan.impact.affected.length ? plan.impact.affected.join('、') : plan.impact.restored?.length ? '仅恢复准入' : '无现有安装受影响'],
      ...plan.impact.restored?.length ? [['恢复准入的安装', plan.impact.restored.join('、')] as [string, string]] : []]} />
  </Sensitive>
}
