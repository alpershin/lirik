let alive = true

function send(state) {
  if (!alive) return
  try {
    chrome.runtime.sendMessage({ type: 'state', state }).catch(() => {})
  } catch {
    alive = false
  }
}

addEventListener('message', e => {
  if (e.source === window && e.data && 'lirikYouTube' in e.data) send(e.data.lirikYouTube)
})
addEventListener('pagehide', () => send(null))

chrome.runtime.onMessage.addListener(msg => {
  if (msg.type === 'command') window.postMessage({ lirikYouTubeCommand: msg.command }, location.origin)
})

window.postMessage({ lirikYouTubeAsk: true }, location.origin)
