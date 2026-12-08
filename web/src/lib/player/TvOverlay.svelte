<script lang="ts" module>
  import type { SearchTrack } from '../api'

  // TvSetup is what the party screen needs from its page: the queue to show
  // what comes next, the address its QR code sends guests to, and (for the
  // owner) a way to turn the public page on from the screen.
  export interface TvSetup {
    queue?: () => Promise<SearchTrack[]>
    link: () => Promise<string>
    share?: () => Promise<void>
  }

  const LOOPBACK = /^(localhost|127(?:\.\d+){3}|\[::1\])$|\.localhost$/

  // guestLink is the public page as guests in the room open it: from this
  // screen's address unless that only works on this machine, with the view
  // key when the page asks for a PIN, and order=1 to open the song search.
  export function guestLink(publicUrl: string | undefined, key: string | undefined): string {
    const base = !LOOPBACK.test(location.hostname) ? location.origin : publicUrl || location.origin
    return `${base}/nowplaying?order=1${key ? `#k=${encodeURIComponent(key)}` : ''}`
  }
</script>

<script lang="ts">
  import { ApiError } from '../api'
  import Icon from '../common/Icon.svelte'
  import QRCode from '../common/QRCode.svelte'
  import { artists, current, fmtTime } from '../player.svelte'
  import { toastError } from '../ui.svelte'

  let { setup }: { setup: TvSetup } = $props()

  const s = $derived(current())
  let next = $state<SearchTrack>()
  let link = $state('')
  let linkError = $state<'off' | 'other' | ''>('')
  let turningOn = $state(false)

  const local = $derived.by(() => {
    try {
      return LOOPBACK.test(new URL(link).hostname)
    } catch {
      return false
    }
  })
  const shortLink = $derived(link.replace(/^https?:\/\//, '').replace(/[?#].*$/, ''))

  async function loadLink() {
    try {
      link = await setup.link()
      linkError = ''
    } catch (e) {
      link = ''
      linkError = e instanceof ApiError && e.status === 404 ? 'off' : 'other'
    }
  }

  async function loadNext() {
    if (!setup.queue) return
    try {
      next = (await setup.queue())[0]
    } catch {
      next = undefined
    }
  }

  // The QR code's address changes only with the page's PIN; it is read
  // again now and then. What comes next is read on each new song and every
  // 20 s, since guests add to the queue from their phones.
  $effect(() => {
    loadLink()
    const t = setInterval(loadLink, 120_000)
    return () => clearInterval(t)
  })
  const trackKey = $derived(s ? `${s.key}|${s.track.id ?? s.track.title}` : '')
  $effect(() => {
    void trackKey
    loadNext()
    const t = setInterval(loadNext, 20_000)
    return () => clearInterval(t)
  })

  async function turnOn() {
    if (!setup.share) return
    turningOn = true
    try {
      await setup.share()
      await loadLink()
    } catch (e) {
      toastError(e, 'Не удалось включить публичную страницу')
    } finally {
      turningOn = false
    }
  }
</script>

<aside class="tv-bar" aria-label="Караоке-экран">
  <div class="now">
    {#if s}
      <div class="art">{#if s.art}<img src={s.art} alt="" />{:else}<Icon name="music" size={28} />{/if}</div>
      <div class="txt">
        <span class="kicker">Сейчас поём</span>
        <strong class="title">{s.track.title}</strong>
        {#if artists(s)}<span class="sub">{artists(s)}</span>{/if}
      </div>
    {/if}
  </div>

  {#if next}
    <div class="next" aria-live="polite">
      <div class="art small">{#if next.art}<img src={next.art} alt="" />{:else}<Icon name="music" size={20} />{/if}</div>
      <div class="txt">
        <span class="kicker">Далее{next.durationMs ? ` · ${fmtTime(next.durationMs)}` : ''}</span>
        <strong class="title">{next.title}</strong>
        <span class="sub">{next.artists.join(', ')}{#if next.hasLyrics}<span class="mic" title="Есть текст"> · 🎤</span>{/if}</span>
      </div>
    </div>
  {/if}

  <div class="qr-card">
    {#if link}
      <QRCode value={link} size={200} />
      <div class="qr-txt">
        <strong>Закажи песню</strong>
        <span>Наведи камеру телефона</span>
        <span class="addr">{shortLink}</span>
        {#if local}<span class="warn">Адрес локальный: гости его не откроют. Открой этот экран по публичному адресу или задай --public-url.</span>{/if}
      </div>
    {:else if linkError === 'off'}
      <div class="qr-txt">
        <strong>Заказ песен выключен</strong>
        <span>Включи публичную страницу, и здесь появится QR-код для гостей.</span>
        {#if setup.share}<button class="on" disabled={turningOn} onclick={turnOn}>Включить</button>{/if}
      </div>
    {:else if linkError}
      <div class="qr-txt"><strong>QR-код недоступен</strong><span>Не удалось узнать адрес для гостей.</span></div>
    {/if}
  </div>
</aside>

<style>
  .tv-bar {
    grid-column: 1 / -1;
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) auto;
    align-items: end;
    gap: 3vw;
    padding-top: 1.5vh;
    font-size: clamp(14px, 1.45vw, 30px);
    color: var(--on-media);
  }
  .now,
  .next {
    display: flex;
    align-items: center;
    gap: 1.1vw;
    min-width: 0;
  }
  .next {
    padding: 0.9vw 1.2vw;
    border-radius: var(--radius-l);
    background: color-mix(in oklab, var(--on-media) 10%, transparent);
    backdrop-filter: blur(8px);
    animation: rise var(--dur-5) var(--ease);
  }
  @keyframes rise {
    from {
      opacity: 0;
      transform: translateY(12px);
    }
  }
  .art {
    flex: none;
    width: 6.2vw;
    min-width: 56px;
    aspect-ratio: 1;
    display: grid;
    place-items: center;
    border-radius: var(--radius);
    overflow: hidden;
    background: color-mix(in oklab, var(--on-media) 10%, transparent);
    box-shadow: var(--shadow-pop);
  }
  .art.small {
    width: 4.4vw;
    min-width: 44px;
  }
  .art img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .txt {
    display: grid;
    min-width: 0;
    line-height: 1.2;
  }
  .kicker {
    font-size: 0.62em;
    font-weight: 700;
    letter-spacing: 0.1em;
    text-transform: uppercase;
    color: color-mix(in oklab, var(--on-media) 60%, transparent);
  }
  .title,
  .sub {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .title {
    font-size: 1.05em;
    font-weight: 750;
  }
  .sub {
    font-size: 0.82em;
    color: color-mix(in oklab, var(--on-media) 72%, transparent);
  }
  .qr-card {
    grid-column: 3;
    display: flex;
    align-items: center;
    gap: 1vw;
    padding: 0.8vw;
    border-radius: var(--radius-l);
    background: color-mix(in oklab, var(--media-bg) 55%, transparent);
    backdrop-filter: blur(8px);
  }
  .qr-card:empty {
    display: none;
  }
  .qr-card :global(.qr) {
    width: clamp(96px, 17vh, 240px);
    height: clamp(96px, 17vh, 240px);
    border: 0;
  }
  .qr-txt {
    display: grid;
    gap: 0.2em;
    max-width: 16em;
    font-size: 0.8em;
    color: color-mix(in oklab, var(--on-media) 75%, transparent);
  }
  .qr-txt strong {
    font-size: 1.25em;
    color: var(--on-media);
  }
  .addr {
    font-family: var(--mono);
    font-size: 0.85em;
    overflow-wrap: anywhere;
  }
  .warn {
    color: #fbbf24;
    font-size: 0.85em;
  }
  .on {
    justify-self: start;
    margin-top: 0.4em;
    padding: 0.4em 1em;
    border-radius: var(--radius-pill);
    background: var(--on-media);
    color: var(--media-bg);
    font-weight: 650;
  }
  @media (max-width: 760px) {
    .tv-bar {
      grid-template-columns: minmax(0, 1fr) auto;
      font-size: 14px;
    }
    .now {
      display: none;
    }
    .qr-card {
      grid-column: 2;
    }
  }
</style>
