const $ = id => document.getElementById(id)
const fields = ['hook', 'secret', 'device']

const saved = await chrome.storage.local.get(fields)
for (const f of fields) $(f).value = saved[f] ?? ''

$('form').addEventListener('submit', async e => {
  e.preventDefault()
  const status = $('status')
  await chrome.storage.local.set({ hook: $('hook').value.trim(), secret: $('secret').value.trim(), device: $('device').value.trim() })
  status.textContent = 'Saved, checking...'
  status.className = 'muted'
  const last = await chrome.runtime.sendMessage({ type: 'saved' })
  status.textContent = last?.ok ? 'Saved. lirik took the report.' : `Saved, but: ${last?.error ?? 'no answer'}`
  status.className = last?.ok ? 'muted' : 'bad'
})
