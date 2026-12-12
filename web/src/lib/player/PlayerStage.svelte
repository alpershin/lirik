<script lang="ts">
  import { onDestroy, onMount, type Snippet } from 'svelte'
  import type { FlagLyrics, MakeExtras, Playing, Repeat } from '../api'
  import { askExtras } from '../extras.svelte'
  import LyricsExtras from './LyricsExtras.svelte'
  import { artColors, type ArtColors } from '../artcolor'
  import Icon, { type IconName } from '../common/Icon.svelte'
  import Bars from './Bars.svelte'
  import Lyrics from './Lyrics.svelte'
  import LyricsFlag from './LyricsFlag.svelte'
  import DelayControl from './DelayControl.svelte'
  import type { TvSetup } from './tv'
  import { artists, canDo, control, current, fmtTime, player, positionOf, togglePlay } from '../player.svelte'
  import { load, save } from '../local'
  const native = (window as { lirikNative?: { keepAwake?: (on: boolean) => void; openStage?: () => void } }).lirikNative

  // back is the way out (absent on the public page), actions more buttons
  // at the end of the header, empty what shows when nothing plays, flag how
  // to flag the lyrics (absent where that is not allowed), make how to ask
  // for their translation and reading, tv what the party screen needs
  // (absent, there is none).
  let {
    back,
    actions,
    empty,
    flag,
    make,
    tv,
  }: { back?: { href: string; go: () => void }; actions?: Snippet; empty: Snippet; flag?: FlagLyrics; make?: MakeExtras; tv?: TvSetup } = $props()

  const s = $derived(current())
  let colors = $state<ArtColors>()
  let pos = $state(0)
  let drag = $state<number>()
  let vol = $state<number>()
  let view = $state<'lyrics' | 'cover'>('lyrics')
  let focus = $state(load('player.focus', false))
  let car = $state(load('player.car', false))
  function toggleCar() {
    car = !car
    save('player.car', car || undefined)
  }
  let scale = $state(load('player.lyricScale', 1))
  const SCALES = [0.8, 0.9, 1, 1.15, 1.3, 1.5, 1.75]
  function resize(step: number) {
    const i = SCALES.indexOf(scale)
    scale = SCALES[Math.max(0, Math.min(SCALES.length - 1, (i < 0 ? 2 : i) + step))]
    save('player.lyricScale', scale === 1 ? undefined : scale)
  }
  function toggleFocus() {
    focus = !focus
    save('player.focus', focus || undefined)
    if (focus && !document.fullscreenElement) document.documentElement.requestFullscreen?.().catch(() => {})
    else if (!focus && document.fullscreenElement) document.exitFullscreen?.().catch(() => {})
  }
  let volTimer: ReturnType<typeof setTimeout>

  // The party screen (TV mode): the lyrics huge and centred for a room, what
  // plays and what comes next along the bottom, a QR code for guests to
  // order songs, the header out of sight until the mouse or a remote moves.
  // ?tv=1 in the address turns it on (an app shortcut, a TV's bookmark),
  // ?tv=0 off; otherwise the device remembers.
  const tvParam = new URLSearchParams(location.search).get('tv')
  const tvAsked = tvParam !== null ? tvParam !== '0' : load('player.tv', false)
  if (tvParam !== null) save('player.tv', tvAsked || undefined)
  let tvOn = $state(tvAsked)
  let idle = $state(false)
  function toggleTv() {
    tvOn = !tvOn
    save('player.tv', tvOn || undefined)
    if (tvOn && !document.fullscreenElement) document.documentElement.requestFullscreen?.().catch(() => {})
    else if (!tvOn && !focus && document.fullscreenElement) document.exitFullscreen?.().catch(() => {})
  }
  const IDLE_MS = 4000
  $effect(() => {
    if (!tvOn || !tv) return void (idle = false)
    let t: ReturnType<typeof setTimeout>
    const wake = () => {
      idle = false
      clearTimeout(t)
      t = setTimeout(() => (idle = true), IDLE_MS)
    }
    wake()
    const evs = ['pointermove', 'pointerdown', 'keydown', 'wheel'] as const
    for (const ev of evs) window.addEventListener(ev, wake, { passive: true })
    return () => {
      clearTimeout(t)
      for (const ev of evs) window.removeEventListener(ev, wake)
    }
  })
  const party = $derived(!!tv && tvOn)
  const tvStatus = (x: Playing) =>
    x.track.kind === 'ad'
      ? 'Реклама'
      : x.track.kind === 'talk' || x.track.kind === 'episode'
        ? 'Здесь не поют'
        : x.lyricsState === 'looking'
          ? 'Ищем текст…'
          : lyricsShown
            ? ''
            : 'Текста для этой песни пока нет — поём по памяти'

  const dur = $derived(s?.track.durationMs ?? 0)
  const shown = $derived(drag ?? pos)
  const lyricsShown = $derived(!!s && !['ad', 'talk'].includes(s.track.kind ?? '') && (s.lyricsState === 'looking' || !!s.lyrics))

  $effect(() => askExtras(s, make))

  $effect(() => {
    const art = s?.art
    if (!art) return void (colors = undefined)
    let live = true
    artColors(art).then((c) => live && (colors = c))
    return () => (live = false)
  })

  let lock: WakeLockSentinel | undefined
  async function awake() {
    if (document.visibilityState !== 'visible') return
    lock = await navigator.wakeLock?.request('screen').catch(() => undefined)
  }
  onMount(() => {
    native?.keepAwake?.(true)
    awake()
    document.addEventListener('visibilitychange', awake)
    return () => {
      document.removeEventListener('visibilitychange', awake)
      lock?.release().catch(() => {})
      native?.keepAwake?.(false)
      if (document.fullscreenElement) document.exitFullscreen?.().catch(() => {})
    }
  })
  // Update the scrub bar at 4 Hz only while it is visible (never in TV/focus
  // lyrics mode, where the deck is hidden), avoiding 60 FPS reactive churn.
  const showDeck = $derived(!!s && !party && (!focus || view === 'cover' || !lyricsShown))
  $effect(() => {
    const x = s
    pos = x ? positionOf(x) : 0
    if (!showDeck || !x?.playing) return
    const t = setInterval(() => {
      const cur = current()
      pos = cur ? positionOf(cur) : 0
    }, 250)
    return () => clearInterval(t)
  })
  onDestroy(() => {
    clearTimeout(volTimer)
  })

  const REPEAT_NEXT: Record<Repeat, Repeat> = { off: 'all', all: 'one', one: 'off' }
  const DEVICE_ICON: Record<string, IconName> = { computer: 'monitor', phone: 'phone', speaker: 'speaker', tv: 'monitor', car: 'car' }

  function seekTo(ms: number) {
    if (!s) return
    drag = undefined
    control(s, { op: 'seek', positionMs: Math.round(ms) })
  }

  function setVolume(v: number) {
    vol = v
    clearTimeout(volTimer)
    volTimer = setTimeout(() => {
      if (s) control(s, { op: 'volume', volume: v })
      vol = undefined
    }, 250)
  }

  function previous(x: Playing) {
    if (positionOf(x) > 3000 && canDo(x, 'seek')) control(x, { op: 'seek', positionMs: 0 })
    else control(x, { op: 'previous' })
  }

  function onkey(e: KeyboardEvent) {
    const t = e.target as HTMLElement
    if (e.key === 'Escape' && back && !e.defaultPrevented && !t.closest('input, textarea, [contenteditable]')) return void back.go()
    if (!s || e.metaKey || e.ctrlKey || e.altKey || t.closest('input, textarea, [contenteditable], [role="dialog"]')) return
    if (e.key === ' ' && canDo(s, s.playing ? 'pause' : 'play')) {
      e.preventDefault()
      togglePlay(s)
    } else if ((e.key === 'ArrowLeft' || e.key === 'ArrowRight') && canDo(s, 'seek')) {
      e.preventDefault()
      seekTo(Math.max(0, Math.min(dur, positionOf(s) + (e.key === 'ArrowLeft' ? -10000 : 10000))))
    }
  }

  const fromWords = (x: Playing) => (x.from?.name ? `${x.from.kind === 'playlist' ? 'Playlist' : x.from.kind === 'artist' ? 'Artist' : x.from.kind === 'show' ? 'Show' : x.from.kind === 'station' ? 'Station' : 'Album'} · ${x.from.name}` : x.track.album)
