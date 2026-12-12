<script lang="ts">
  import { onDestroy } from 'svelte'
  import { playerApi } from '../api'
  import Icon from '../common/Icon.svelte'
  import { player } from '../player.svelte'
  import { toastError } from '../ui.svelte'

  // token and transfer are the owner's by default; the party's screen on
  // the public page gives its own, behind the screen's PIN.
  let {
    token = playerApi.webToken,
    transfer = playerApi.transfer,
  }: { token?: () => Promise<{ token: string }>; transfer?: (deviceId: string, play: boolean) => Promise<void> } = $props()

  interface SpotifyState {
    track_window?: {
      current_track?: { id?: string }
    }
  }

  interface SpotifyPlayer {
    connect(): Promise<boolean>
    disconnect(): void
    addListener(event: 'player_state_changed', cb: (state: SpotifyState | null) => void): void
    addListener(event: string, cb: (data: { device_id?: string; message?: string }) => void): void
    removeListener?(event: string): void
  }

  interface SpotifySDK {
    Player: new (opts: {
      name: string
      getOAuthToken: (cb: (token: string) => void) => void
      volume?: number
    }) => SpotifyPlayer
  }

  type WinWithSpotify = Window & {
    Spotify?: SpotifySDK
    onSpotifyWebPlaybackSDKReady?: () => void
  }

  let status = $state<'off' | 'connecting' | 'ready'>('off')
  let instance: SpotifyPlayer | null = null
  let reconnectTimer: ReturnType<typeof setTimeout> | undefined
  let lastTrackId = ''

  function loadSDK(): Promise<SpotifySDK> {
    const w = window as WinWithSpotify
    if (w.Spotify) return Promise.resolve(w.Spotify)
    return new Promise((resolve, reject) => {
      const prev = w.onSpotifyWebPlaybackSDKReady
      w.onSpotifyWebPlaybackSDKReady = () => {
        prev?.()
        if (w.Spotify) resolve(w.Spotify)
        else reject(new Error('Spotify SDK failed to initialize'))
      }
      if (!document.querySelector('script[src="https://sdk.scdn.co/spotify-player.js"]')) {
        const s = document.createElement('script')
        s.src = 'https://sdk.scdn.co/spotify-player.js'
        s.async = true
        s.onerror = () => reject(new Error('Could not load Spotify Web Playback SDK'))
        document.head.appendChild(s)
      }
    })
  }

  const EVENTS = ['ready', 'not_ready', 'player_state_changed', 'initialization_error', 'authentication_error', 'account_error', 'playback_error']

  function disconnect() {
    clearTimeout(reconnectTimer)
    reconnectTimer = undefined
    if (instance) {
      for (const ev of EVENTS) instance.removeListener?.(ev)
      instance.disconnect()
    }
    instance = null
    lastTrackId = ''
    status = 'off'
  }

  async function toggle() {
    if (status !== 'off') {
      disconnect()
      return
    }
    status = 'connecting'
    try {
      // Verify the server can mint a streaming token before loading the SDK.
      await token()
      const sdk = await loadSDK()
      const p = new sdk.Player({
        name: 'lirik Karaoke',
        volume: 0.85,
        getOAuthToken: (cb) => {
          token()
            .then((r) => cb(r.token))
            .catch((e) => {
              toastError(e, 'Не удалось получить токен Spotify')
              disconnect()
            })
        },
      })
      p.addListener('ready', async ({ device_id }) => {
        clearTimeout(reconnectTimer)
        reconnectTimer = undefined
        status = 'ready'
        if (device_id) {
          try {
            await transfer(device_id, true)
          } catch (e) {
            toastError(e, 'Плеер готов, выбери «lirik Karaoke» в Spotify Connect')
          }
        }
      })
      p.addListener('not_ready', () => {
        if (status === 'ready') {
          status = 'connecting'
          clearTimeout(reconnectTimer)
          reconnectTimer = setTimeout(() => {
            if (instance === p && status === 'connecting') p.connect().catch(() => {})
          }, 5000)
        }
      })
      p.addListener('player_state_changed', (st) => {
        const id = st?.track_window?.current_track?.id ?? ''
        if (id && id !== lastTrackId) {
          lastTrackId = id
          // Poke the page's SSE watcher so track switches never stall on TV.
          window.dispatchEvent(new Event('lirik:sync'))
        }
      })
      for (const ev of ['initialization_error', 'authentication_error', 'account_error', 'playback_error']) {
        p.addListener(ev, ({ message }) => {
          toastError(new Error(message || ev), 'Ошибка браузерного плеера Spotify')
          if (ev !== 'playback_error') disconnect()
        })
      }
      instance = p
      const ok = await p.connect()
      if (!ok) {
        disconnect()
        toastError(new Error('Spotify SDK connection rejected'), 'Не удалось подключить плеер в браузере')
      }
    } catch (e) {
      disconnect()
      toastError(e, 'Не удалось запустить Spotify в браузере')
    }
  }

  onDestroy(disconnect)
</script>

{#if player.webPlay}
  <button
    class="ctl"
    class:ready={status === 'ready'}
    class:busy={status === 'connecting'}
    aria-label={status === 'ready' ? 'Отключить звук в этом браузере' : 'Играть Spotify в этом браузере'}
    title={status === 'ready' ? 'Звук играет в этом браузере (нажми, чтобы отключить)' : 'Играть Spotify прямо в этом браузере'}
    onclick={toggle}
  >
    <Icon name="speaker" size={18} />
    {#if status !== 'off'}<span class="dot"></span>{/if}
  </button>
{/if}

<style>
  .ctl {
    position: relative;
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
  .ctl.ready {
    opacity: 1;
    color: #4ade80;
  }
  .ctl.busy {
    opacity: 0.65;
  }
  .dot {
    position: absolute;
    right: 7px;
    bottom: 7px;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: currentColor;
  }
</style>
