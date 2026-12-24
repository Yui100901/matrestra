import type { ReactNode } from 'react'
import { Alert, Button } from 'antd'
import s from './Fields.module.css'

type Props =
  | { kind: 'filtered'; clear: () => void }
  | { kind: 'error'; message: string; retry: () => void }
  | { kind: 'required' | 'readonly' | 'empty'; message: string; action?: ReactNode }

const titles = {
  filtered: '当前条件没有匹配结果',
  required: '需要先完成设置',
  readonly: '当前权限下暂无可见记录',
  empty: '暂无可见记录',
}

export default function NextStep(props: Props) {
  if (props.kind === 'error') return <Alert type="error" showIcon title={props.message}
    action={<Button onClick={props.retry}>重试</Button>} />
  return <Alert showIcon type="info" title={titles[props.kind]} description={
    props.kind === 'filtered' ? <Button onClick={props.clear}>清空条件</Button> :
      <div className={s.stack}><span>{props.message}</span>{props.action && <div className={s.actions}>{props.action}</div>}</div>
  } />
}
