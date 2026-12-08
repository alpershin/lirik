<script lang="ts">
  import { playerApi, type Lyrics } from '../lib/api'
  import LrcStudio, { type StudioSong } from '../lib/player/LrcStudio.svelte'
  import Icon, { type IconName } from '../lib/common/Icon.svelte'
  import PlayerStage from '../lib/player/PlayerStage.svelte'
  import QueueDrawer from '../lib/player/QueueDrawer.svelte'
  import SharePlayer from '../lib/player/SharePlayer.svelte'
  import WebPlayerButton from '../lib/player/WebPlayerButton.svelte'
  import { guestLink, type TvSetup } from '../lib/player/TvOverlay.svelte'
  import { artists, current, player } from '../lib/player.svelte'
  import { href, type Route } from '../lib/router.svelte'

  let { nav }: { nav: { route: Route; label: string; icon: IconName }[] } = $props()
  let menu = $state(false)

  const s = $derived(current())
  const editable = $derived(!!s && !['ad', 'talk', 'episode'].includes(s.track.kind ?? ''))
  let studio = $state<{ song: StudioSong; lyrics?: Lyrics }>()
  function openStudio() {
    if (!s) return
    studio = { song: { session: s.key, title: s.track.title, artist: artists(s), album: s.track.album, durationMs: s.track.durationMs }, lyrics: s.lyrics }
  }

  const tv: TvSetup = {
    queue: () => (player.queue ? playerApi.queue() : Promise.resolve([])),
    link: async () => {
      const r = await playerApi.invite()
      return guestLink(r.publicUrl, r.key)
    },
    share: async () => void (await playerApi.setShare({})),
  }
</script>

<PlayerStage flag={playerApi.flag} make={playerApi.makeExtras} {tv}>
  {#snippet actions()}
    <WebPlayerButton />
    {#if editable}
      <button class="ctl" aria-label="LRC Studio: текст и тайминги" title="LRC Studio: вставить текст и расставить тайминги" onclick={openStudio}><Icon name="edit" size={18} /></button>
    {/if}
    <QueueDrawer search={playerApi.search} queue={playerApi.queue} enqueue={playerApi.enqueue} />
    <SharePlayer />
    <div class="menu">
      <button class="ctl" aria-label="Menu" aria-expanded={menu} onclick={() => (menu = !menu)}><Icon name="menu" size={18} /></button>
      {#if menu}
        <div class="pop" role="menu">
          {#each nav.filter((n) => n.route !== 'now') as n (n.route)}
            <a role="menuitem" href={href(n.route)}><Icon name={n.icon} size={16} />{n.label}</a>
          {/each}
        </div>
      {/if}
    </div>
  {/snippet}
  {#snippet empty()}
    <p>Play something on a connected player and it shows here, with its lyrics.</p>
    <a href={href('sources')}>Connect a player</a>
  {/snippet}
</PlayerStage>

{#if studio}
  <LrcStudio song={studio.song} lyrics={studio.lyrics} onclose={() => (studio = undefined)} />
{/if}

<style>
  .menu {
    position: relative;
  }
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
  .pop {
    position: absolute;
    right: 0;
    top: 44px;
    min-width: 180px;
    padding: 6px;
    border-radius: var(--radius);
    background: var(--panel);
    box-shadow: var(--shadow-pop);
    z-index: var(--z-pop);
  }
  .pop a {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 8px 10px;
    border-radius: var(--radius-s);
    color: var(--ink);
    text-decoration: none;
  }
  .pop a:hover {
    background: var(--hover);
  }
</style>
