<script lang="ts">
  import { untrack } from 'svelte'
  import { NOW_PLAYING, playerApi, type PlayerPage, type PlayerView } from '../lib/api'
  import Icon from '../lib/common/Icon.svelte'
  import PlayerStage from '../lib/player/PlayerStage.svelte'
  import QueueDrawer from '../lib/player/QueueDrawer.svelte'
  import { load, save } from '../lib/local'
  import { controlThrough, player, setPlayer } from '../lib/player.svelte'
  import { guestLink, type TvSetup } from '../lib/player/tv'

  const first: PlayerPage = { state: 'off' }

  const keyName = 'player.share'
  const controlName = 'player.control'
  // A QR code from the party screen carries the page's key after #k=, so
  // guests in the room skip its PIN; it is kept like an entered one and
  // taken out of the address. ?order=1 opens the song search at once.
  const invited = new URLSearchParams(location.hash.slice(1)).get('k')
  if (invited) {
    save(keyName, invited)
    history.replaceState(null, '', location.pathname + location.search)
  }
  const ordering = new URLSearchParams(location.search).get('order') === '1'
  let key = $state<string>(load(keyName, ''))
  let control = $state<string>(load(controlName, ''))
  let phase = $state<PlayerPage['state']>(untrack(() => first.state))
  let controls = $state<PlayerPage['controls']>()
  let asking = $state(false)
  let passcode = $state('')
  let error = $state('')
  let busy = $state(false)

  controlThrough((_, c) => playerApi.controlShared(control, c))

  const tv: TvSetup = {
    queue: () => (player.queue ? playerApi.queueShared(key, control)() : Promise.resolve([])),
    link: async () => guestLink(undefined, key),
  }

  // withKey makes the art addresses carry the keys, since an image is
  // fetched without the page's script.
  const withKey = (v: PlayerView, q: string): PlayerView => (q ? { ...v, sessions: v.sessions.map((s) => (s.art ? { ...s, art: `${s.art}?${q}` } : s)) } : v)

  const query = (k: string, c: string) => new URLSearchParams(Object.entries({ k, c }).filter(([, v]) => v)).toString()

  function show(p: PlayerPage, q: string) {
    phase = p.state
    controls = p.controls
    if (p.view) setPlayer(withKey(p.view, q))
  }
  untrack(() => show(first, ''))

  // The stream pings every 25 s; one quiet for longer or closed on a
  // network/memory hiccup is reopened with backoff so the TV never freezes
  // on an old song.
  const QUIET = 60_000
  let generation = $state(0)
  let backoff = 2000

  $effect(() => {
    const k = key
    const c = control
    void generation
    if (!k && !c && untrack(() => phase) === 'locked') return
    const q = query(k, c)
    const es = new EventSource(`${NOW_PLAYING}/live${q ? `?${q}` : ''}`)
    let heard = Date.now()
    let lockedByServer = false
    let retry: ReturnType<typeof setTimeout> | undefined
    let closed = false

    const reopen = (delay = 0) => {
      if (closed || lockedByServer || retry) return
      es.close()
      if (delay <= 0) {
        generation++
        return
      }
      retry = setTimeout(() => {
        retry = undefined
        if (!closed && !lockedByServer) generation++
      }, delay)
      backoff = Math.min(backoff * 2, 15_000)
    }

    const fetchState = () => {
      fetch(`${NOW_PLAYING}/state${q ? `?${q}` : ''}`)
        .then((r) => (r.ok ? r.json() : null))
        .then((p: PlayerPage | null) => {
          if (!p || closed) return
          heard = Date.now()
          show(p, q)
        })
        .catch(() => {})
    }

    const check = () => {
      if (closed || lockedByServer) return
      if (es.readyState === EventSource.CLOSED || Date.now() - heard > QUIET) {
        fetchState()
        reopen(0)
      }
    }

    const watch = setInterval(check, 15_000)
    const visible = () => document.visibilityState === 'visible' && check()
    const onOnline = () => check()
    const onSync = () => {
      if (closed || lockedByServer) return
      fetchState()
      if (es.readyState === EventSource.CLOSED || Date.now() - heard > 30_000) reopen(0)
    }
    document.addEventListener('visibilitychange', visible)
    window.addEventListener('online', onOnline)
    window.addEventListener('lirik:sync', onSync)

    es.addEventListener('ping', () => {
      heard = Date.now()
      backoff = 2000
    })
    es.onopen = () => {
      heard = Date.now()
      backoff = 2000
    }
    es.onerror = () => {
      if (!lockedByServer) reopen(backoff)
    }
    es.onmessage = (e) => {
      heard = Date.now()
      backoff = 2000
      let p: PlayerPage
      try {
        p = JSON.parse(e.data)
      } catch {
        return
      }
      if (c && p.controls !== 'on') forget()
      if (p.state === 'locked' && k) {
        save(keyName, undefined)
        key = ''
      }
      show(p, q)
      if (p.state === 'locked') {
        lockedByServer = true
        es.close()
      }
    }
    return () => {
      closed = true
      clearTimeout(retry)
      clearInterval(watch)
      document.removeEventListener('visibilitychange', visible)
      window.removeEventListener('online', onOnline)
      window.removeEventListener('lirik:sync', onSync)
      es.close()
    }
  })

  function forget() {
    save(controlName, undefined)
    control = ''
  }

  async function unlock() {
    busy = true
    error = ''
    try {
      const r = await playerApi.unlockShared(passcode)
      if (asking && !r.control) throw new Error('Это не PIN управления и не PIN экрана')
      save(keyName, r.key)
      key = r.key
      if (r.control) {
        save(controlName, r.control)
        control = r.control
      }
      passcode = ''
      asking = false
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }

  function closeAsk() {
    asking = false
    passcode = error = ''
  }
</script>

<svelte:window onkeydown={(e) => asking && e.key === 'Escape' && (e.preventDefault(), closeAsk())} />

{#snippet pinForm(label: string)}
  <form onsubmit={(e) => (e.preventDefault(), unlock())}>
    <!-- svelte-ignore a11y_autofocus -->
    <input class="field" type="password" inputmode="numeric" autocomplete="current-password" aria-label="PIN" placeholder="PIN" autofocus={asking} bind:value={passcode} />
    <button class="btn primary" disabled={busy || !passcode}>{label}</button>
  </form>
  {#if error}<p class="err" role="alert">{error}</p>{/if}
{/snippet}

{#if phase === 'open' || (phase === 'locked' && (key || control))}
  <PlayerStage flag={controls === 'on' ? playerApi.flagShared(control) : undefined} make={playerApi.makeExtrasShared(key, control)} {tv}>
    {#snippet actions()}
      {#if controls === 'on'}
        {#await import('../lib/player/WebPlayerButton.svelte') then { default: WebPlayerButton }}
          <WebPlayerButton token={() => playerApi.webTokenShared(control)} transfer={(d, p) => playerApi.transferShared(control, d, p)} />
        {/await}
      {/if}
      <QueueDrawer startOpen={ordering} search={playerApi.searchShared(key, control)} queue={playerApi.queueShared(key, control)} enqueue={playerApi.enqueueShared(key, control)} />
      {#if controls === 'on'}
        <button class="ctl" aria-label="Lock the controls" title="Lock the controls" onclick={forget}><Icon name="lock" size={18} /></button>
      {:else if controls === 'ask'}
        <button class="ctl" aria-label="Управление или экран" title="Управление или экран: PIN" onclick={() => (asking = true)}><Icon name="key" size={18} /></button>
      {/if}
    {/snippet}
    {#snippet empty()}
      <p>Nothing right now. This page follows along as soon as something starts.</p>
    {/snippet}
  </PlayerStage>
  {#if asking}
    <div class="gate over" role="dialog" aria-modal="true" aria-label="Управление или экран">
      <Icon name="key" size={32} />
      <h1>Управление или экран</h1>
      <p>PIN управления даёт плей, паузу и переключение треков. PIN экрана — ещё и звук Spotify в этом браузере (для ТВ). Браузер запомнит его.</p>
      {@render pinForm('Unlock')}
      <button class="btn ghost" onclick={closeAsk}>Cancel</button>
    </div>
  {/if}
{:else}
  <main class="gate">
    <Icon name={phase === 'locked' ? 'lock' : 'music'} size={32} />
    {#if phase === 'locked'}
      <h1>Now playing</h1>
      {@render pinForm('Open')}
    {:else}
      <h1>Not sharing right now</h1>
      <p>What plays shows here while sharing is on.</p>
    {/if}
  </main>
{/if}

<style>
  .gate {
    position: fixed;
    inset: 0;
    display: grid;
    place-content: center;
    justify-items: center;
    gap: 12px;
    padding: 24px;
    text-align: center;
    color: var(--on-media);
    background: var(--media-bg);
  }
  .over {
    z-index: var(--z-modal);
    background: color-mix(in oklab, var(--media-bg) 88%, transparent);
    backdrop-filter: blur(12px);
  }
  h1 {
    margin: 0;
    font-size: var(--fs-xl);
  }
  p {
    margin: 0;
    color: color-mix(in oklab, var(--on-media) 70%, transparent);
  }
  form {
    display: flex;
    gap: 8px;
  }
  .field {
    width: 12em;
  }
  .err {
    color: var(--bad);
  }
</style>
