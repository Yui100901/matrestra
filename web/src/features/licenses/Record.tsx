import { Alert, Button, Modal } from 'antd'
import type { IssuedKey, LicenseDetail } from '../../api/generated'
import { Details } from '../../patterns/Review'
import { Panel, Status } from '../../ui'
import { actions, at, duration, limit, point, states, titles } from './policy'
import s from '../../patterns/Fields.module.css'

export function Issued({ values, close }: { values: IssuedKey[]; close: () => void }) {
  return <Modal open title="本次签发的密钥" keyboard={false} closable={false} mask={{ closable: false }}
    footer={<Button type="primary" onClick={close}>已保存并关闭</Button>}>
    <div className={s.stack}>
      <Alert showIcon type="warning" title="仅本次显示。请分别安全交付和保管密钥，遗失后只能吊销并重新签发。" />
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
  const { license: v, bindings, events } = data
  const t = v.terms
  return <>
    <Panel title={'许可 · …' + v.hint} extra={<Status tone={v.state === 'active' ? 'success' : 'neutral'}>{states[v.state]}</Status>}>
      <Details values={[['许可标识', v.id], ['修订', String(v.revision)], ['代次', String(v.generation)],
        ['授予权益', t.entitlements.join('、')], ['已购时长', duration(t.durationSeconds)],
        ['首次激活', at(v.activatedAt)], ['截止时间', at(v.expiresAt)],
        ['绑定上限', limit(t.bindingLimit)], ['并发上限', limit(t.seatLimit)],
        ['归档状态', v.archivedAt ? at(v.archivedAt) : '未归档']]} />
      <div className={s.row}>{actions(v).filter(op => rights.includes(point(op))).map(op =>
        <Button key={op} type={op === 'renew' ? 'primary' : 'default'} disabled={busy}
          danger={['shorten', 'ban', 'cleanup', 'revoke'].includes(op)} onClick={() => start(op)}>{titles[op]}</Button>)}</div>
    </Panel>
    <Panel title={'安装绑定 · ' + bindings.length}>
      {!bindings.length ? <div className={s.muted}>当前没有绑定。</div> : bindings.map(b =>
        <div className={s.row} key={b.id}>
          <div className={s.grow}><strong>安装 {b.installationId}</strong>
            <div className={s.code}>绑定 {b.id} · 代次 {b.generation}</div>
            <div className={s.muted}>绑定于 {at(b.boundAt)}</div>
          </div>
          <Status tone={b.online ? 'success' : 'neutral'}>{b.online ? '已连接' : '未连接'}</Status>
          {rights.includes('licenses.transfer') && <>
            {v.state === 'active' && <Button disabled={busy} onClick={() => start('transfer', b.id)}>换机</Button>}
            <Button danger disabled={busy} onClick={() => start('unbind', b.id)}>解绑</Button>
          </>}
        </div>)}
    </Panel>
    <Panel title="许可变更记录">
      {events.map(e => <div className={s.row} key={e.revision}>
        <div className={s.grow}><strong>{titles[e.action.replace('licenses.', '')] ?? e.action} · 修订 {e.revision}</strong>
          <div className={s.muted}>{at(e.at)} · {duration(e.durationSeconds)}</div>
          <div className={s.code}>操作主体 {e.subject}</div>
        </div>
        <span>截止 {at(e.expiresAt)}</span>
      </div>)}
    </Panel>
  </>
}
