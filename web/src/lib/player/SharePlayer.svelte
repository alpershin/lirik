<script lang="ts">
  import { NOW_PLAYING, playerApi, type PlayerShare } from '../api'
  import { toast, toastError } from '../ui.svelte'
  import QRCode from '../common/QRCode.svelte'
  import Icon from '../common/Icon.svelte'
  import Modal from '../common/Modal.svelte'

  let open = $state(false)
  let share = $state<PlayerShare>()
  let pin = $state('')
  let ctlPin = $state('')
  let scrPin = $state('')
  let busy = $state(false)

  const link = $derived(share ? location.origin + NOW_PLAYING : '')

  async function show() {
    open = true
    share = await playerApi.share().catch((e) => (toastError(e, "Couldn't read the page's settings"), undefined))
  }

  async function run(f: () => Promise<unknown>, done: string) {
    busy = true
    try {
      await f()
      share = await playerApi.share()
      pin = ctlPin = scrPin = ''
      toast(done)
    } catch (e) {
      toastError(e, "Couldn't change the page")
    } finally {
      busy = false
    }
  }
</script>

<button class="ctl" aria-label="Public page" title="Public page" onclick={show}><Icon name="share" size={18} /></button>

{#if open}
  <Modal label="Public page" title="Public page" icon="share" width={440} onclose={() => (open = false)}>
    {#if share}
      <div class="body">
        <p class="intro">While it is on, anyone at this address sees the song playing now, its cover and lyrics, live. Nothing paused, no device, no playlist, no controls, unless it holds the controls' PIN.</p>
        <QRCode value={link} size={200} />
        <div class="row">
          <input class="field" readonly value={link} aria-label="Address" onfocus={(e) => e.currentTarget.select()} />
          <button class="btn" onclick={() => navigator.clipboard?.writeText(link).then(() => toast('Address copied'))}><Icon name="copy" size={14} />Copy</button>
          <a class="btn" href={link} target="_blank" rel="noopener noreferrer"><Icon name="ext" size={14} />Open</a>
        </div>
        {#if share.on}
          <form class="pin" aria-label="Page PIN" onsubmit={(e) => (e.preventDefault(), run(() => playerApi.setShare({ passcode: pin }), 'PIN set'))}>
            <label for="ps-pin">{share.passcode ? 'Asks for a PIN. Set another:' : 'PIN (optional)'}</label>
            <div class="row">
              <input id="ps-pin" class="field" type="password" inputmode="numeric" autocomplete="new-password" minlength="4" maxlength="12" placeholder="4 to 12 characters" bind:value={pin} />
              <button class="btn" disabled={busy || pin.length < 4}>Set</button>
              {#if share.passcode}<button type="button" class="btn" disabled={busy} onclick={() => run(() => playerApi.setShare({ passcode: '' }), 'No PIN now')}>Remove</button>{/if}
            </div>
          </form>
          <form class="pin" aria-label="Controls PIN" onsubmit={(e) => (e.preventDefault(), run(() => playerApi.setShare({ controlPasscode: ctlPin }), 'Controls PIN set'))}>
            <label for="ps-ctl">{share.controls ? 'Controls open with their PIN. Set another:' : 'Controls PIN (optional): play, pause, skip, seek and volume for whoever enters it, remembered by their browser'}</label>
            <div class="row">
              <input id="ps-ctl" class="field" type="password" inputmode="numeric" autocomplete="new-password" minlength="4" maxlength="12" placeholder="4 to 12 characters" bind:value={ctlPin} />
              <button class="btn" disabled={busy || ctlPin.length < 4}>Set</button>
              {#if share.controls}<button type="button" class="btn" disabled={busy} onclick={() => run(() => playerApi.setShare({ controlPasscode: '' }), 'No controls now')}>Remove</button>{/if}
            </div>
          </form>
          <form class="pin" aria-label="Screen PIN" onsubmit={(e) => (e.preventDefault(), run(() => playerApi.setShare({ screenPasscode: scrPin }), 'PIN экрана задан'))}>
            <label for="ps-scr">{share.screen ? 'Экран открывается своим PIN. Задать другой:' : 'PIN экрана (опционально): для ТВ на вечеринке — управление и звук Spotify прямо на этой странице. Введи его на ТВ (кнопка с ключом) и не давай гостям.'}</label>
            <div class="row">
              <input id="ps-scr" class="field" type="password" inputmode="numeric" autocomplete="new-password" minlength="4" maxlength="12" placeholder="4 to 12 characters" bind:value={scrPin} />
              <button class="btn" disabled={busy || scrPin.length < 4}>Set</button>
              {#if share.screen}<button type="button" class="btn" disabled={busy} onclick={() => run(() => playerApi.setShare({ screenPasscode: '' }), 'Экрана больше нет')}>Remove</button>{/if}
            </div>
          </form>
          <button class="btn danger end" disabled={busy} onclick={() => run(() => playerApi.stopShare(), 'The page is off')}><Icon name="x" size={14} />Turn off</button>
        {:else}
          <button class="btn primary" disabled={busy} onclick={() => run(() => playerApi.setShare({}), 'The page is on')}><Icon name="broadcast" size={14} />Turn on</button>
        {/if}
      </div>
    {/if}
  </Modal>
{/if}

<style>
  .body {
    display: grid;
    justify-items: center;
    gap: 14px;
  }
  .intro {
    margin: 0;
    color: var(--ink-2);
    font-size: var(--fs-s);
  }
  .row {
    display: flex;
    gap: 6px;
    width: 100%;
  }
  .row .field {
    flex: 1;
    min-width: 0;
  }
  .pin {
    display: grid;
    gap: 6px;
    width: 100%;
    font-size: var(--fs-s);
    color: var(--ink-2);
  }
  .end {
    justify-self: end;
  }
  .btn {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    text-decoration: none;
  }
</style>
