<script lang="ts">
  import { untrack } from 'svelte'
  import type { SearchTrack } from '../api'
  import Icon from '../common/Icon.svelte'
  import { fmtTime, player } from '../player.svelte'
  import { toastError } from '../ui.svelte'

  let {
    search,
    queue,
    enqueue,
    startOpen = false,
  }: {
    search: (q: string) => Promise<SearchTrack[]>
    queue: () => Promise<SearchTrack[]>
    enqueue: (uri: string) => Promise<void>
    startOpen?: boolean
  } = $props()

  let open = $state(false)
  // A guest who came by the party screen's QR code wants to order a song:
  // the search opens once, as soon as the page knows there is a queue.
  let opened = false
  $effect(() => {
    if (untrack(() => startOpen) && player.queue && !opened) {
      opened = true
      open = true
      loadQueue()
    }
  })
  let tab = $state<'search' | 'queue'>('search')
  let q = $state('')
  let results = $state<SearchTrack[]>([])
  let upcoming = $state<SearchTrack[]>([])
  let searching = $state(false)
  let loadingQueue = $state(false)
  let err = $state('')
  let adding = $state<Record<string, 'busy' | 'done'>>({})
  let seq = 0

  function toggle() {
    open = !open
    if (open) loadQueue()
  }

  function close() {
    open = false
  }

  async function loadQueue() {
    loadingQueue = true
    try {
      upcoming = await queue()
    } catch {
      // Queue may be unavailable when no device is active.
    } finally {
      loadingQueue = false
    }
  }

  $effect(() => {
    const text = q.trim()
    if (!open) return
    if (!text) {
      results = []
      err = ''
      searching = false
      return
    }
    const mine = ++seq
    searching = true
    err = ''
    const timer = setTimeout(async () => {
      try {
        const list = await search(text)
        if (mine === seq) results = list
      } catch (e) {
        if (mine === seq) err = e instanceof Error ? e.message : String(e)
      } finally {
        if (mine === seq) searching = false
      }
    }, 300)
    return () => clearTimeout(timer)
  })

  async function add(t: SearchTrack) {
    if (adding[t.uri] === 'busy') return
    adding = { ...adding, [t.uri]: 'busy' }
    try {
      await enqueue(t.uri)
      adding = { ...adding, [t.uri]: 'done' }
      loadQueue()
      setTimeout(() => {
        const next = { ...adding }
        delete next[t.uri]
        adding = next
      }, 3000)
    } catch (e) {
      const next = { ...adding }
      delete next[t.uri]
      adding = next
      toastError(e, 'Не удалось добавить трек в очередь')
    }
  }
</script>

<svelte:window onkeydown={(e) => open && e.key === 'Escape' && (e.preventDefault(), close())} />

