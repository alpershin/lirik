<script lang="ts">
  import { onDestroy, tick } from 'svelte'
  import type { LyricLine, Playing } from '../api'
  import { extras, readingOf } from '../extras.svelte'
  import { canDo, control, lineAt, lyricsDelay, sungAt, ticking } from '../player.svelte'
  import Bars from './Bars.svelte'
  import LyricsCredit from './LyricsCredit.svelte'

  let { s, big = false, lite = false, scale = 1 }: { s: Playing; big?: boolean; lite?: boolean; scale?: number } = $props()

  const LEAD = 250
  const HOLD = 3500
  const GAP = 6000

  const lyrics = $derived(s.lyrics)
  const lines = $derived(lyrics?.synced ? lyrics.lines : [])
  const trackKey = $derived(`${s.key}|${s.track.id ?? s.track.title}`)
  const seekable = $derived(canDo(s, 'seek'))
  const still = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches

  let scroller = $state<HTMLElement>()
  let active = $state(-1)
  let gap = $state(false)
  let held = $state(false)
  let holdUntil = 0
  let tween = 0
  let activeEl: HTMLElement | null = null
  let activeElIdx = -1

  $effect(() => {
    void trackKey
    active = -1
    activeEl = null
    activeElIdx = -1
    tick().then(() => scroller?.scrollTo({ top: 0 }))
  })

  function follow(i: number, instant = false) {
    const box = scroller
    const el = box?.querySelector<HTMLElement>(`[data-i="${i}"]`) ?? box?.querySelector<HTMLElement>('.intro')
    if (!box || !el) return
    const to = Math.max(0, el.offsetTop - box.clientHeight * (big ? 0.44 : 0.36) + el.offsetHeight / 2)
    cancelAnimationFrame(tween)
    if (instant || still) return void (box.scrollTop = to)
    if (lite) return void box.scrollTo({ top: to, behavior: 'smooth' })
    const from = box.scrollTop
    const t0 = performance.now()
    const ms = 620
    const step = (t: number) => {
      const k = Math.min(1, (t - t0) / ms)
      box.scrollTop = from + (to - from) * (1 - Math.pow(1 - k, 3))
      if (k < 1) tween = requestAnimationFrame(step)
    }
    tween = requestAnimationFrame(step)
  }

  let plainBox = $state<HTMLElement>()
  let plainHold = 0

  function step(now: number) {
    if (lines.length) {
      const pos = sungAt(s, now) + LEAD
      const i = lineAt(lines, pos)
      const at = i >= 0 ? lines[i].at : 0
      const next = lines[i + 1]?.at ?? Math.min(at + 5000, s.track.durationMs ?? at + 5000)
      const isGap = i < 0 ? lines[0].at > 2500 : !lines[i].text.trim() || (next - at > GAP && pos - at > 4500)
      if (i !== active || isGap !== gap) {
        active = i
        gap = isGap
        activeEl = null
        activeElIdx = -1
        if (now >= holdUntil) follow(isGap && i < 0 ? -1 : i)
      }
      if (held && now >= holdUntil) {
        held = false
        follow(active)
      }
      if (!lite && i >= 0) {
        if (activeElIdx !== i || !activeEl?.isConnected) {
          activeEl = scroller?.querySelector<HTMLElement>(`[data-i="${i}"] .words`) ?? null
          activeElIdx = i
        }
        if (activeEl) activeEl.style.setProperty('--fill', String(Math.max(0, Math.min(1, (pos - at) / Math.max(400, Math.min(next - at, 6000))))))
      }
      return
    }
    // Lyrics with no times, read from a distance (car style, the party's
    // screen), scroll along with the song.
    const box = plainBox
    const dur = s.track.durationMs ?? 0
    if (!big || !box || !dur || lyrics?.synced || now < plainHold) return
    const k = Math.max(0, Math.min(1, (sungAt(s, now) - dur * 0.07) / (dur * 0.86)))
    box.scrollTop = k * (box.scrollHeight - box.clientHeight)
  }

  // In TV (lite) mode, 10 Hz timer avoids 60 FPS rAF + per-frame gradient
  // repaint overhead on low-RAM TV browsers.
  $effect(() => {
    if (lite) {
      step(Date.now())
      const t = setInterval(() => step(Date.now()), 100)
      return () => clearInterval(t)
    }
    return ticking(step)
  })
  onDestroy(() => {
    cancelAnimationFrame(tween)
  })
  $effect(() => {
    const box = plainBox
    if (!box) return
    const hold = () => (plainHold = Date.now() + HOLD)
    for (const ev of ['wheel', 'touchstart'] as const) box.addEventListener(ev, hold, { passive: true })
    return () => {
      for (const ev of ['wheel', 'touchstart'] as const) box.removeEventListener(ev, hold)
    }
  })

  $effect(() => {
    const box = scroller
    if (!box) return
    const opts = { passive: true }
    for (const ev of ['wheel', 'touchstart', 'keydown'] as const) box.addEventListener(ev, hold, opts)
    const ro = new ResizeObserver(() => !held && follow(active, true))
    ro.observe(box)
    return () => {
      ro.disconnect()
      for (const ev of ['wheel', 'touchstart', 'keydown'] as const) box.removeEventListener(ev, hold)
    }
  })

  $effect(() => {
    void big
    void scale
    tick().then(() => !held && follow(active, true))
  })

  function hold() {
    cancelAnimationFrame(tween)
    holdUntil = Date.now() + HOLD
    held = true
  }

  function seek(at: number) {
    if (!seekable) return
    holdUntil = 0
    control(s, { op: 'seek', positionMs: Math.max(0, at - 100 + lyricsDelay.ms) })
  }

  const far = (i: number) => Math.min(Math.abs(i - active), 4)

  // Extras show small under each line; in car style only one, and only
  // under the line sung now. A note shows under the line sung now.
  const ready = $derived(lyrics?.extras?.state === 'ready')
  function subs(l: LyricLine, now: boolean): { kind: string; text: string }[] {
    if (!ready) return []
    const t = extras.translation ? l.translation : undefined
    const r = readingOf(l)
    if (big) return now && (t || r) ? [{ kind: t ? 'tr' : 'rd', text: (t || r)! }] : []
    return [
      ...(r ? [{ kind: 'rd', text: r }] : []),
      ...(t ? [{ kind: 'tr', text: t }] : []),
      ...(extras.notes && now && l.note ? [{ kind: 'nt', text: l.note }] : []),
    ]
  }
