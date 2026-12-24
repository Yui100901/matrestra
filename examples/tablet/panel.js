const level = document.querySelector('#level')
const slider = document.querySelector('#slider')
if (slider && level) {
  slider.hidden = false
  slider.addEventListener('input', () => { level.value = slider.value })
  level.addEventListener('input', () => {
    if (level.validity.valid) slider.value = level.value
  })
}

// Only poll while a command is in progress. Never repeat a POST. After a
// terminal status or loss of access, get a fresh, server-rendered page.
const auto = document.querySelector('#auto')
const progress = document.querySelector('#progress')
async function update() {
  try {
    const response = await fetch('/tablet/progress', { mode:'same-origin', redirect:'error', cache:'no-store' })
    if (response.status === 204) {
      location.replace('/tablet/')
      return
    }
    if (response.status !== 200) throw new Error()
    const doc = new DOMParser().parseFromString(await response.text(), 'text/html')
    const receipt = doc.querySelector('article.receipt')
    if (!receipt) throw new Error()
    if (!receipt.isEqualNode(progress.firstElementChild)) progress.replaceChildren(receipt)
    setTimeout(update, 1500)
  } catch {
    auto.textContent = '更新中断，请手动刷新'
  }
}
if (auto && progress) setTimeout(update, 1500)
