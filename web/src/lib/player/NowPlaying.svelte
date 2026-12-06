<script lang="ts">
  import { onDestroy } from 'svelte'
  import { artists, canDo, current, positionOf, ticking, togglePlay } from '../player.svelte'
  import { go, href } from '../router.svelte'
  import Icon from '../common/Icon.svelte'
  import Bars from './Bars.svelte'

  let { dock = 'side', onnavigate }: { dock?: 'side' | 'bar'; onnavigate?: () => void } = $props()

  const s = $derived(current())
  let progress = $state(0)
  const stop = ticking((now) => {
    const x = current()
    progress = x?.track.durationMs ? positionOf(x, now) / x.track.durationMs : 0
  })
  onDestroy(stop)

  function open(e: MouseEvent) {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return
    e.preventDefault()
    go('now')
    onnavigate?.()
  }
</script>

{#if s}
  <div class="now {dock}" class:paused={!s.playing} style="--p: {progress}">
    <a href={href('now')} class="open" onclick={open} aria-label="Now playing: {s.track.title}{artists(s) ? ' by ' + artists(s) : ''}" title="g then m">
      <span class="art">
        {#if s.art}<img src={s.art} alt="" />{:else}<Icon name="music" size={16} />{/if}
        {#if s.playing}<span class="eq"><Bars playing size={12} /></span>{/if}
      </span>
      <span class="text">
        <span class="title">{s.track.title}</span>
        <span class="by">{artists(s) || s.player}{#if s.device}<span class="dev"> · {s.device}</span>{/if}</span>
      </span>
    </a>
    {#if canDo(s, s.playing ? 'pause' : 'play')}
      <button class="pp" aria-label={s.playing ? 'Pause' : 'Play'} onclick={() => togglePlay(s)}>
        <Icon name={s.playing ? 'pause' : 'play'} size={16} fill stroke={0} />
      </button>
    {/if}
    <span class="line" aria-hidden="true"></span>
  </div>
{/if}

<style>
  .now {
    position: relative;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 6px 8px;
    border-radius: var(--radius);
    background: var(--panel);
    box-shadow: inset 0 0 0 1px var(--line);
    overflow: hidden;
  }
  .side {
    margin: 4px 0 8px;
  }
  .bar {
    position: fixed;
    left: 8px;
    right: 8px;
    bottom: calc(var(--tabbar-base, 56px) + var(--safe-b) + 6px);
    z-index: calc(var(--z-drawer) - 3);
    padding: 6px 8px 8px 6px;
    box-shadow: var(--shadow-pop);
    background: var(--surface);
  }
  .open {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 10px;
    color: inherit;
    text-decoration: none;
  }
  .art {
    position: relative;
    flex: none;
    width: 36px;
    height: 36px;
    display: grid;
    place-items: center;
    border-radius: var(--radius-s);
    background: var(--hover);
    color: var(--ink-3);
    overflow: hidden;
  }
  .bar .art {
    width: 40px;
    height: 40px;
  }
  .art img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .eq {
    position: absolute;
    inset: 0;
    display: grid;
    place-items: center;
    background: var(--media-scrim);
    color: var(--on-media);
  }
  .text {
    min-width: 0;
    display: grid;
    gap: 1px;
  }
  .title,
  .by {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .title {
    font-weight: 600;
    font-size: var(--fs-s);
  }
  .by {
    color: var(--ink-3);
    font-size: var(--fs-xs);
  }
  .side .dev {
    display: none;
  }
  .paused .title {
    color: var(--ink-2);
  }
  .pp {
    flex: none;
    width: 32px;
    height: 32px;
    display: grid;
    place-items: center;
    border-radius: 50%;
    color: var(--ink);
  }
  @media (hover: hover) {
    .pp:hover {
      background: var(--hover);
    }
    .open:hover .title {
      text-decoration: underline;
      text-underline-offset: 2px;
    }
  }
  .line {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    height: 2px;
    background: var(--line);
  }
  .line::after {
    content: '';
    position: absolute;
    inset: 0;
    transform: scaleX(var(--p));
    transform-origin: left;
    background: var(--accent);
  }
</style>
