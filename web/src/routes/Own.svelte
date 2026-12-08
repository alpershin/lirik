<script lang="ts">
  import { api, type OwnSong } from '../lib/api'
  import Icon from '../lib/common/Icon.svelte'
  import Modal from '../lib/common/Modal.svelte'
  import LrcStudio from '../lib/player/LrcStudio.svelte'
  import { fmtTime } from '../lib/player.svelte'
  import { go, href, router } from '../lib/router.svelte'
  import { toast, toastError } from '../lib/ui.svelte'

  let songs = $state<OwnSong[]>([])
  let loading = $state(true)
  let find = $state('')
  const idOf = (s: OwnSong) => `${s.durationMs ?? 0}:${s.title}:${s.artist ?? ''}`
  const open = $derived(router.item ? songs.find((s) => idOf(s) === router.item) : undefined)

  async function reload() {
    try {
      songs = (await api.own()).songs
    } catch (e) {
      toastError(e, "Couldn't load your lyrics")
    } finally {
      loading = false
    }
  }
  reload()

  const fold = (s: string) => s.replace(/ı/g, 'i').normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()
  const shown = $derived.by(() => {
    const q = fold(find.trim())
    return q ? songs.filter((s) => fold(s.title + ' ' + (s.artist ?? '')).includes(q)) : songs
  })

  async function drop(s: OwnSong) {
    if (!confirm(`Drop the lyrics given for "${s.title}"? lirik goes back to the player's or a lookup's.`)) return
    try {
      await api.dropOwn(s)
      toast('Dropped')
      go('own')
      reload()
    } catch (e) {
      toastError(e, "Couldn't drop them")
    }
  }

  let editing = $state<OwnSong>()
  function edit(s: OwnSong) {
    editing = s
    go('own')
  }

  const when = (s?: string) => (s ? new Date(s).toLocaleString(undefined, { year: 'numeric', month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }) : '')
  const host = (u: string) => {
    try {
      return new URL(u).host
    } catch {
      return u
    }
  }
</script>

<header>
  <h1>Your lyrics</h1>
  <span class="muted tnum">{shown.length === songs.length ? songs.length : `${shown.length} of ${songs.length}`} songs</span>
</header>
<p class="muted lede">
  Lyrics given for a song (<code>PUT /api/v1/lyrics</code>), by hand or by your agents. They win over the player's and a lookup wherever the
  same recording plays. Добавить текст и расставить тайминги для песни, которая играет, — кнопка <Icon name="edit" size={13} /> LRC Studio на плеере.
</p>

<label class="find">
  <Icon name="search" size={16} />
  <input class="input" type="search" placeholder="Title or artist" bind:value={find} aria-label="Find a song" />
</label>

