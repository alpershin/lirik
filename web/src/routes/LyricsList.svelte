<script lang="ts">
  import { api, type ListEntry, type Listening, type ListenSong } from '../lib/api'
  import Icon from '../lib/common/Icon.svelte'
  import ListenDialog, { running, sameSong, stageNames } from '../lib/ListenDialog.svelte'
  import LrcStudio from '../lib/player/LrcStudio.svelte'
  import { fmtTime } from '../lib/player.svelte'
  import { tick } from 'svelte'
  import { href, router } from '../lib/router.svelte'
  import { toast, toastError } from '../lib/ui.svelte'

  let all = $state(false)
  let list = $state<ListEntry[]>([])
  let loading = $state(true)

  const problems: Record<string, string> = { missing: 'No lyrics', words: 'Wrong words', timing: 'Out of sync', other: 'Other' }

  // An entry named in the address is marked and scrolled to, and the
  // closed ones shown when it is one of them.
  const picked = $derived(Number(router.item) || 0)

  async function reload() {
    try {
      list = (await api.list(all)).flags
      if (picked && !all && !list.some((f) => f.id === picked)) all = true
    } catch (e) {
      toastError(e, "Couldn't load the list")
    } finally {
      loading = false
    }
  }

  $effect(() => {
    void all
    reload()
  })

  $effect(() => {
    if (!picked || !list.length) return
    tick().then(() => document.getElementById(`entry-${picked}`)?.scrollIntoView({ block: 'center', behavior: 'smooth' }))
  })

  async function resolve(f: ListEntry) {
    const why = prompt('How was it settled? (for example: no lyrics exist, instrumental)', 'nothing to fix')
    if (why === null) return
    await api.resolve(f.id, why).then(() => toast('Closed')).catch((e) => toastError(e, "Couldn't close it"))
    reload()
  }

  let retrying = $state<number>()

  async function retry(f: ListEntry) {
    retrying = f.id
    try {
      const r = await api.retryLyrics({ title: f.title, artist: f.artist, album: f.album, durationMs: f.durationMs })
      if (r.lyrics) {
        toast(`Найдено (${r.lyrics.source ?? 'lookup'}${r.lyrics.synced ? ', с таймингами' : ', без таймингов'})`)
        reload()
      } else {
        toast('Текст пока не найден')
      }
    } catch (e) {
      toastError(e, 'Не удалось переискать')
    } finally {
      retrying = undefined
    }
  }

  // Listening: lirik plays a song muted on its Mac and Whisper writes the
  // words down; the job is looked at every second while it runs.
  let canListen = $state(false)
  let job = $state<Listening | null>(null)
  let listenFor = $state<{ song: ListenSong; known: string }>()
  let studio = $state<Listening>()
  let dismissed = $state(0)

  async function loadListening() {
    try {
      const r = await api.listening()
      canListen = r.available
      job = r.job ?? null
    } catch {
      canListen = false
    }
  }

  $effect(() => {
    loadListening()
  })
  const active = $derived(running(job))
  $effect(() => {
    if (!active) return
    const t = setInterval(loadListening, 1000)
    return () => clearInterval(t)
  })

  const songOf = (f: ListEntry): ListenSong => ({ title: f.title, artist: f.artist, album: f.album, durationMs: f.durationMs, link: f.link })
  // The words shown when it was flagged are worth timing unless they were
  // the wrong ones (the list carries them only sometimes).
  const knownOf = (f: ListEntry) => (f.shown?.lines?.length && !f.shown.instrumental && f.problem !== 'words' ? f.shown.lines.map((l) => l.text).join('\n') : '')

  function openStudio(j: Listening) {
    listenFor = undefined
    studio = j
  }

  const when = (s: string) => new Date(s).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
</script>

<header>
  <h1>Lyrics list</h1>
  <label class="all"><input type="checkbox" bind:checked={all} /> Show closed</label>
</header>
<p class="muted lede">
  Songs to find or fix lyrics for: the ones you flag while they play, and every song that played a minute with none.
  Set lyrics for a song (<code>PUT /api/v1/lyrics</code>) and its entry closes by itself. Your own tools or agents can work through it over the API.
</p>