</script>

<svelte:window onkeydown={onkey} />

<div class="stage" class:empty={!s} class:focus={(focus || party) && lyricsShown && view === 'lyrics'} class:tv={party} class:idle={party && idle} class:car class:cover={view === 'cover' || !lyricsShown} style="--lyric-scale: {scale};{colors ? ` --art-base: ${colors.base}; --art-tint: ${colors.accent}` : ''}">
  {#if s?.art && !party}
    {#key s.art}
      <div class="backdrop" aria-hidden="true"><img src={s.art} alt="" /></div>
    {/key}
  {/if}
  <div class="scrim" aria-hidden="true"></div>

  <header class="top">
    {#if back}
      <a href={back.href} class="ctl back-btn" aria-label="Back" onclick={(e) => (e.preventDefault(), back.go())}><Icon name="down" size={20} /></a>
    {/if}
    <span class="label">Now playing</span>
    {#if player.sessions.length > 1}
      <div class="sources" role="tablist" aria-label="Players">
        {#each player.sessions as x (x.key)}
          <button role="tab" class="src" aria-selected={x.key === s?.key} onclick={() => (player.pick = x.key)}>
            {#if x.playing}<Bars playing size={12} />{/if}
            {x.player}{x.device ? ' · ' + x.device : ''}
          </button>
        {/each}
      </div>
    {/if}
    {#if s && focus && !party && lyricsShown && view === 'lyrics'}
      <span class="mini">{s.track.title}{artists(s) ? ' · ' + artists(s) : ''}</span>
    {/if}
    {#if s && lyricsShown && view === 'lyrics'}
      <button class="ctl style" aria-pressed={car} aria-label={car ? 'Car style: on' : 'Car style: big, bold lyrics to read from a distance'} title="Car style" onclick={toggleCar}><Icon name="car" size={20} /></button>
      <div class="sizes">
        <button class="ctl" aria-label="Smaller lyrics" disabled={scale === SCALES[0]} onclick={() => resize(-1)}><span class="aa small">A</span></button>
        <button class="ctl" aria-label="Larger lyrics" disabled={scale === SCALES[SCALES.length - 1]} onclick={() => resize(1)}><span class="aa">A</span></button>
      </div>
      {#if s.lyrics?.synced}<DelayControl />{/if}
      {#if make && (player.extras || s.lyrics?.extras)}<LyricsExtras {s} />{/if}
      {#if !party}<button class="ctl" aria-pressed={focus} aria-label={focus ? 'Show the controls' : 'Only the lyrics'} onclick={toggleFocus}><Icon name={focus ? 'shrink' : 'expand'} size={18} /></button>{/if}
    {/if}
    {#if (focus || party) && s && canDo(s, s.playing ? 'pause' : 'play') && (party || (lyricsShown && view === 'lyrics'))}
      <button class="ctl" aria-label={s.playing ? 'Pause' : 'Play'} onclick={() => togglePlay(s)}><Icon name={s.playing ? 'pause' : 'play'} size={18} fill stroke={0} /></button>
    {/if}
    {#if party && s && canDo(s, 'next')}
      <button class="ctl" aria-label="Следующий трек" title="Следующий трек" onclick={() => control(s, { op: 'next' })}><Icon name="skipNext" size={18} fill stroke={0} /></button>
    {/if}
    {#if s && flag && !['ad', 'talk'].includes(s.track.kind ?? '')}
      <LyricsFlag {s} send={flag} />
    {/if}
    {#if s && lyricsShown}
      <button class="ctl toggle" aria-pressed={view === 'lyrics'} aria-label={view === 'lyrics' ? 'Show the cover' : 'Show the lyrics'} onclick={() => (view = view === 'lyrics' ? 'cover' : 'lyrics')}>
        <Icon name={view === 'lyrics' ? 'image' : 'quote'} size={18} />
      </button>
    {/if}
    {#if tv}
      <button class="ctl" class:on={party} aria-pressed={party} aria-label={party ? 'Выйти из караоке-экрана' : 'Караоке-экран для ТВ'} title={party ? 'Выйти из караоке-экрана' : 'Караоке-экран для ТВ: крупный текст, «Далее» и QR-код для гостей'} onclick={toggleTv}><Icon name="mic" size={18} /></button>
    {/if}
    {#if s && native?.openStage}
      <button class="ctl" aria-label="Full screen stage" title="Full screen stage" onclick={() => native?.openStage?.()}><Icon name="monitor" size={18} /></button>
    {/if}
    {@render actions?.()}
  </header>

  {#if s && party && (!lyricsShown || view === 'cover')}
    <!-- The party's screen with nothing to sing along to: the song, big
         and calm, never the whole player (it does not fit above the bar). -->
    <section class="tv-none" aria-label="Сейчас играет">
      <div class="tv-art">{#if s.art}<img src={s.art} alt="" />{:else}<Icon name="music" size={48} />{/if}</div>
      <h1 class="tv-title">{s.track.title}</h1>
      {#if artists(s)}<p class="tv-artist">{artists(s)}</p>{/if}
      {#if tvStatus(s)}<p class="tv-status">{tvStatus(s)}</p>{/if}
    </section>
  {:else if s}
    <section class="deck" aria-label="Player">
      <div class="art">
        {#if s.art}<img src={s.art} alt="Cover of {s.track.album || s.track.title}" />{:else}<Icon name="music" size={32} />{/if}
      </div>
      <div class="meta">
        <h1 class="title">
          {#if s.track.link}<a href={s.track.link} target="_blank" rel="noopener noreferrer">{s.track.title}</a>{:else}{s.track.title}{/if}
        </h1>
        {#if artists(s)}<p class="artist">{artists(s)}</p>{/if}
        {#if fromWords(s)}<p class="from">{fromWords(s)}</p>{/if}
      </div>

      {#if dur}
        <div class="scrub">
          <input
            type="range"
            min="0"
            max={dur}
            step="1000"
            value={shown}
            style="--p: {(shown / dur) * 100}%"
            disabled={!canDo(s, 'seek')}
            aria-label="Position"
            aria-valuetext="{fmtTime(shown)} of {fmtTime(dur)}"
            oninput={(e) => (drag = Number(e.currentTarget.value))}
            onchange={(e) => seekTo(Number(e.currentTarget.value))}
          />
          <div class="times"><span>{fmtTime(shown)}</span><span>-{fmtTime(dur - shown)}</span></div>
        </div>
      {/if}

      {#if s.can.length}
        <div class="controls">
          <button class="ctl" class:on={s.shuffle} aria-label="Shuffle" aria-pressed={!!s.shuffle} disabled={!canDo(s, 'shuffle')} onclick={() => control(s, { op: 'shuffle', shuffle: !s.shuffle })}>
            <Icon name="shuffle" size={20} />
          </button>
          <button class="ctl big" aria-label="Previous" disabled={!canDo(s, 'previous') && !canDo(s, 'seek')} onclick={() => previous(s)}><Icon name="skipPrev" size={28} fill stroke={1.2} /></button>
          <button class="pp" aria-label={s.playing ? 'Pause' : 'Play'} disabled={!canDo(s, s.playing ? 'pause' : 'play')} onclick={() => togglePlay(s)}>
            <Icon name={s.playing ? 'pause' : 'play'} size={32} fill stroke={0} />
          </button>
          <button class="ctl big" aria-label="Next" disabled={!canDo(s, 'next')} onclick={() => control(s, { op: 'next' })}><Icon name="skipNext" size={28} fill stroke={1.2} /></button>
          <button
            class="ctl"
            class:on={s.repeat === 'all' || s.repeat === 'one'}
            aria-label="Repeat: {s.repeat ?? 'off'}"
            disabled={!canDo(s, 'repeat')}
            onclick={() => control(s, { op: 'repeat', repeat: REPEAT_NEXT[s.repeat ?? 'off'] })}
          >
            <Icon name={s.repeat === 'one' ? 'repeatOne' : 'repeat'} size={20} />
          </button>
        </div>
      {/if}

      <div class="aux">
        <span class="device" title={s.player}>
          <Icon name={DEVICE_ICON[s.deviceKind ?? ''] ?? 'music'} size={16} />
          {s.device || s.player}
        </span>
        {#if s.volume !== undefined && canDo(s, 'volume')}
          <label class="vol">
            <Icon name="volume" size={16} />
            <input type="range" min="0" max="100" value={vol ?? s.volume} style="--p: {vol ?? s.volume}%" aria-label="Volume" oninput={(e) => setVolume(Number(e.currentTarget.value))} />
          </label>
        {/if}
      </div>
    </section>

    {#if lyricsShown}
      <section class="words" aria-label="Lyrics">
        <Lyrics {s} big={car || party} lite={party} {scale} />
      </section>
    {/if}
  {:else}
    <div class="none">
      <Icon name="music" size={32} />
      <h1>Nothing is playing</h1>
      {@render empty()}
    </div>
  {/if}
  {#if party && tv}
    {#await import('./TvOverlay.svelte') then { default: TvOverlay }}
      <TvOverlay setup={tv} />
    {/await}
  {/if}
</div>

<style>
  .stage {
    --fs-lyric: var(--fs-display);
    position: fixed;
    inset: var(--pal-bar-h, 0px) 0 0;
    z-index: var(--z-panel);
    display: grid;
    grid-template-columns: minmax(280px, 400px) minmax(0, 1fr);
    grid-template-rows: auto minmax(0, 1fr);
    column-gap: 64px;
    padding: calc(12px + var(--safe-t)) 48px 24px;
    overflow: hidden;
    color: var(--on-media);
    background: linear-gradient(var(--art-base, var(--media-bg)), var(--art-base, var(--media-bg))), #000;
    isolation: isolate;
    transition: background calc(var(--dur-5) * 3) var(--ease);
  }
  .backdrop {
    position: absolute;
    inset: -20%;
    z-index: -2;
    animation: fade-in calc(var(--dur-5) * 3) var(--ease);
  }
  .backdrop img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    filter: blur(72px) saturate(1.6) brightness(0.62);
    animation: drift 46s ease-in-out infinite alternate;
  }
  @keyframes drift {
    from {
      transform: scale(1.1) rotate(0deg) translate(0, 0);
    }
    to {
      transform: scale(1.35) rotate(8deg) translate(-4%, 3%);
    }
  }
  @keyframes fade-in {
    from {
      opacity: 0;
    }
  }
  .scrim {
    position: absolute;
    inset: 0;
    z-index: -1;
    background:
      radial-gradient(120% 90% at 20% 30%, transparent, color-mix(in oklab, var(--art-base, var(--media-bg)) 55%, transparent)),
      linear-gradient(to bottom, color-mix(in oklab, var(--art-base, var(--media-bg)) 25%, transparent), color-mix(in oklab, var(--art-base, var(--media-bg)) 70%, transparent));
  }
  .top {
    grid-column: 1 / -1;
    display: flex;
    align-items: center;
    gap: 12px;
    min-height: 44px;
    margin-bottom: 8px;
  }
  .label {
    font-size: var(--fs-xs);
    font-weight: 650;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: color-mix(in oklab, var(--on-media) 60%, transparent);
  }
  .sources {
    display: flex;
    gap: 6px;
    overflow-x: auto;
    scrollbar-width: none;
  }
  .src {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex: none;
    padding: 4px 12px;
    border-radius: var(--radius-pill);
    font-size: var(--fs-xs);
    font-weight: 600;
    color: color-mix(in oklab, var(--on-media) 75%, transparent);
    background: color-mix(in oklab, var(--on-media) 10%, transparent);
  }
  .src[aria-selected='true'] {
    color: var(--art-base, var(--media-bg));
    background: var(--on-media);
  }
  .style {
    margin-left: auto;
  }
  .stage .style[aria-pressed='true'] {
    color: var(--art-base, var(--media-bg));
    background: var(--on-media);
  }
  .sizes {
    display: flex;
  }
  .toggle {
    margin-left: auto;
  }
  .style ~ .toggle {
    margin-left: 0;
  }
  .words {
    max-width: 1200px;
  }
  .stage.car {
    --fs-lyric: calc(var(--fs-display) * 1.3);
  }
  .car .scrim {
    background: color-mix(in oklab, var(--art-base, var(--media-bg)) 82%, var(--media-bg));
  }
  .car .from,
  .car .aux,
  .car .controls .ctl:not(.big) {
    visibility: hidden;
  }
  .car .title {
    font-size: var(--fs-3xl);
  }
  .car .artist {
    font-size: var(--fs-xl);
  }
  .car .times {
    font-size: var(--fs);
  }
  .car .pp {
    width: 84px;
    height: 84px;
  }
  .car .ctl.big {
    width: 72px;
    height: 72px;
  }
  .aa {
    font-size: var(--fs-l);
    font-weight: 750;
    line-height: 1;
  }
  .aa.small {
    font-size: var(--fs-s);
  }
  .mini {
    min-width: 0;
    font-size: var(--fs-s);
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    color: color-mix(in oklab, var(--on-media) 75%, transparent);
  }
  .focus .label {
    display: none;
  }
  .focus .deck {
    display: none;
  }
  .focus .words {
    grid-column: 1 / -1;
    grid-row: 2 / -1;
    width: min(1100px, 100%);
    justify-self: center;
  }
  @media (pointer: coarse) {
    .stage :global(.ctl) {
      width: 48px;
      height: 48px;
    }
    .stage :global(.ctl.big) {
      width: 60px;
      height: 60px;
    }
  }
  .stage :global(.ctl) {
    display: inline-grid;
    place-items: center;
    width: 40px;
    height: 40px;
    border-radius: 50%;
    color: color-mix(in oklab, var(--on-media) 78%, transparent);
    transition:
      color var(--dur-2),
      background var(--dur-2),
      transform var(--dur-2) var(--ease);
  }
  .stage :global(.ctl.big) {
    width: 52px;
    height: 52px;
    color: var(--on-media);
  }
  .stage :global(.ctl.on) {
    color: var(--art-tint, var(--on-media));
    position: relative;
  }
  .stage :global(.ctl.on::after) {
    content: '';
    position: absolute;
    bottom: 3px;
    width: 4px;
    height: 4px;
    border-radius: 50%;
    background: currentColor;
  }
  .stage :global(.ctl:disabled),
  .pp:disabled {
    opacity: 0.3;
  }
  .stage :global(.ctl:active:not(:disabled)),
  .pp:active:not(:disabled) {
    transform: scale(0.92);
  }
  @media (hover: hover) {
    .stage :global(.ctl:hover:not(:disabled)) {
      color: var(--on-media);
      background: color-mix(in oklab, var(--on-media) 10%, transparent);
    }
    .pp:hover:not(:disabled) {
      transform: scale(1.04);
    }
  }
  .deck {
    align-self: center;
    display: grid;
    gap: 20px;
    min-width: 0;
  }
  .art {
    aspect-ratio: 1;
    width: min(100%, max(160px, calc(100dvh - 400px)));
    display: grid;
    place-items: center;
    border-radius: var(--radius-l);
    overflow: hidden;
    background: color-mix(in oklab, var(--on-media) 8%, transparent);
    box-shadow: var(--shadow-pop);
    transform: scale(1);
    transition: transform calc(var(--dur-5) * 1.6) var(--ease-push);
  }
  .art img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .stage:has(.pp[aria-label='Play']) .art {
    transform: scale(0.94);
  }
  .meta {
    min-width: 0;
    display: grid;
    gap: 4px;
  }
  .title {
    margin: 0;
    font-size: var(--fs-2xl);
    font-weight: 750;
    letter-spacing: -0.02em;
    line-height: 1.15;
  }
  .title a {
    color: inherit;
    text-decoration: none;
  }
  @media (hover: hover) {
    .title a:hover {
      text-decoration: underline;
      text-underline-offset: 4px;
    }
  }
  .artist {
    margin: 0;
    font-size: var(--fs-l);
    font-weight: 550;
    color: color-mix(in oklab, var(--on-media) 78%, transparent);
  }
  .from {
    margin: 0;
    font-size: var(--fs-s);
    color: color-mix(in oklab, var(--on-media) 55%, transparent);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  input[type='range'] {
    -webkit-appearance: none;
    appearance: none;
    width: 100%;
    height: 20px;
    margin: 0;
    background: transparent;
    cursor: pointer;
  }
  input[type='range']:disabled {
    cursor: default;
  }
  input[type='range']::-webkit-slider-runnable-track {
    height: 4px;
    border-radius: var(--radius-pill);
    background: linear-gradient(90deg, var(--on-media) var(--p), color-mix(in oklab, var(--on-media) 22%, transparent) var(--p));
  }
  input[type='range']::-moz-range-track {
    height: 4px;
    border-radius: var(--radius-pill);
    background: linear-gradient(90deg, var(--on-media) var(--p), color-mix(in oklab, var(--on-media) 22%, transparent) var(--p));
  }
  input[type='range']::-webkit-slider-thumb {
    -webkit-appearance: none;
    width: 12px;
    height: 12px;
    margin-top: -4px;
    border-radius: 50%;
    background: var(--on-media);
    opacity: 0;
    transition: opacity var(--dur-2);
  }
  input[type='range']::-moz-range-thumb {
    width: 12px;
    height: 12px;
    border: 0;
    border-radius: 50%;
    background: var(--on-media);
    opacity: 0;
  }
  input[type='range']:not(:disabled):is(:focus-visible, :active)::-webkit-slider-thumb {
    opacity: 1;
  }
  input[type='range']:not(:disabled):is(:focus-visible, :active)::-moz-range-thumb {
    opacity: 1;
  }
  @media (hover: hover) {
    input[type='range']:not(:disabled):hover::-webkit-slider-thumb {
      opacity: 1;
    }
    input[type='range']:not(:disabled):hover::-moz-range-thumb {
      opacity: 1;
    }
  }
  .times {
    display: flex;
    justify-content: space-between;
    font-size: var(--fs-xs);
    font-variant-numeric: tabular-nums;
    color: color-mix(in oklab, var(--on-media) 60%, transparent);
  }
  .controls {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  .pp {
    display: grid;
    place-items: center;
    width: 68px;
    height: 68px;
    border-radius: 50%;
    background: var(--on-media);
    color: var(--art-base, var(--media-bg));
    box-shadow: var(--shadow-pop);
    transition: transform var(--dur-3) var(--ease);
  }
  .aux {
    display: flex;
    align-items: center;
    gap: 16px;
    font-size: var(--fs-xs);
    color: color-mix(in oklab, var(--on-media) 60%, transparent);
  }
  .device {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .vol {
    margin-left: auto;
    display: flex;
    align-items: center;
    gap: 8px;
    width: 140px;
    flex: none;
  }
  .words {
    position: relative;
    min-height: 0;
    min-width: 0;
  }
  .cover .deck {
    grid-column: 1 / -1;
    justify-self: center;
    width: min(400px, 100%);
  }
  .cover .words {
    display: none;
  }
  .none {
    grid-column: 1 / -1;
    align-self: center;
    justify-self: center;
    display: grid;
    justify-items: center;
    gap: 8px;
    text-align: center;
    max-width: 360px;
    color: color-mix(in oklab, var(--on-media) 70%, transparent);
  }
  .none h1 {
    margin: 8px 0 0;
    font-size: var(--fs-xl);
    color: var(--on-media);
  }
  .none :global(p) {
    margin: 0;
  }
  .none :global(a) {
    margin-top: 12px;
    padding: 8px 16px;
    border-radius: var(--radius-pill);
    background: var(--on-media);
    color: var(--art-base, var(--media-bg));
    font-weight: 650;
    text-decoration: none;
  }
  @media (max-width: 1100px) {
    .stage {
      --fs-lyric: var(--fs-3xl);
      column-gap: 40px;
      padding: calc(12px + var(--safe-t)) 32px 24px;
    }
  }
  @media (max-width: 760px) {
    .label {
      display: none;
    }
    .stage.car {
      --fs-lyric: var(--fs-3xl);
    }
    .car .title {
      font-size: var(--fs-2xl);
    }
    .car .artist {
      font-size: var(--fs-l);
    }
    .stage {
      --fs-lyric: var(--fs-2xl);
      grid-template-columns: minmax(0, 1fr);
      grid-template-rows: auto minmax(0, 1fr) auto;
      padding: calc(8px + var(--safe-t)) 20px calc(16px + var(--safe-b));
    }
    .deck {
      grid-row: 3;
      gap: 12px;
    }
    .words {
      grid-row: 2;
    }
    .art {
      display: none;
    }
    .cover .deck {
      grid-row: 2 / 4;
      align-self: end;
    }
    .cover .art {
      display: grid;
      margin-bottom: 16px;
    }
    .title {
      font-size: var(--fs-xl);
    }
    .artist {
      font-size: var(--fs);
    }
    .from {
      display: none;
    }
    .pp {
      width: 60px;
      height: 60px;
    }
    .vol {
      display: none;
    }
  }
  @media (max-width: 960px) and (max-height: 520px) and (orientation: landscape) {
    .stage.car {
      --fs-lyric: var(--fs-3xl);
    }
    .car .title {
      font-size: var(--fs-xl);
    }
    .car .artist {
      font-size: var(--fs);
    }
    .car .pp {
      width: 64px;
      height: 64px;
    }
    .car .ctl.big {
      width: 56px;
      height: 56px;
    }
    .stage {
      --fs-lyric: var(--fs-2xl);
      grid-template-columns: minmax(240px, 34%) minmax(0, 1fr);
      grid-template-rows: auto minmax(0, 1fr);
      column-gap: 28px;
      padding: 4px max(20px, env(safe-area-inset-right)) 8px max(20px, env(safe-area-inset-left));
    }
    .top {
      min-height: 40px;
      margin-bottom: 0;
    }
    .deck {
      grid-row: 2;
      gap: 8px;
    }
    .art,
    .from,
    .aux {
      display: none;
    }
    .title {
      font-size: var(--fs-l);
    }
    .artist {
      font-size: var(--fs-s);
    }
    .pp {
      width: 56px;
      height: 56px;
    }
    .words {
      grid-row: 2;
    }
    .cover .deck {
      grid-column: 1 / -1;
      grid-row: 2;
      width: min(420px, 100%);
    }
  }
  .stage.tv {
    --fs-lyric: clamp(30px, 4.3vw, 128px);
    grid-template-rows: auto minmax(0, 1fr) auto;
    padding: calc(8px + var(--safe-t)) 4vw 3vh;
    background:
      radial-gradient(90% 80% at 18% 22%, color-mix(in oklab, var(--art-tint, var(--media-bg)) 22%, transparent), transparent 65%),
      radial-gradient(80% 70% at 85% 80%, color-mix(in oklab, var(--art-tint, var(--media-bg)) 14%, transparent), transparent 60%),
      var(--art-base, var(--media-bg));
  }
  .tv .top {
    transition: opacity var(--dur-5) var(--ease);
  }
  .tv.idle {
    cursor: none;
  }
  .tv.idle .top {
    opacity: 0;
    pointer-events: none;
  }
  .tv .words {
    grid-row: 2;
    max-width: none;
    width: min(1600px, 100%);
  }
  .tv .words :global(.line) {
    text-align: center;
    transform-origin: center;
  }
  .tv .words :global(:is(.rest, .intro, .breath)) {
    text-align: center;
  }
  .tv .deck,
  .tv .none {
    grid-row: 2;
    align-self: center;
  }
  .tv :global(.tv-bar) {
    grid-row: 3;
  }
  .tv .words :global(.pline),
  .tv .words :global(.plain .note) {
    text-align: center;
  }
  .tv-none {
    grid-row: 2;
    grid-column: 1 / -1;
    align-self: center;
    justify-self: center;
    display: grid;
    justify-items: center;
    gap: 1.2vh;
    min-height: 0;
    max-width: min(1100px, 90vw);
    text-align: center;
    animation: fade-in var(--dur-5) var(--ease);
  }
  .tv-art {
    width: min(40vh, 460px);
    aspect-ratio: 1;
    display: grid;
    place-items: center;
    margin-bottom: 1.5vh;
    border-radius: var(--radius-l);
    overflow: hidden;
    background: color-mix(in oklab, var(--on-media) 8%, transparent);
    box-shadow: var(--shadow-pop);
  }
  .tv-art img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .tv-title {
    margin: 0;
    font-size: clamp(28px, 3.6vw, 80px);
    font-weight: 760;
    letter-spacing: -0.02em;
    line-height: 1.1;
  }
  .tv-artist {
    margin: 0;
    font-size: clamp(18px, 1.9vw, 40px);
    font-weight: 560;
    color: color-mix(in oklab, var(--on-media) 78%, transparent);
  }
  .tv-status {
    margin: 1vh 0 0;
    padding: 0.5em 1.1em;
    border-radius: var(--radius-pill);
    font-size: clamp(14px, 1.35vw, 28px);
    font-weight: 600;
    color: color-mix(in oklab, var(--on-media) 80%, transparent);
    background: color-mix(in oklab, var(--on-media) 10%, transparent);
  }
  @media (prefers-reduced-motion: reduce) {
    .backdrop img {
      animation: none;
      transform: scale(1.2);
    }
  }
</style>