{#if !loading && !shown.length}
  <div class="empty"><Icon name="file" size={28} /><p>{songs.length ? 'No song matches.' : 'No lyrics given yet.'}</p></div>
{/if}

<ul>
  {#each shown as s (s.title + '\u001f' + s.artist + '\u001f' + s.durationMs)}
    <li>
      <a class="row" href={href('own', idOf(s))}>
        <div class="main">
          <div class="song">
            <strong>{s.title}</strong>
            <span class="muted">{[s.artist, s.durationMs ? fmtTime(s.durationMs) : ''].filter(Boolean).join(' · ')}</span>
          </div>
          <span class="tag" class:synced={s.lyrics.synced}>{s.lyrics.synced ? 'Synced' : 'Plain'}</span>
        </div>
        <p class="meta muted">
          {s.player ? 'On ' + s.player + ' · ' : ''}{s.lyrics.lines.length} lines{s.lyrics.source ? ' · ' + s.lyrics.source : ''}{s.lyrics.at ? ' · ' + when(s.lyrics.at) : ''}
        </p>
        {#if s.lyrics.note}<p class="note">{s.lyrics.note}</p>{/if}
      </a>
    </li>
  {/each}
</ul>

{#if open}
  {@const s = open}
  <Modal label="Lyrics of {s.title}" title={s.title} icon="file" width={560} onclose={() => go('own')}>
    <div class="detail">
      <dl>
        <dt>Artist</dt><dd>{s.artist || '-'}</dd>
        {#if s.album}<dt>Album</dt><dd>{s.album}</dd>{/if}
        <dt>Length</dt>
        <dd class="tnum">{s.durationMs ? fmtTime(s.durationMs) : '-'}{s.audioMs ? ` (song ${fmtTime(s.audioMs)})` : ''}</dd>
        <dt>Heard on</dt>
        <dd>
          {#if s.link}<a href={s.link} target="_blank" rel="noreferrer">{s.player || host(s.link)}</a>{:else}{s.player || 'Not known yet'}{/if}
        </dd>
        <dt>Lyrics</dt><dd>{s.lyrics.synced ? 'Synced' : 'Plain'}, {s.lyrics.lines.length} lines</dd>
        <dt>Source</dt>
        <dd>
          {s.lyrics.source || '-'}{#if s.lyrics.url}{' · '}<a href={s.lyrics.url} target="_blank" rel="noreferrer">{host(s.lyrics.url)}</a>{/if}
        </dd>
        <dt>Set</dt><dd>{when(s.lyrics.at) || '-'}</dd>
      </dl>
      {#if s.lyrics.note}<p class="note">{s.lyrics.note}</p>{/if}
      <ol class="lines">
        {#each s.lyrics.lines as l, i (i)}
          <li>
            {#if s.lyrics.synced}<span class="at tnum muted">{fmtTime(l.at)}</span>{/if}
            <span class:gap={!l.text}>{l.text || '♪'}</span>
          </li>
        {/each}
      </ol>
      <div class="actions">
        <button class="btn" onclick={() => edit(s)}><Icon name="edit" size={14} />Изменить в LRC Studio</button>
        <button class="btn danger" onclick={() => drop(s)}>Drop these lyrics</button>
      </div>
    </div>
  </Modal>
{/if}

{#if editing}
  <LrcStudio
    song={{ title: editing.title, artist: editing.artist, album: editing.album, durationMs: editing.durationMs }}
    lyrics={editing.lyrics}
    onclose={() => (editing = undefined)}
    onsaved={reload}
  />
{/if}

<style>
  header {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 12px;
  }
  h1 {
    margin: 0;
    font-size: var(--fs-h1);
    letter-spacing: -0.02em;
  }
  .lede {
    margin: 6px 0 18px;
    max-width: 66ch;
  }
  code {
    font-family: var(--mono);
    font-size: 0.92em;
  }
  .find {
    position: relative;
    display: block;
    margin-bottom: 16px;
    max-width: 420px;
    color: var(--muted);
  }
  .find :global(svg) {
    position: absolute;
    left: 10px;
    top: 10px;
  }
  .find input {
    padding-left: 34px;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .row {
    width: 100%;
    color: inherit;
    text-decoration: none;
    padding: 14px 16px;
    border: 1px solid var(--line);
    border-radius: var(--radius-l);
    background: var(--panel);
    display: flex;
    flex-direction: column;
    gap: 6px;
    align-items: flex-start;
    text-align: left;
    transition: background var(--dur-1);
  }
  .row:hover {
    background: var(--hover);
  }
  .main {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 12px;
    width: 100%;
  }
  .song {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .song span {
    font-size: var(--fs-s);
  }
  .tag {
    flex: none;
    padding: 2px 8px;
    border-radius: var(--radius-pill);
    font-size: var(--fs-xs);
    font-weight: 600;
    background: var(--sunk);
  }
  .tag.synced {
    background: var(--accent-soft);
  }
  .meta,
  .note {
    margin: 0;
    font-size: var(--fs-s);
  }
  .note {
    padding: 6px 10px;
    border-radius: var(--radius-s);
    background: var(--sunk);
    overflow-wrap: anywhere;
  }
  .empty {
    display: grid;
    place-items: center;
    gap: 6px;
    padding: 48px 16px;
    color: var(--muted);
    border: 1px dashed var(--line-strong);
    border-radius: var(--radius-l);
    text-align: center;
  }
  .detail {
    padding: 6px 16px 16px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  dl {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 4px 14px;
    margin: 0;
    font-size: var(--fs-s);
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .lines {
    list-style: none;
    margin: 0;
    padding: 10px 12px;
    border-radius: var(--radius-s);
    background: var(--sunk);
    max-height: 50dvh;
    overflow: auto;
    display: flex;
    flex-direction: column;
    gap: 3px;
  }
  .lines li {
    display: flex;
    gap: 12px;
  }
  .at {
    flex: none;
    width: 3.2em;
    text-align: right;
    font-size: var(--fs-s);
    padding-top: 1px;
  }
  .gap {
    color: var(--muted);
  }
  .actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
  }
  .actions .btn {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
</style>