</script>

{#if lyrics?.instrumental}
  <div class="state">
    <Bars playing={s.playing} size={28} />
    <p>Instrumental</p>
  </div>
{:else if lyrics?.synced && lines.length}
  <div class="scroller" class:big class:lite bind:this={scroller} role="region" aria-label="Lyrics" tabindex="-1">
    <div class="pad top"></div>
    <div class="intro" class:on={gap && active < 0} aria-hidden="true"><span class="dots"><i></i><i></i><i></i></span></div>
    {#each lines as l, i (i)}
      {@const sung = i < active}
      {#if l.text.trim()}
        <button
          class="line"
          class:active={i === active}
          class:sung
          class:soft={!big && !held && far(i) >= 3}
          class:away={big && !held && far(i) >= 3}
          data-i={i}
          style="--far: {far(i)}"
          disabled={!seekable}
          aria-current={i === active ? 'true' : undefined}
          onclick={() => seek(l.at)}
        >
          <span class="words">{l.text}</span>{#if ready && extras.notes && !big && l.note && i !== active}<span class="mark" aria-hidden="true"></span>{/if}
          {#each subs(l, i === active) as x (x.kind)}<span class="sub {x.kind}">{x.text}</span>{/each}
        </button>
        {#if i === active && gap}<div class="breath" aria-hidden="true"><span class="dots"><i></i><i></i><i></i></span></div>{/if}
      {:else}
        <div class="rest" class:on={i === active} data-i={i} aria-hidden="true"><span class="dots"><i></i><i></i><i></i></span></div>
      {/if}
    {/each}
    <div class="pad bottom"></div>
  </div>
  {#if held}<button class="back" onclick={() => ((holdUntil = 0), follow(active))}>Back to the song</button>{/if}
{:else if lyrics?.lines.length}
  <div class="scroller plain" class:big class:lite bind:this={plainBox} role="region" aria-label="Lyrics">
    {#if big}<div class="pad top"></div>{/if}
    <p class="note">{big ? 'Текст без таймингов: прокручивается по ходу песни' : 'These lyrics are not synced to the song'}</p>
    {#each lyrics.lines as l, i (i)}
      <p class="pline">{l.text || ' '}</p>
      {#each subs(l, true) as x (x.kind)}<p class="sub {x.kind}">{x.text}</p>{/each}
    {/each}
    {#if big}<div class="pad bottom"></div>{/if}
  </div>
{:else if s.lyricsState === 'looking'}
  <div class="state looking" aria-label="Looking for lyrics">
    <span></span><span></span><span></span>
  </div>
{:else}
  <div class="state">
    <p>{s.track.kind === 'ad' ? 'An ad is playing' : s.track.kind === 'episode' ? 'Episodes have no lyrics': s.track.kind === 'talk' ? 'Nothing sung right now' : 'No lyrics for this one'}</p>
  </div>
{/if}
{#if lyrics && (lyrics.instrumental || lyrics.lines.length)}<LyricsCredit {lyrics} />{/if}

<style>
  .scroller {
    position: relative;
    height: 100%;
    overflow-y: auto;
    overscroll-behavior: contain;
    scrollbar-width: none;
    mask-image: linear-gradient(to bottom, transparent 0, var(--on-media) 14%, var(--on-media) 78%, transparent 100%);
    outline: none;
  }
  .scroller::-webkit-scrollbar {
    display: none;
  }
  .pad.top {
    height: 34%;
  }
  .pad.bottom {
    height: 60%;
  }
  .line {
    display: block;
    width: 100%;
    margin: 0;
    padding: 8px 0;
    text-align: left;
    font: inherit;
    font-size: calc(var(--fs-lyric) * var(--lyric-scale, 1));
    font-weight: 760;
    line-height: 1.16;
    letter-spacing: -0.022em;
    color: color-mix(in oklab, var(--on-media) 34%, transparent);
    transform: scale(0.965);
    transform-origin: left center;
    transition:
      color var(--dur-5) var(--ease),
      transform calc(var(--dur-5) * 1.6) var(--ease-push),
      filter calc(var(--dur-5) * 1.6) var(--ease),
      opacity calc(var(--dur-5) * 1.6) var(--ease);
    text-wrap: balance;
    cursor: default;
  }
  .line:not(:disabled) {
    cursor: pointer;
  }
  .sub {
    display: block;
    margin-top: 4px;
    font-size: 0.5em;
    font-weight: 560;
    line-height: 1.25;
    letter-spacing: 0;
    color: color-mix(in oklab, var(--on-media) 30%, transparent);
    transition: color var(--dur-5) var(--ease);
  }
  .sub.tr {
    font-style: italic;
  }
  .sub.nt {
    font-size: 0.4em;
    font-weight: 500;
    color: color-mix(in oklab, var(--on-media) 55%, transparent);
  }
  .line.active .sub {
    color: color-mix(in oklab, var(--on-media) 70%, transparent);
  }
  .mark {
    display: inline-block;
    width: 0.16em;
    height: 0.16em;
    margin-left: 0.25em;
    vertical-align: super;
    border-radius: 50%;
    background: color-mix(in oklab, var(--on-media) 45%, transparent);
  }
  .plain .sub {
    margin: 0 0 6px;
    font-size: var(--fs-l);
  }
  .big .sub {
    font-size: 0.6em;
    color: color-mix(in oklab, var(--on-media) 80%, transparent);
  }
  .line.sung {
    color: color-mix(in oklab, var(--on-media) 46%, transparent);
  }
  .line.soft {
    filter: blur(calc(var(--far) * 0.55px));
    opacity: 0.8;
  }
  .line.active {
    transform: scale(1);
    color: var(--on-media);
  }
  .line.active .words {
    --fill: 0;
    background: linear-gradient(90deg, var(--on-media) calc(var(--fill) * 100%), color-mix(in oklab, var(--on-media) 62%, transparent) calc(var(--fill) * 100% + 12%));
    -webkit-background-clip: text;
    background-clip: text;
    color: transparent;
    -webkit-box-decoration-break: clone;
    box-decoration-break: clone;
    text-shadow: 0 0 28px color-mix(in oklab, var(--art-tint, var(--on-media)) 35%, transparent);
  }
  @media (hover: hover) {
    .line:not(:disabled):not(.active):hover {
      color: color-mix(in oklab, var(--on-media) 72%, transparent);
      filter: none;
      opacity: 1;
    }
  }
  .rest,
  .intro,
  .breath {
    height: 0;
    overflow: hidden;
    opacity: 0;
    transition:
      height calc(var(--dur-5) * 1.6) var(--ease),
      opacity var(--dur-5) var(--ease);
  }
  .rest.on,
  .intro.on,
  .breath {
    height: calc(var(--fs-lyric) * 1.5);
    opacity: 1;
  }
  .dots {
    display: inline-flex;
    gap: 10px;
    padding: 16px 0;
  }
  .dots i {
    width: 12px;
    height: 12px;
    border-radius: 50%;
    background: var(--on-media);
    animation: breathe 1.8s ease-in-out infinite;
  }
  .dots i:nth-child(2) {
    animation: breathe 1.8s ease-in-out 0.3s infinite;
  }
  .dots i:nth-child(3) {
    animation: breathe 1.8s ease-in-out 0.6s infinite;
  }
  @keyframes breathe {
    0%,
    100% {
      transform: scale(0.6);
      opacity: 0.35;
    }
    50% {
      transform: scale(1);
      opacity: 1;
    }
  }
  .note {
    margin: 0;
    padding: 8px 0 32px;
    font-size: var(--fs-xs);
    color: color-mix(in oklab, var(--on-media) 45%, transparent);
  }
  .plain {
    mask-image: none;
    padding: 8px 0 48px;
  }
  .pline {
    margin: 0;
    padding: 4px 0;
    font-size: var(--fs-xl);
    font-weight: 650;
    line-height: 1.35;
    color: color-mix(in oklab, var(--on-media) 82%, transparent);
  }
  .plain.big {
    padding: 0;
    mask-image: linear-gradient(to bottom, transparent 0, var(--on-media) 18%, var(--on-media) 78%, transparent 100%);
  }
  .plain.big .pline {
    font-size: calc(var(--fs-lyric) * 0.62 * var(--lyric-scale, 1));
    font-weight: 720;
    line-height: 1.25;
  }
  .state {
    height: 100%;
    display: grid;
    place-content: center;
    justify-items: center;
    gap: 16px;
    color: color-mix(in oklab, var(--on-media) 55%, transparent);
    font-size: var(--fs-xl);
    font-weight: 650;
  }
  .state p {
    margin: 0;
  }
  .looking {
    display: grid;
    place-content: center start;
    gap: 16px;
  }
  .looking span {
    display: block;
    height: 28px;
    width: min(420px, 70vw);
    border-radius: var(--radius-s);
    background: color-mix(in oklab, var(--on-media) 12%, transparent);
    animation: breathe 1.8s ease-in-out infinite;
  }
  .looking span:nth-child(2) {
    width: min(320px, 55vw);
  }
  .looking span:nth-child(3) {
    width: min(380px, 62vw);
  }
  .back {
    position: absolute;
    left: 50%;
    bottom: 16px;
    transform: translateX(-50%);
    padding: 8px 16px;
    border-radius: var(--radius-pill);
    background: color-mix(in oklab, var(--on-media) 16%, transparent);
    color: var(--on-media);
    font-size: var(--fs-s);
    font-weight: 600;
    backdrop-filter: blur(12px);
  }
  .big {
    mask-image: linear-gradient(to bottom, transparent 0, var(--on-media) 20%, var(--on-media) 72%, transparent 100%);
  }
  .big .line {
    font-weight: 820;
    line-height: 1.08;
    letter-spacing: -0.028em;
    padding: 12px 0;
    transform: none;
    color: color-mix(in oklab, var(--on-media) 52%, transparent);
  }
  .big .line.sung {
    color: color-mix(in oklab, var(--on-media) 30%, transparent);
  }
  .big .line.away {
    opacity: 0.12;
  }
  .big .line.active .words {
    background: linear-gradient(90deg, var(--on-media) calc(var(--fill) * 100%), color-mix(in oklab, var(--on-media) 78%, transparent) calc(var(--fill) * 100% + 12%));
    -webkit-background-clip: text;
    background-clip: text;
    text-shadow: none;
  }
  .scroller.lite {
    mask-image: none;
  }
  .lite .line {
    transition:
      color var(--dur-4) var(--ease),
      opacity var(--dur-4) var(--ease);
  }
  .lite .line.active .words {
    background: none;
    -webkit-background-clip: border-box;
    background-clip: border-box;
    color: var(--on-media);
    text-shadow: none;
  }
  .big .dots i {
    width: 18px;
    height: 18px;
  }
  @media (prefers-reduced-motion: reduce) {
    .line,
    .rest,
    .intro {
      transition: none;
    }
    .dots i,
    .looking span {
      animation: none;
    }
  }
</style>
