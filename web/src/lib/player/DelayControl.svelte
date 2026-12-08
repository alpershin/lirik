<script lang="ts">
  import Icon from '../common/Icon.svelte'
  import { DELAY_MAX, DELAY_STEP, lyricsDelay, setLyricsDelay } from '../player.svelte'

  let open = $state(false)
  let box = $state<HTMLElement>()

  const fmt = (ms: number) => `${ms > 0 ? '+' : ms < 0 ? '−' : ''}${(Math.abs(ms) / 1000).toFixed(1)} с`
  const nudge = (step: number) => setLyricsDelay(lyricsDelay.ms + step)

  // [ and ] nudge the lyrics from anywhere on the page (a keyboard or a TV
  // remote with keys), as long as nothing is being typed.
  function onkey(e: KeyboardEvent) {
    const t = e.target as HTMLElement
    if (e.metaKey || e.ctrlKey || e.altKey || t.closest('input, textarea, [contenteditable], [role="dialog"]:not(.pop)')) return
    if (e.key === '[' || e.key === ']') {
      e.preventDefault()
      nudge(e.key === '[' ? -DELAY_STEP : DELAY_STEP)
    }
  }
</script>

<svelte:window onkeydown={onkey} onpointerdown={(e) => open && box && !box.contains(e.target as Node) && (open = false)} />

<div class="delay" bind:this={box}>
  <button
    class="ctl"
    class:set={lyricsDelay.ms !== 0}
    aria-label="Сдвиг текста: {fmt(lyricsDelay.ms)}"
    title="Сдвиг текста относительно звука ([ и ])"
    aria-expanded={open}
    onclick={() => (open = !open)}
  >
    <Icon name="clock" size={18} />
    {#if lyricsDelay.ms !== 0}<span class="badge tnum">{fmt(lyricsDelay.ms)}</span>{/if}
  </button>
  {#if open}
    <div class="pop" role="dialog" aria-label="Сдвиг текста">
      <p class="head">Сдвиг текста</p>
      <div class="row">
        <button class="step" aria-label="Текст раньше на 0.1 с" disabled={lyricsDelay.ms <= -DELAY_MAX} onclick={() => nudge(-DELAY_STEP)}><Icon name="minus" size={16} /></button>
        <output class="tnum" aria-live="polite">{fmt(lyricsDelay.ms)}</output>
        <button class="step" aria-label="Текст позже на 0.1 с" disabled={lyricsDelay.ms >= DELAY_MAX} onclick={() => nudge(DELAY_STEP)}><Icon name="plus" size={16} /></button>
      </div>
      <p class="hint">Текст отстаёт от голоса — жми «−». Звук идёт через Bluetooth-колонку или трансляцию и опаздывает — жми «+». Клавиши <kbd>[</kbd> и <kbd>]</kbd>.</p>
      {#if lyricsDelay.ms !== 0}<button class="reset" onclick={() => setLyricsDelay(0)}>Сбросить</button>{/if}
    </div>
  {/if}
</div>

<style>
  .delay {
    position: relative;
  }
  .ctl {
    position: relative;
  }
  .ctl.set {
    width: auto !important;
    padding: 0 10px;
    gap: 6px;
    grid-auto-flow: column;
    border-radius: var(--radius-pill) !important;
    color: var(--on-media) !important;
    background: color-mix(in oklab, var(--on-media) 12%, transparent);
  }
  .badge {
    font-size: var(--fs-xs);
    font-weight: 650;
    white-space: nowrap;
  }
  .pop {
    position: absolute;
    right: 0;
    top: 46px;
    width: 260px;
    padding: 12px;
    display: grid;
    gap: 10px;
    border-radius: var(--radius);
    background: var(--panel);
    color: var(--ink);
    box-shadow: var(--shadow-pop);
    z-index: var(--z-pop);
  }
  @media (max-width: 760px) {
    .pop {
      position: fixed;
      left: 12px;
      right: 12px;
      top: calc(60px + var(--safe-t, 0px));
      width: auto;
    }
  }
  .head {
    margin: 0;
    font-size: var(--fs-s);
    font-weight: 650;
  }
  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .step {
    display: grid;
    place-items: center;
    width: 44px;
    height: 44px;
    border-radius: 50%;
    background: var(--sunk);
    color: var(--ink);
  }
  .step:hover:not(:disabled) {
    background: var(--hover);
  }
  .step:disabled {
    opacity: 0.4;
  }
  output {
    font-size: var(--fs-xl);
    font-weight: 700;
  }
  .hint {
    margin: 0;
    font-size: var(--fs-xs);
    color: var(--muted);
  }
  kbd {
    font-family: var(--mono);
    padding: 0 4px;
    border-radius: 4px;
    background: var(--sunk);
  }
  .reset {
    justify-self: end;
    font-size: var(--fs-s);
    color: var(--accent, var(--ink));
  }
</style>
