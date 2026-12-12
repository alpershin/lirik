<script lang="ts">
  import { onMount } from 'svelte'
  import { fly } from 'svelte/transition'
  import { api, ApiError, playerApi } from './lib/api'
  import Icon, { type IconName } from './lib/common/Icon.svelte'
  import NowPlaying from './lib/player/NowPlaying.svelte'
  import { setPlayer } from './lib/player.svelte'
  import { href, router, type Route } from './lib/router.svelte'
  import { dismiss, ui } from './lib/ui.svelte'
  import History from './routes/History.svelte'
  import Login from './routes/Login.svelte'
  import LyricsList from './routes/LyricsList.svelte'
  import Own from './routes/Own.svelte'
  import Translations from './routes/Translations.svelte'
  import Now from './routes/Now.svelte'
  import Settings from './routes/Settings.svelte'
  import Sources from './routes/Sources.svelte'

  let owner = $state<boolean>()

  const nav: { route: Route; label: string; icon: IconName }[] = [
    { route: 'now', label: 'Now playing', icon: 'music' },
    { route: 'history', label: 'History', icon: 'clock' },
    { route: 'lyrics', label: 'Lyrics list', icon: 'flag' },
    { route: 'own', label: 'Your lyrics', icon: 'file' },
    { route: 'translations', label: 'Translations', icon: 'translate' },
    { route: 'sources', label: 'Sources', icon: 'speaker' },
    { route: 'settings', label: 'Settings', icon: 'settings' },
  ]

  onMount(() => {
    api.me().then((m) => (owner = m.owner)).catch(() => (owner = false))
  })

  $effect(() => {
    if (!owner) return
    const QUIET = 60_000
    let es: EventSource | undefined
    let retry: ReturnType<typeof setTimeout> | undefined
    let heard = Date.now()
    let closed = false
    const schedule = (ms: number) => {
      if (closed) return
      clearTimeout(retry)
      retry = setTimeout(open, ms)
    }
    const open = () => {
      if (closed) return
      clearTimeout(retry)
      retry = undefined
      es?.close()
      es = new EventSource('/api/v1/player/live')
      heard = Date.now()
      es.onopen = () => (heard = Date.now())
      es.addEventListener('ping', () => (heard = Date.now()))
      es.onmessage = (e) => {
        heard = Date.now()
        try {
          setPlayer(JSON.parse(e.data))
        } catch {}
      }
      es.onerror = () => {
        es?.close()
        schedule(3000)
      }
    }
    const check = () => {
      if (closed) return
      if (!es || es.readyState === EventSource.CLOSED || Date.now() - heard > QUIET) {
        open()
        playerApi.refresh().catch(() => {})
      }
    }
    open()
    const watch = setInterval(check, 15_000)
    const onVisible = () => document.visibilityState === 'visible' && check()
    const onSync = () => {
      playerApi.refresh().catch(() => {})
      check()
    }
    document.addEventListener('visibilitychange', onVisible)
    window.addEventListener('online', check)
    window.addEventListener('lirik:sync', onSync)
    playerApi.refresh().catch((e) => e instanceof ApiError && e.status === 401 && (owner = false))
    return () => {
      closed = true
      clearTimeout(retry)
      clearInterval(watch)
      document.removeEventListener('visibilitychange', onVisible)
      window.removeEventListener('online', check)
      window.removeEventListener('lirik:sync', onSync)
      es?.close()
    }
  })
</script>

{#if owner === false}
  <Login onin={() => (owner = true)} />
{:else if owner}
  {#if router.route === 'now'}
    <Now {nav} />
  {:else}
    <div class="shell">
      <nav aria-label="lirik">
        <a class="brand" href={href('now')}><img src="/icon.svg" alt="" width="24" height="24" /> lirik</a>
        {#each nav as n (n.route)}
          <a href={href(n.route)} class:on={router.route === n.route} aria-current={router.route === n.route ? 'page' : undefined}>
            <Icon name={n.icon} size={18} /><span>{n.label}</span>
          </a>
        {/each}
      </nav>
      <main>
        {#if router.route === 'history'}<History />
        {:else if router.route === 'lyrics'}<LyricsList />
        {:else if router.route === 'own'}<Own />
        {:else if router.route === 'translations'}<Translations />
        {:else if router.route === 'sources'}<Sources />
        {:else}<Settings />{/if}
      </main>
      <div class="mini"><NowPlaying /></div>
    </div>
  {/if}
{/if}

<div class="toasts" aria-live="polite">
  {#each ui.toasts as t (t.id)}
    <button class="toast" class:bad={t.bad} onclick={() => dismiss(t.id)} transition:fly={{ y: 12, duration: 160 }}>{t.text}</button>
  {/each}
</div>

<style>
  .shell {
    display: grid;
    grid-template-columns: 220px 1fr;
    min-height: 100dvh;
  }
  nav {
    position: sticky;
    top: 0;
    height: 100dvh;
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 16px 10px;
    border-right: 1px solid var(--line);
    background: var(--panel);
  }
  nav a {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 8px 10px;
    border-radius: var(--radius-s);
    color: var(--ink-2);
    text-decoration: none;
    font-weight: 500;
  }
  nav a:hover {
    background: var(--hover);
    color: var(--ink);
  }
  nav a.on {
    background: var(--select);
    color: var(--ink);
  }
  nav .brand {
    font-size: var(--fs-l);
    font-weight: 650;
    color: var(--ink);
    margin-bottom: 14px;
    letter-spacing: -0.01em;
  }
  main {
    min-width: 0;
    padding: 28px clamp(16px, 4vw, 48px) 120px;
    max-width: 1040px;
  }
  .mini {
    position: fixed;
    right: 16px;
    bottom: calc(16px + var(--safe-b));
    z-index: var(--z-panel);
  }
  .toasts {
    position: fixed;
    left: 50%;
    bottom: calc(20px + var(--safe-b));
    translate: -50% 0;
    display: flex;
    flex-direction: column;
    gap: 8px;
    z-index: var(--z-toast);
  }
  .toast {
    padding: 10px 14px;
    border-radius: var(--radius);
    background: var(--toast-bg);
    color: var(--toast-ink);
    box-shadow: var(--shadow-pop);
    font-size: var(--fs-s);
    max-width: min(480px, calc(100vw - 32px));
    text-align: left;
  }
  .toast.bad {
    background: var(--bad);
    color: #fff;
  }
  @media (max-width: 720px) {
    .shell {
      grid-template-columns: 1fr;
    }
    nav {
      position: fixed;
      top: auto;
      bottom: 0;
      left: 0;
      right: 0;
      height: auto;
      flex-direction: row;
      justify-content: space-around;
      padding: 6px 4px calc(6px + var(--safe-b));
      border-right: 0;
      border-top: 1px solid var(--line);
      z-index: var(--z-drawer);
    }
    nav .brand {
      display: none;
    }
    nav a {
      flex-direction: column;
      gap: 2px;
      padding: 6px;
      font-size: var(--fs-2xs);
    }
    main {
      padding-bottom: 160px;
    }
    .mini {
      bottom: calc(76px + var(--safe-b));
      left: 12px;
      right: 12px;
    }
  }
</style>
