<script lang="ts">
  import { api, type ExtrasMade, type ExtrasSong } from '../lib/api'
  import Icon from '../lib/common/Icon.svelte'
  import Modal from '../lib/common/Modal.svelte'
  import { extras, setExtras, type Reading } from '../lib/extras.svelte'
  import { go, href, router } from '../lib/router.svelte'
  import { toast, toastError } from '../lib/ui.svelte'

  let songs = $state<ExtrasSong[]>([])
  let loading = $state(true)
  let find = $state('')
  let lang = $state('')
  let made = $state<ExtrasMade>()
  const open = $derived(router.item ? songs.find((s) => s.key === router.item) : undefined)

  async function reload() {
    try {
      songs = (await api.extrasSongs()).songs
    } catch (e) {
      toastError(e, "Couldn't load the translations")
    } finally {
      loading = false
    }
  }
  reload()

  const names = (() => {
    try {
      return new Intl.DisplayNames(undefined, { type: 'language' })
    } catch {
      return undefined
    }
  })()
  const name = (code?: string) => (code ? (names?.of(code) ?? code) : '')
  const langsOf = (s: ExtrasSong) => (s.song.languages?.length ? s.song.languages : s.song.language ? [s.song.language] : [])

  const langs = $derived([...new Set(songs.flatMap(langsOf))].sort((a, b) => name(a).localeCompare(name(b))))
  const fold = (s: string) => s.replace(/ı/g, 'i').normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()
  const shown = $derived.by(() => {
    const q = fold(find.trim())
    return songs.filter(
      (s) => (!lang || langsOf(s).includes(lang)) && (!q || fold([s.title, s.artist, s.song.title, s.song.about, ...(s.song.themes ?? [])].join(' ')).includes(q)),
    )
  })

  $effect(() => {
    const key = open?.key
    made = undefined
    if (!key) return
    let live = true
    api.extras(key).then((m) => live && (made = m)).catch((e) => toastError(e, "Couldn't load the song"))
    return () => (live = false)
  })

  // The song as sung, each distinct line once, in sung order; a section
  // starts where it changes.
  const lines = $derived.by(() => {
    if (!made) return []
    const order = made.order?.length ? made.order : Object.keys(made.lines)
    return order.map((text, i) => {
      const x = made!.lines[text] ?? {}
      const prev = i > 0 ? made!.lines[order[i - 1]]?.section : undefined
      return { text, ...x, head: x.section && x.section !== prev ? x.section : '' }
    })
  })

  const READINGS: { id: Reading; label: string }[] = [
    { id: 'off', label: 'Off' },
    { id: 'respell', label: 'Simple' },
    { id: 'ipa', label: 'IPA' },
  ]
  const readings = $derived(READINGS.filter((r) => r.id === 'off' || lines.some((l) => (r.id === 'ipa' ? l.ipa : l.respell))))

  async function remake(s: ExtrasSong) {
    if (!confirm(`Drop what lirik made for "${s.title}"? It is made again the next time a screen with translation on shows it.`)) return
    try {
      await api.dropExtras(s.key)
      toast('Dropped')
      go('translations')
      reload()
    } catch (e) {
      toastError(e, "Couldn't drop them")
    }
  }

  const when = (s?: string) => (s ? new Date(s).toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' }) : '')
</script>

<header>
  <h1>Translations</h1>
  <span class="muted tnum">{shown.length === songs.length ? songs.length : `${shown.length} of ${songs.length}`} songs</span>
</header>
<p class="muted lede">
  Songs lirik translated, with how to say each line and notes on what a translation loses. A song is made the first time a screen
  with translation, pronunciation or notes on shows it, and kept for good.
</p>

<div class="tools">
  <label class="find">
    <Icon name="search" size={16} />
    <input class="input" type="search" placeholder="Title, artist, theme" bind:value={find} aria-label="Find a song" />
  </label>
  {#if langs.length > 1}
    <div class="chips" role="radiogroup" aria-label="Language">
      <button role="radio" class="chip" aria-checked={!lang} onclick={() => (lang = '')}>All</button>
      {#each langs as l (l)}
        <button role="radio" class="chip" aria-checked={lang === l} onclick={() => (lang = lang === l ? '' : l)}>{name(l)}</button>
      {/each}
    </div>
  {/if}
</div>

{#if !loading && !shown.length}
  <div class="empty">
    <Icon name="translate" size={28} />
    <p>{songs.length ? 'No song matches.' : 'Nothing translated yet. Turn on translation from the translate button on the player.'}</p>
  </div>
{/if}

<ul>
  {#each shown as s (s.key)}
    <li>
      <a class="row" href={href('translations', s.key)}>
        <div class="main">
          <div class="song">
            <strong>{s.title}</strong>
            <span class="muted">{[s.artist, s.song.title && `“${s.song.title}”`].filter(Boolean).join(' · ')}</span>
          </div>
          <span class="tag">{langsOf(s).map(name).join(', ')}</span>
        </div>
        {#if s.song.about}<p class="about">{s.song.about}</p>{/if}
        <p class="meta muted">
          {[s.song.mood, ...(s.song.themes ?? [])].filter(Boolean).join(' · ').toLocaleLowerCase()}{s.song.mood || s.song.themes?.length ? ' · ' : ''}{s.lines} lines · {when(s.song.at)}
        </p>
      </a>
    </li>
  {/each}
</ul>

{#if open}
  {@const s = open}
  <Modal label="Translation of {s.title}" title={s.title} icon="translate" width={720} onclose={() => go('translations')}>
    <div class="detail">
      <p class="muted by">
        {[s.artist, langsOf(s).map(name).join(', '), s.song.mood?.toLocaleLowerCase()].filter(Boolean).join(' · ')}
      </p>
      {#if s.song.title}<p class="ttl">“{s.song.title}”</p>{/if}
      {#if s.song.about}<p>{s.song.about}</p>{/if}
      {#if s.song.background}<p class="muted">{s.song.background}</p>{/if}
      {#if s.song.original}
        <p class="muted">
          Of <strong>{s.song.original.title}</strong>{s.song.original.artist ? ` by ${s.song.original.artist}` : ''}{s.song.original.language
            ? ` (${name(s.song.original.language)})`
            : ''}{s.song.original.note ? `: ${s.song.original.note}` : ''}
        </p>
      {/if}
      {#if readings.length > 1}
      <div class="bar">
        <span>Pronunciation</span>
        <div class="chips" role="radiogroup" aria-label="Pronunciation">
          {#each readings as r (r.id)}
            <button role="radio" class="chip" aria-checked={extras.reading === r.id} onclick={() => setExtras('reading', r.id)}>{r.label}</button>
          {/each}
        </div>
      </div>
      {/if}
      {#if !made}
        <p class="muted">Loading…</p>
      {:else}
        <ol class="lines">
          {#each lines as l, i (i)}
            {#if l.head}<li class="head">{l.head}</li>{/if}
            <li>
              <span class="orig">{l.text}</span>
              {#if extras.reading === 'respell' && l.respell}<span class="say">{l.respell}</span>{/if}
              {#if extras.reading === 'ipa' && l.ipa}<span class="say ipa">/{l.ipa}/</span>{/if}
              {#if l.translation}<span class="tr">{l.translation}</span>{/if}
              {#if l.note}<span class="note">{l.note}</span>{/if}
            </li>
          {/each}
        </ol>
      {/if}
      <div class="actions">
        <span class="muted">{s.song.own ? 'Given by' : 'Made by'} {s.song.by}{s.song.at ? ', ' + when(s.song.at) : ''}</span>
        <button class="btn" onclick={() => remake(s)}>Make again</button>
      </div>
    </div>
  </Modal>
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
  .tools {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px 16px;
    margin-bottom: 16px;
  }
  .find {
    position: relative;
    display: block;
    flex: 1 1 260px;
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
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .chip {
    padding: 4px 12px;
    border-radius: var(--radius-pill);
    background: var(--sunk);
    font-size: var(--fs-xs);
    font-weight: 600;
  }
  .chip[aria-checked='true'] {
    background: var(--accent-soft);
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
    background: var(--accent-soft);
  }
  .about {
    margin: 0;
    font-size: var(--fs-s);
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .meta {
    margin: 0;
    font-size: var(--fs-xs);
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
    gap: 10px;
  }
  .detail > p {
    margin: 0;
    line-height: 1.45;
  }
  .by {
    font-size: var(--fs-s);
  }
  .ttl {
    font-weight: 650;
  }
  .bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding-top: 10px;
    border-top: 1px solid var(--line);
    font-size: var(--fs-s);
    font-weight: 600;
  }
  .lines {
    list-style: none;
    margin: 0;
    padding: 4px 2px;
    max-height: 56dvh;
    overflow: auto;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .lines li {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .lines .head {
    margin-top: 6px;
    font-size: var(--fs-xs);
    font-weight: 700;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: var(--muted);
  }
  .orig {
    font-weight: 650;
    font-size: var(--fs-l);
  }
  .say {
    font-size: var(--fs-s);
    color: var(--muted);
  }
  .ipa {
    font-family: var(--mono);
  }
  .tr {
    font-style: italic;
  }
  .note {
    margin-top: 2px;
    padding: 4px 8px;
    border-radius: var(--radius-s);
    background: var(--sunk);
    font-size: var(--fs-s);
  }
  .actions {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    font-size: var(--fs-s);
  }
</style>