{#if player.queue}
  <button class="ctl" aria-label="Поиск и очередь" title="Поиск и очередь" aria-expanded={open} onclick={toggle}>
    <Icon name="search" size={18} />
  </button>
{/if}

{#if open}
  <div class="backdrop" role="presentation" onclick={close}></div>
  <div class="drawer" role="dialog" aria-modal="true" aria-label="Поиск и очередь">
    <header class="head">
      <div class="tabs" role="tablist">
        <button class="tab" class:on={tab === 'search'} role="tab" aria-selected={tab === 'search'} onclick={() => (tab = 'search')}>
          <Icon name="search" size={15} />Поиск
        </button>
        <button
          class="tab"
          class:on={tab === 'queue'}
          role="tab"
          aria-selected={tab === 'queue'}
          onclick={() => {
            tab = 'queue'
            loadQueue()
          }}
        >
          <Icon name="music" size={15} />Очередь{#if upcoming.length}<span class="badge">{upcoming.length}</span>{/if}
        </button>
      </div>
      <button class="close" aria-label="Закрыть" onclick={close}><Icon name="x" size={18} /></button>
    </header>

    {#if tab === 'search'}
      <div class="searchbar">
        <Icon name="search" size={16} />
        <!-- svelte-ignore a11y_autofocus -->
        <input class="input" type="search" placeholder="Исполнитель или название песни..." autofocus bind:value={q} />
        {#if q}
          <button class="clear" aria-label="Очистить" onclick={() => (q = '')}><Icon name="x" size={14} /></button>
        {/if}
      </div>

      <div class="list">
        {#if err}
          <p class="msg err">{err}</p>
        {:else if searching && !results.length}
          <p class="msg">Ищем в Spotify...</p>
        {:else if q.trim() && !results.length}
          <p class="msg">Ничего не нашлось</p>
        {:else if !q.trim()}
          <p class="msg">Начни вводить название трека — результаты появятся сразу.</p>
        {:else}
          {#each results as t (t.uri)}
            {@const st = adding[t.uri]}
            <div class="row">
              {#if t.art}
                <img class="art" src={t.art} alt="" loading="lazy" />
              {:else}
                <div class="art blank"><Icon name="music" size={16} /></div>
              {/if}
              <div class="meta">
                <div class="title">
                  <span class="name">{t.title}</span>
                  {#if t.synced}
                    <span class="karaoke" title="Есть синхронизированный текст"><Icon name="mic" size={12} /></span>
                  {:else if t.hasLyrics}
                    <span class="karaoke plain" title="Есть текст"><Icon name="mic" size={12} /></span>
                  {/if}
                </div>
                <div class="sub">
                  <span>{t.artists.join(', ')}</span>
                  {#if t.durationMs}
                    <span class="dot">·</span>
                    <span>{fmtTime(t.durationMs)}</span>
                  {/if}
                </div>
              </div>
              <button
                class="add"
                class:done={st === 'done'}
                disabled={st === 'busy'}
                aria-label="Добавить в очередь"
                title="Добавить в очередь"
                onclick={() => add(t)}
              >
                <Icon name={st === 'done' ? 'check' : 'plus'} size={16} />
              </button>
            </div>
          {/each}
        {/if}
      </div>
    {:else}
      <div class="qbar">
        <span>Следующие треки в Spotify</span>
        <button class="ref" aria-label="Обновить очередь" onclick={loadQueue} disabled={loadingQueue}>
          <Icon name="refresh" size={14} />
        </button>
      </div>
      <div class="list">
        {#if loadingQueue && !upcoming.length}
          <p class="msg">Загружаем очередь...</p>
        {:else if !upcoming.length}
          <p class="msg">Очередь пуста или плеер не активен.</p>
        {:else}
          {#each upcoming as t, i (`${t.uri}:${i}`)}
            <div class="row">
              {#if t.art}
                <img class="art" src={t.art} alt="" loading="lazy" />
              {:else}
                <div class="art blank"><Icon name="music" size={16} /></div>
              {/if}
              <div class="meta">
                <div class="title">
                  <span class="name">{t.title}</span>
                  {#if t.synced}
                    <span class="karaoke" title="Есть синхронизированный текст"><Icon name="mic" size={12} /></span>
                  {/if}
                </div>
                <div class="sub">
                  <span>{t.artists.join(', ')}</span>
                  {#if t.durationMs}
                    <span class="dot">·</span>
                    <span>{fmtTime(t.durationMs)}</span>
                  {/if}
                </div>
              </div>
            </div>
          {/each}
        {/if}
      </div>
    {/if}
  </div>
{/if}

<style>
  .ctl {
    display: grid;
    place-items: center;
    width: 40px;
    height: 40px;
    border-radius: var(--radius-pill);
    color: var(--on-media);
    opacity: 0.85;
  }
  .ctl:hover {
    opacity: 1;
    background: rgb(255 255 255 / 0.1);
  }
  .backdrop {
    position: fixed;
    inset: 0;
    background: rgb(0 0 0 / 0.45);
    backdrop-filter: blur(4px);
    z-index: var(--z-modal);
  }
  .drawer {
    position: fixed;
    top: 12px;
    right: 12px;
    bottom: 12px;
    width: min(420px, calc(100vw - 24px));
    display: flex;
    flex-direction: column;
    border-radius: var(--radius);
    background: color-mix(in oklab, var(--panel) 94%, transparent);
    color: var(--ink);
    box-shadow: var(--shadow-pop);
    z-index: calc(var(--z-modal) + 1);
    overflow: hidden;
  }
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 12px 14px;
    border-bottom: 1px solid var(--line);
    gap: 8px;
  }
  .tabs {
    display: flex;
    gap: 6px;
  }
  .tab {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 6px 12px;
    border-radius: var(--radius-pill);
    font-size: var(--fs-s);
    font-weight: 600;
    color: var(--muted);
  }
  .tab.on {
    background: var(--hover);
    color: var(--ink);
  }
  .badge {
    font-size: 11px;
    padding: 1px 6px;
    border-radius: var(--radius-pill);
    background: rgb(255 255 255 / 0.12);
  }
  .close,
  .ref,
  .clear {
    display: grid;
    place-items: center;
    width: 32px;
    height: 32px;
    border-radius: var(--radius-pill);
    color: var(--muted);
  }
  .close:hover,
  .ref:hover,
  .clear:hover {
    background: var(--hover);
    color: var(--ink);
  }
  .searchbar {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 12px 14px 8px;
    padding: 0 10px;
    border: 1px solid var(--line);
    border-radius: var(--radius-s);
    background: var(--bg);
    color: var(--muted);
  }
  .input {
    flex: 1;
    min-width: 0;
    height: 40px;
    border: 0;
    background: transparent;
    color: var(--ink);
    font: inherit;
    outline: none;
  }
  .qbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 10px 14px 4px;
    font-size: var(--fs-s);
    color: var(--muted);
  }
  .list {
    flex: 1;
    overflow-y: auto;
    padding: 6px 10px 14px;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 6px 8px;
    border-radius: var(--radius-s);
  }
  .row:hover {
    background: var(--hover);
  }
  .art {
    width: 44px;
    height: 44px;
    border-radius: 6px;
    object-fit: cover;
    flex-shrink: 0;
    background: var(--hover);
  }
  .art.blank {
    display: grid;
    place-items: center;
    color: var(--muted);
  }
  .meta {
    flex: 1;
    min-width: 0;
  }
  .title {
    display: flex;
    align-items: center;
    gap: 5px;
    font-weight: 600;
    font-size: var(--fs-s);
  }
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .karaoke {
    display: inline-flex;
    color: #22c55e;
    flex-shrink: 0;
  }
  .karaoke.plain {
    color: var(--muted);
  }
  .sub {
    display: flex;
    align-items: center;
    gap: 4px;
    font-size: 12px;
    color: var(--muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .dot {
    opacity: 0.6;
  }
  .add {
    display: grid;
    place-items: center;
    width: 34px;
    height: 34px;
    border-radius: var(--radius-pill);
    background: var(--hover);
    color: var(--ink);
    flex-shrink: 0;
  }
  .add:hover:not(:disabled) {
    filter: brightness(1.15);
  }
  .add.done {
    background: #16a34a;
    color: #fff;
  }
  .msg {
    margin: 24px 12px;
    text-align: center;
    font-size: var(--fs-s);
    color: var(--muted);
  }
  .err {
    color: var(--bad);
  }
</style>
