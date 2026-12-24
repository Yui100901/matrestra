const find = selector => document.querySelector(selector)
const request = window.practice
const alarm = find('[role="alert"]')
const remaining = ms => Math.max(0, Math.ceil((ms - Date.now()) / 1000))
const text = (el, value) => {
  if (el.textContent !== value) el.textContent = value
}
function card(lamp, index) {
  const row = find('#card').content.firstElementChild.cloneNode(true)
  const item = key => row.querySelector(key)
  row.setAttribute('aria-label', lamp.name)
  text(item('h2'), lamp.name)
  text(item('.node'), lamp.id)
  text(item('.device'), lamp.device)
  item('a').href = '/console/actions?node=' + encodeURIComponent(lamp.id)
  item('.details').href = '/console/devices?node=' + encodeURIComponent(lamp.id)
  const late = item('.late')
  const power = item('.power')
  let busy = false
  let online
  async function change(op) {
    if (busy) return
    busy = true
    try { await request(op, index) } catch { text(alarm, '操作未完成，请核对设备状态。') }
    finally { busy = false }
    await refresh()
  }
  power.onclick = () => change(online ? 'offline' : 'reconnect')
  late.onclick = () => change('late')
  find('#lights').append(row)
  return value => {
    online = value.online
    text(item('.generation'), String(value.generation))
    row.dataset.online = String(online)
    text(item('strong'), value.level + '%')
    item('meter').value = value.level
    text(item('.status'), online ? '已接入' : '离线')
    text(item('.event'), value.delayed ? '下一次收到指令时，超时后才回执。' : value.last)
    text(item('.time'), value.recoverAt ? remaining(value.recoverAt) + ' 秒后自动重连' :
      value.pendingUntil ? remaining(value.pendingUntil) + ' 秒后回执' :
      '最近上报 ' + new Date(value.reportedAt).toLocaleTimeString('zh-CN', { hour12: false }))
    power.disabled = busy || !!value.pendingUntil
    late.disabled = power.disabled || !online
    text(power, online ? '离线 15 秒' : '立即接入')
    text(late, value.delayed ? '取消迟到' : '下次回执迟到')
    late.setAttribute('aria-pressed', String(value.delayed))
  }
}

let cards
let sequence = 0
async function refresh() {
  const count = ++sequence
  try {
    const lamps = await request('list')
    if (count !== sequence) return
    cards ??= lamps.map(card)
    lamps.forEach((lamp, index) => cards[index](lamp))
  } catch { text(alarm, '练习室连接已中断，请检查本地进程。') }
}
void refresh()
setInterval(refresh, 600)

const proof = find('#proof')
const reveal = find('#reveal')
let hideTimer
function hide() {
  clearTimeout(hideTimer)
  proof.value = ''
  proof.hidden = true
  text(reveal, '显示练习员复核口令')
  reveal.setAttribute('aria-expanded', 'false')
}
reveal.onclick = async () => {
  if (!proof.hidden) return hide()
  proof.value = await request('proof')
  proof.hidden = false
  proof.select()
  text(reveal, '隐藏口令')
  reveal.setAttribute('aria-expanded', 'true')
  hideTimer = setTimeout(hide, 30000)
}
window.addEventListener('pagehide', hide)
find('#end').onclick = () => find('dialog').showModal()
find('#confirm').onclick = () => request('end')
