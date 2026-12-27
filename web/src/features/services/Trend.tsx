import type { ServiceObservation } from '../../api/generated'
import css from './Monitor.module.css'

function successful(v: ServiceObservation) {
  return v.quality === 'good' && !v.cause
}

// Use a shared time filter, but compute and plot one series per location.
// Failed HTTP statuses can still have a measured response time.
export default function Trend({ samples, title }: { samples: ServiceObservation[]; title: string }) {
  if (!samples.length) return <div className={css.caption}>此时段暂无样本</div>
  const valid = samples.filter(v => v.quality !== 'unavailable')
  const good = valid.filter(successful).length
  const timed = valid.filter(v => v.quality === 'good')
  const mean = timed.length ? Math.round(timed.reduce((sum, v) => sum + v.value, 0) / timed.length) : undefined
  const shown = samples.slice(0, 30).reverse()
  const peak = Math.max(...shown.map(v => v.value), 1)
  return <div className={css.trend}>
    <div className={css.caption}>
      {valid.length ? '成功 ' + good + '/' + valid.length + '（' + (100 * good / valid.length).toFixed(1) + '%）' : '暂无有效样本'}
      {mean !== undefined && ' · 平均 ' + mean + ' ms'}
      {samples.length > valid.length && ' · 缺失 ' + (samples.length - valid.length) + ' 次'}
    </div>
    <div role="img" aria-label={title + '响应耗时趋势，最近 ' + shown.length + ' 次探测，按时间从左到右'} className={css.bars}>
      {shown.map(v => <span key={v.id} data-state={successful(v) ? 'ok' : v.quality}
        title={new Date(v.at).toLocaleString() + ' · ' + (successful(v) ? '正常' : v.quality === 'unavailable' ? '不可用' : '异常') +
          (v.status ? ' · HTTP ' + v.status : '') + ' · ' + v.value + ' ms'}
        style={{ height: Math.max(12, 100 * v.value / peak) + '%' }} />)}
    </div>
    <small className={css.caption}>最近 {shown.length} 次 · 从早到晚</small>
  </div>
}
