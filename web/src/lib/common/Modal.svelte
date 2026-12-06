<script lang="ts">
  import type { Snippet } from 'svelte'
  import { fade, scale } from 'svelte/transition'
  import Icon, { type IconName } from './Icon.svelte'

  let { label, title, icon, width = 480, onclose, children }: { label: string; title: string; icon?: IconName; width?: number; onclose: () => void; children: Snippet } = $props()

  let box = $state<HTMLElement>()
  $effect(() => box?.focus())
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && onclose()} />

<div class="scrim" transition:fade={{ duration: 120 }} onclick={onclose} role="presentation"></div>
<div class="modal" role="dialog" aria-modal="true" aria-label={label} tabindex="-1" bind:this={box} style:--w="{width}px" transition:scale={{ duration: 160, start: 0.97 }}>
  <header>
    {#if icon}<Icon name={icon} size={18} />{/if}
    <h2>{title}</h2>
    <button class="close" aria-label="Close" onclick={onclose}><Icon name="x" size={18} /></button>
  </header>
  {@render children()}
</div>

<style>
  .scrim {
    position: fixed;
    inset: 0;
    background: var(--scrim);
    z-index: var(--z-modal);
  }
  .modal {
    position: fixed;
    left: 50%;
    top: 50%;
    translate: -50% -50%;
    width: min(var(--w), calc(100vw - 24px));
    max-height: calc(100dvh - 48px);
    overflow: auto;
    background: var(--panel);
    color: var(--ink);
    border-radius: var(--radius-l);
    box-shadow: var(--shadow-pop);
    z-index: calc(var(--z-modal) + 1);
    outline: none;
  }
  header {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 14px 16px 6px;
  }
  h2 {
    flex: 1;
    margin: 0;
    font-size: var(--fs-l);
    font-weight: 600;
  }
  .close {
    display: grid;
    place-items: center;
    width: 32px;
    height: 32px;
    border-radius: var(--radius-pill);
    color: var(--muted);
  }
  .close:hover {
    background: var(--hover);
    color: var(--ink);
  }
</style>