{#if job && job.id !== dismissed && (running(job) || job.stage === 'done')}
  <div class="listening" class:ready={job.stage === 'done'}>
    <Icon name="mic" size={16} />
    <span class="grow">
      {#if job.stage === 'done'}Черновик текста готов: «{job.title}»{:else}{stageNames[job.stage] ?? 'Распознаю'}: «{job.title}»{job.stage !== 'starting' ? ` · ${Math.round(job.done * 100)}%` : ''}{/if}
    </span>
    <button class="btn" onclick={() => (listenFor = { song: { title: job!.title, artist: job!.artist, album: job!.album, durationMs: job!.durationMs, link: job!.track }, known: '' })}>Открыть</button>
    {#if job.stage === 'done'}<button class="icon-btn" aria-label="Скрыть" onclick={() => (dismissed = job!.id)}><Icon name="x" size={14} /></button>{/if}
  </div>
{/if}

{#if !loading && !list.length}
  <div class="empty"><Icon name="check" size={28} /><p>{all ? 'Nothing was ever on the list.' : 'Nothing to fix.'}</p></div>
{/if}

<ul>
  {#each list as f (f.id)}
    <li id="entry-{f.id}" class:closed={f.resolvedAt} class:picked={f.id === picked}>
      <div class="main">
        <div class="song">
          {#if f.link}<a href={f.link} target="_blank" rel="noreferrer"><strong>{f.title}</strong></a>{:else}<strong>{f.title}</strong>{/if}
          <span class="muted">{f.artist}{f.durationMs ? ' · ' + fmtTime(f.durationMs) : ''}</span>
        </div>
        <span class="tag {f.problem}">{problems[f.problem] ?? f.problem}</span>
      </div>
      <p class="meta muted">
        {f.by === 'lirik' ? 'Played with none' : 'Flagged by ' + (f.by || 'you')} · <a class="when" href={href('lyrics', String(f.id))} title="Link to this entry">{when(f.at)}</a>{f.atMs != null ? ' · at ' + fmtTime(f.atMs) : ''}{f.player ? ' · ' + f.player : ''}
      </p>
      {#if f.note}<p class="note">{f.note}</p>{/if}
      {#if f.shown}<p class="meta muted">Showing then: {f.shown.source ?? f.shown.origin}{f.shown.record ? ' ' + f.shown.record : ''}</p>{/if}
      {#if f.resolvedAt}
        <p class="meta">Closed {when(f.resolvedAt)}{f.resolvedBy ? ' by ' + f.resolvedBy : ''}{f.resolution ? ': ' + f.resolution : ''}</p>
      {/if}
      <div class="acts">
        {#if !f.resolvedAt}
          <button class="btn" disabled={retrying === f.id} onclick={() => retry(f)}>
            <Icon name="refresh" size={14} />{retrying === f.id ? 'Ищу…' : 'Искать снова'}
          </button>
        {/if}
        {#if canListen}
          <button class="btn" onclick={() => (listenFor = { song: songOf(f), known: knownOf(f) })}>
            <Icon name="mic" size={14} />{sameSong(job, songOf(f)) && running(job) ? 'Распознаётся…' : sameSong(job, songOf(f)) && job?.stage === 'done' ? 'Черновик готов' : 'Распознать'}
          </button>
        {/if}
        {#if !f.resolvedAt}<button class="btn" onclick={() => resolve(f)}>Close</button>{/if}
      </div>
    </li>
  {/each}
</ul>

{#if listenFor}
  <ListenDialog song={listenFor.song} known={listenFor.known} {job} onstarted={loadListening} onstudio={openStudio} onclose={() => (listenFor = undefined)} />
{/if}

{#if studio?.result}
  <LrcStudio
    song={{ title: studio.title, artist: studio.artist, album: studio.album, durationMs: studio.durationMs }}
    draft={studio.result.lrc}
    source="Whisper"
    onclose={() => (studio = undefined)}
    onsaved={() => {
      dismissed = studio?.id ?? dismissed
      reload()
    }}
  />
{/if}

<style>
  .listening {
    display: flex;
    align-items: center;
    gap: 10px;
    margin: 0 0 14px;
    padding: 10px 14px;
    border-radius: var(--radius-l);
    border: 1px solid var(--line);
    background: var(--panel);
    font-size: var(--fs-s);
  }
  .listening.ready {
    border-color: var(--accent);
    box-shadow: 0 0 0 3px var(--accent-soft);
  }
  .grow {
    flex: 1;
    min-width: 0;
  }
  .icon-btn {
    display: grid;
    place-items: center;
    padding: 4px;
    border-radius: var(--radius-s);
    color: var(--muted);
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
  }
  h1 {
    margin: 0;
    font-size: var(--fs-h1);
    letter-spacing: -0.02em;
  }
  .all {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: var(--fs-s);
  }
  .lede {
    margin: 6px 0 22px;
    max-width: 66ch;
  }
  code {
    font-family: var(--mono);
    font-size: 0.92em;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  li {
    padding: 14px 16px;
    border: 1px solid var(--line);
    border-radius: var(--radius-l);
    background: var(--panel);
    display: flex;
    flex-direction: column;
    gap: 6px;
    align-items: flex-start;
  }
  li.closed {
    opacity: 0.65;
  }
  li.picked {
    opacity: 1;
    border-color: var(--accent);
    box-shadow: 0 0 0 3px var(--accent-soft);
  }
  .when {
    color: inherit;
    text-decoration: none;
  }
  .when:hover {
    text-decoration: underline;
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
  .song a {
    text-decoration: none;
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
  .tag.missing {
    background: color-mix(in oklab, var(--star) 22%, var(--panel));
  }
  .tag.words,
  .tag.timing {
    background: color-mix(in oklab, var(--bad) 16%, var(--panel));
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
</style>
