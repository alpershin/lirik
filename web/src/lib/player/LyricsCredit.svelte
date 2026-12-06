<script lang="ts">
  import type { Lyrics } from '../api'
  import Icon from '../common/Icon.svelte'

  let { lyrics }: { lyrics: Lyrics } = $props()

  const ORIGIN = { player: "the player's own", lookup: 'found by Wisp', manual: 'set by hand' }
  const WHEN = { player: 'Sent', lookup: 'Looked up', manual: 'Set' }

  let open = $state(false)
  let box = $state<HTMLElement>()

  const from = $derived([lyrics.source, lyrics.origin && ORIGIN[lyrics.origin]].filter(Boolean).join(', ').replace(/^./, (c) => c.toUpperCase()) || 'Unknown')
  const label = $derived(lyrics.source || (lyrics.origin === 'manual' ? 'Set by hand' : 'Lyrics'))
  const timing = $derived(lyrics.instrumental ? 'Instrumental' : lyrics.synced ? `Synced, ${lyrics.lines.length} lines` : `Plain text, ${lyrics.lines.length} lines, not synced`)
  const when = $derived(lyrics.at ? new Date(lyrics.at).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' }) : '')
  const host = $derived.by(() => {
    try {
      return lyrics.url ? new URL(lyrics.url).host : ''
    } catch {
      return ''
    }
  })

  $effect(() => {
    if (!open) return
    const away = (e: PointerEvent) => !box?.contains(e.target as Node) && (open = false)
    const esc = (e: KeyboardEvent) => e.key === 'Escape' && (open = false)
    window.addEventListener('pointerdown', away, true)
    window.addEventListener('keydown', esc)
    return () => {
      window.removeEventListener('pointerdown', away, true)
      window.removeEventListener('keydown', esc)
    }
  })
</script>

<div class="credit" bind:this={box}>
  {#if open}
    <div class="card" role="dialog" aria-label="Where these lyrics come from">
      <dl>
        <dt>From</dt>
        <dd>{from}</dd>
        {#if lyrics.record}
          <dt>Record</dt>
          <dd>{lyrics.record}</dd>
        {/if}
        {#if lyrics.match}
          <dt>Matched on</dt>
          <dd>{lyrics.match}</dd>
        {/if}
        <dt>Timing</dt>
        <dd>{timing}</dd>
        {#if lyrics.note}
          <dt>Note</dt>
          <dd class="note">{lyrics.note}</dd>
        {/if}
        {#if when}
          <dt>{WHEN[lyrics.origin ?? 'lookup']}</dt>
          <dd>{when}</dd>
        {/if}
      </dl>
      {#if lyrics.url}
        <a class="open" href={lyrics.url} target="_blank" rel="noopener noreferrer">Open on {host || 'the web'} <Icon name="ext" size={12} /></a>
      {/if}
    </div>
  {/if}
  <button class="about" class:shown={open} aria-expanded={open} aria-label="Lyrics from {label}: where they come from" onclick={() => (open = !open)}>
    <Icon name="info" size={14} />
  </button>
</div>

<style>
  .credit {
    position: absolute;
    right: 0;
    bottom: 8px;
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: 8px;
    z-index: 1;
  }
  .about {
    display: grid;
    place-items: center;
    width: 32px;
    height: 32px;
    background: none;
    color: color-mix(in oklab, var(--on-media) 22%, transparent);
    transition: color var(--dur-3) var(--ease);
  }
  .about:focus-visible,
  .about.shown {
    color: color-mix(in oklab, var(--on-media) 70%, transparent);
  }
  @media (hover: hover) {
    .about:hover {
      color: color-mix(in oklab, var(--on-media) 70%, transparent);
    }
  }
  .card {
    width: min(340px, calc(100vw - 32px));
    padding: 14px 16px;
    border-radius: var(--radius-l);
    background: color-mix(in oklab, var(--art-base, var(--media-bg)) 60%, var(--media-bg));
    border: 1px solid color-mix(in oklab, var(--on-media) 14%, transparent);
    box-shadow: var(--shadow-pop);
    backdrop-filter: blur(20px);
    color: var(--on-media);
    font-size: var(--fs-s);
    animation: rise var(--dur-3) var(--ease);
  }
  dl {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: 6px 14px;
    margin: 0;
  }
  dt {
    color: color-mix(in oklab, var(--on-media) 55%, transparent);
  }
  dd {
    margin: 0;
    overflow-wrap: anywhere;
  }
  .note {
    white-space: pre-line;
  }
  .open {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    margin-top: 12px;
    color: var(--on-media);
    font-weight: 600;
    text-decoration: underline;
    text-underline-offset: 3px;
    text-decoration-color: color-mix(in oklab, var(--on-media) 40%, transparent);
  }
  @keyframes rise {
    from {
      opacity: 0;
      transform: translateY(4px);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .card {
      animation: none;
    }
  }
</style>
