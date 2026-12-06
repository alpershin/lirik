(() => {
  if (window.lirikYouTube) return
  window.lirikYouTube = true
  const site = location.hostname.startsWith('music.') ? 'music' : 'web'
  const heartbeatMs = 15000
  let sent = null
  let sentAt = 0

  const player = () => {
    const p = document.getElementById('movie_player')
    return p?.getVideoData && p.getPlayerState && !p.closest('ytd-video-preview') ? p : null
  }
  const usable = el => Boolean(el && !el.disabled && el.getAttribute('aria-disabled') !== 'true' && (el.offsetParent || el.getAttribute('href')))
  const button = which => document.querySelector(site === 'music'
    ? `ytmusic-player-bar .${which === 'next' ? 'next' : 'previous'}-button`
    : `#movie_player .ytp-${which === 'next' ? 'next' : 'prev'}-button`)

  function read() {
    const p = player()
    if (!p) return null
    const state = p.getPlayerState()
    if (![0, 1, 2, 3].includes(state) && !(location.pathname === '/watch' && [-1, 5].includes(state))) return null
    const v = p.getVideoData()
    if (!v?.video_id) return null
    const pr = p.getPlayerResponse?.() ?? {}
    const cfg = key => window.ytcfg?.get?.(key)
    return {
      site,
      videoId: v.video_id,
      title: v.title || pr.videoDetails?.title || '',
      author: v.author || pr.videoDetails?.author || '',
      durationMs: Math.round((p.getDuration?.() || 0) * 1000),
      positionMs: Math.round((p.getCurrentTime?.() || 0) * 1000),
      playing: state === 1 || state === 3,
      ad: p.classList.contains('ad-showing'),
      volume: p.isMuted?.() ? 0 : p.getVolume?.() ?? null,
      can: ['play', 'pause', 'seek', 'volume', ...['next', 'previous'].filter(b => usable(button(b)))],
      category: pr.microformat?.playerMicroformatRenderer?.category ?? '',
      description: pr.videoDetails?.shortDescription ?? '',
      client: { clientVersion: cfg('INNERTUBE_CLIENT_VERSION') || undefined, gl: cfg('GL') || undefined },
      at: Date.now(),
    }
  }

  function changed(now, last) {
    if (!now || !last) return now !== last
    if (now.videoId !== last.videoId || now.playing !== last.playing || now.ad !== last.ad || now.durationMs !== last.durationMs ||
      now.volume !== last.volume || now.can.join() !== last.can.join()) return true
    const expected = last.positionMs + (last.playing ? now.at - last.at : 0)
    return Math.abs(now.positionMs - expected) > 1500
  }

  function run(c) {
    const p = player()
    if (!p) return
    switch (c.op) {
      case 'play': return p.playVideo()
      case 'pause': return p.pauseVideo()
      case 'seek': return p.seekTo((c.positionMs ?? 0) / 1000, true)
      case 'volume':
        if (c.volume > 0) p.unMute()
        else p.mute()
        return p.setVolume(c.volume ?? 0)
      case 'next':
      case 'previous': return button(c.op)?.click()
    }
  }

  addEventListener('message', e => {
    if (e.source === window && e.data?.lirikYouTubeAsk) {
      sent = null
      return tick()
    }
    if (e.source !== window || !e.data?.lirikYouTubeCommand) return
    run(e.data.lirikYouTubeCommand)
    setTimeout(tick, 300)
  })

  function tick() {
    const now = read()
    if (changed(now, sent) || (now && Date.now() - sentAt > heartbeatMs)) {
      sent = now
      sentAt = Date.now()
      window.postMessage({ lirikYouTube: now }, location.origin)
    }
  }

  setInterval(tick, 500)
})()
