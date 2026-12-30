import { Alert, Button, Modal } from 'antd'
import type { IssuedKey, LicenseDetail } from '../../api/generated'
import { Details } from '../../patterns/Review'
import CopyableID from '../../patterns/CopyableID'
import { Panel, Status } from '../../ui'
import Seats from './Seats'
import { actions, at, cutoverSummary, cutoverTime, duration, eventDuration, limit, monthRule, point, remaining, states, term, titles } from './policy'
import s from '../../patterns/Fields.module.css'
import styles from './Subscription.module.css'

export function Issued({ values, close }: { values: IssuedKey[]; close: () => void }) {
  return <Modal open title="本次签发的密钥" keyboard={false} closable={false} mask={{ closable: false }}
    footer={<Button type="primary" onClick={close}>已保存并关闭</Button>}>
    <div className={s.stack}>
      <Alert showIcon type="warning" title="每个 Key 仅本次显示。请分别安全交付和保管密钥，遗失后只能吊销并重新签发。" />
      {values.map(row => <div className={s.note} key={row.id}>
        <div className={s.code}>许可 {row.id}</div>
        <code aria-label="本次签发密钥">{row.key}</code>
      </div>)}
    </div>
  </Modal>
}

type Props = {
  data: LicenseDetail
  rights: string[]
  busy: boolean
  start: (action: string, bindingId?: string) => void
}

export default function LicenseRecord({ data, rights, busy, start }: Props) {
  const { license: v, events, cutoverReceipt: receipt } = data
  const t = v.terms
  const firstMonths = events.find(e => e.action === 'licenses.activate' && e.durationMonths)?.durationMonths
  const expiry = data.cutover && cutoverTime(v.expiresAt)
  const started = data.cutover && cutoverTime(v.activatedAt)
  const held = v.state === 'revoked' && events[0]?.action === 'licenses.recovery_hold'
  return <>
    <Panel title={'许可 · …' + v.hint} extra={<Status tone={v.state === 'active' ? 'success' : 'neutral'}>{held ? titles.recovery_hold : states[v.state]}</Status>}>
      {held && <Alert type="warning" showIcon title="历史快照中的许可已暂停。请先核对外部台账中的吊销、换机、续期和截止时间，确认仍有效后再恢复许可。" />}
      <dl aria-label="订阅期限" className={styles.period}>
        <div><dt>已购时长</dt><dd>{term(t)}</dd>{!!firstMonths && <small>首次按 {firstMonths} 个月起算</small>}</div>
        <div><dt>{data.cutover ? '转入起算' : '首次激活'}</dt><dd>{data.cutover && !started ? '待核对' : at(v.activatedAt)}</dd></div>
        <div><dt>截止时间</dt><dd>{data.cutover && !expiry ? '待核对' : v.state === 'inactive' ? '激活后确定' : at(v.expiresAt)}</dd></div>
        <div><dt>剩余时长</dt><dd>{remaining(v, data.asOf)}</dd><small>核对于 {at(data.asOf)}</small></div>
      </dl>
      {!!t.durationMonths && <p className={s.muted}>{monthRule}</p>}
      <Details values={[['许可标识', <CopyableID value={v.id} label="复制许可编号" />], ['修订', String(v.revision)], ['代次', String(v.generation)],
        ['授予权益', t.entitlements.join('、')],
        ['绑定上限', limit(t.bindingLimit)], ['并发上限', limit(t.seatLimit)],
        ['归档状态', v.archivedAt ? at(v.archivedAt) : '未归档']]} />
      <div className={s.row}>{actions(v).filter(op => rights.includes(point(op))).map(op =>
        <Button key={op} type={op === 'renew' ? 'primary' : 'default'} disabled={busy}
          danger={['shorten', 'ban', 'cleanup', 'revoke'].includes(op)} onClick={() => start(op)}>{titles[op]}</Button>)}</div>
    </Panel>
    {data.cutover && <Panel title="旧许可转入记录">
      <Details values={cutoverSummary(data.cutover)} />
      {(!expiry || !started) && <Alert type="warning" showIcon title="当前许可时间异常，请核对台账" />}
      {receipt && cutoverTime(receipt.issuedAt) && cutoverTime(receipt.expiresAt) ? <>
        <Details values={[
          ['首次签发时间', cutoverTime(receipt.issuedAt)],
          ['实际结转时长', duration(receipt.durationSeconds)],
          ['首次转入截止', cutoverTime(receipt.expiresAt)],
          ['与旧合同截止相比', receipt.earlyMillis === 0 ? '与旧合同一致（0 毫秒）' : '提前 ' + receipt.earlyMillis + ' 毫秒'],
        ]} />
        {expiry && started && v.expiresAt !== receipt.expiresAt && <p className={s.muted}>
          当前截止与首次转入截止不同。首次结转按签发时的记录核对，当前截止为 {expiry}。
        </p>}
      </> : <Alert type="warning" showIcon title="无法核对首次转入截止"
        description="请暂停后续批次，核对首次签发记录和旧台账。无法读取的首签记录不会列入变更历史。" />}
      <p className={s.muted}>回退前先阻断新端调用并吊销许可，核对零绑定和零占席，再独立确认新端离线授权已到期。经授权后方可恢复旧端。</p>
    </Panel>}
    <Seats data={data} transfer={rights.includes('licenses.transfer')} busy={busy} start={start} />
    <Panel title="许可变更记录">
      {events.map(e => <div className={s.row} key={e.revision}>
        <div className={s.grow}><strong>{titles[e.action.replace('licenses.', '')] ?? e.action} · 修订 {e.revision}</strong>
          <div className={s.muted}>{[at(e.at), eventDuration(e)].filter(Boolean).join(' · ')}</div>
          <div>操作主体 <CopyableID value={e.subject} label="复制主体编号" /></div>
        </div>
        <span>截止 {at(e.expiresAt)}</span>
      </div>)}
    </Panel>
  </>
}
