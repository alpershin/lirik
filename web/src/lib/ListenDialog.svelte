<script lang="ts" module>
  import type { Listening, ListenSong } from './api'

  // sameSong tells whether the job is this song's.
  export function sameSong(j: Listening | null | undefined, s: ListenSong): boolean {
    return !!j && j.title === s.title && (j.artist ?? '') === (s.artist ?? '')
  }

  export const running = (j: Listening | null | undefined) => !!j && !['done', 'failed', 'stopped'].includes(j.stage)

  export const stageNames: Record<string, string> = {
    starting: 'Запускаю Spotify',
    recording: 'Слушаю песню',
    separating: 'Отделяю голос от музыки',
    recognizing: 'Распознаю слова',
  }
</script>

<script lang="ts">
  import { untrack } from 'svelte'
  import { api } from './api'
  import Icon from './common/Icon.svelte'
  import Modal from './common/Modal.svelte'
  import { fmtTime } from './player.svelte'
  import { toastError } from './ui.svelte'

  // job is the server's, kept fresh by the page; onstarted asks it to look
  // again, onstudio opens the draft in LRC Studio.
  let {
    song,
    known = '',
    job,
    onstarted,
    onstudio,
    onclose,
  }: {
    song: ListenSong
    known?: string
    job?: Listening | null
    onstarted: () => void
    onstudio: (j: Listening) => void
    onclose: () => void
  } = $props()

  let text = $state(untrack(() => known))
  let busy = $state(false)
  // again shows the form over a finished job of this song.
  let again = $state(false)

  const mine = $derived(sameSong(job, song))
  const other = $derived(!mine && running(job))
  const view = $derived(other ? 'busy' : mine && (running(job) || !again) ? job!.stage : 'form')
  const order = ['starting', 'recording', 'separating', 'recognizing']
  const at = $derived(job ? order.indexOf(job.stage) : -1)

  async function start() {
    busy = true
    try {
      await api.listen({ ...song, text: text.trim() || undefined })
      again = false
      onstarted()
    } catch (e) {
      toastError(e, 'Не удалось начать')
    } finally {
      busy = false
    }
  }

  async function stop() {
    await api.stopListening().catch((e) => toastError(e, 'Не удалось остановить'))
    onstarted()
  }
</script>

<Modal label="Распознать текст: {song.title}" title="Распознать текст · {song.title}" icon="mic" width={560} {onclose}>
  <div class="listen">
    <p class="who muted">{[song.artist, song.durationMs ? fmtTime(song.durationMs) : ''].filter(Boolean).join(' · ')}</p>

    {#if view === 'busy'}
      <p>Сейчас распознаётся «{job!.title}»{job!.artist ? ` (${job!.artist})` : ''}. Spotify играет одну песню за раз: дождись конца или останови её.</p>
      <div class="bar"><span class="grow"></span><button class="btn" onclick={stop}>Остановить</button></div>
    {:else if view === 'form'}
      <p class="note">
        <Icon name="info" size={14} />
        <span>
          Spotify на этом Mac сыграет песню целиком без звука{song.durationMs ? ` (${fmtTime(song.durationMs)})` : ''}, Whisper запишет слова с таймингами. Если Spotify
          сейчас что-то играет, музыка остановится. В первый раз macOS спросит разрешение на запись звука и управление Spotify.
        </span>
      </p>
      <label class="lbl" for="listen-text">Текст песни, если он есть (необязательно): тогда Whisper только расставит тайминги, и слова будут точными.</label>
      <textarea id="listen-text" class="input area" spellcheck="false" placeholder="Вставь текст, или оставь пустым: Whisper запишет слова на слух" bind:value={text}></textarea>
      <div class="bar">
        <span class="grow"></span>
        <button class="btn" onclick={onclose}>Отмена</button>
        <button class="btn primary" disabled={busy} onclick={start}><Icon name="mic" size={14} />Начать</button>
      </div>
    {:else if running(job)}
      <ol class="steps">
        {#each order as st, i (st)}
          <li class:now={i === at} class:past={i < at}>
            <span class="dot">{#if i < at}<Icon name="check" size={12} />{/if}</span>
            <span class="name">{stageNames[st]}</span>
            {#if i === at && st === 'recording' && job!.durationMs}
              <span class="tnum muted">{fmtTime(job!.done * job!.durationMs)} / {fmtTime(job!.durationMs)}</span>
            {:else if i === at && st !== 'starting' && job!.done > 0}
              <span class="tnum muted">{Math.round(job!.done * 100)}%</span>
            {/if}
            {#if i === at}<span class="meter"><span style:width="{Math.round(job!.done * 100)}%"></span></span>{/if}
          </li>
        {/each}
      </ol>
      <p class="muted small">Можно закрыть это окно: распознавание продолжится, а черновик появится в списке.</p>
      <div class="bar"><span class="grow"></span><button class="btn" onclick={stop}>Остановить</button></div>
    {:else if job!.stage === 'done' && job!.result}
      {@const r = job!.result}
      <p class="ok">
        <Icon name="check" size={16} />
        <span>
          Готово: {r.lines} строк.
          {#if r.given}Тайминги расставлены по твоему тексту: на слух совпали {r.matched} из {r.lines}, остальные стоят между ними.{:else}Слова записаны на слух: проверь их и поправь, где Whisper ослышался.{/if}
        </span>
      </p>
      <div class="bar">
        <button class="btn" onclick={() => (again = true)}><Icon name="refresh" size={14} />Ещё раз</button>
        <span class="grow"></span>
        <button class="btn primary" onclick={() => onstudio(job!)}><Icon name="edit" size={14} />Открыть в LRC Studio</button>
      </div>
    {:else}
      <p class="bad">
        <Icon name="alert" size={16} />
        <span>{job!.stage === 'stopped' ? 'Остановлено.' : `Не получилось: ${job!.error ?? 'неизвестная ошибка'}`}</span>
      </p>
      <div class="bar"><span class="grow"></span><button class="btn primary" onclick={() => (again = true)}><Icon name="refresh" size={14} />Попробовать снова</button></div>
    {/if}
  </div>
</Modal>

<style>
  .listen {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 4px 16px 16px;
  }
  .who {
    margin: 0;
    font-size: var(--fs-s);
  }
  p {
    margin: 0;
  }
  .note,
  .ok,
  .bad {
    display: flex;
    gap: 8px;
    align-items: flex-start;
    padding: 10px 12px;
    border-radius: var(--radius);
    background: var(--sunk);
    font-size: var(--fs-s);
  }
  .note :global(svg),
  .ok :global(svg),
  .bad :global(svg) {
    flex: none;
    margin-top: 2px;
  }
  .ok {
    background: color-mix(in oklab, var(--accent) 12%, var(--panel));
  }
  .bad {
    background: color-mix(in oklab, var(--bad) 14%, var(--panel));
  }
  .lbl {
    font-size: var(--fs-s);
    color: var(--ink-2);
  }
  .area {
    min-height: 26dvh;
    resize: vertical;
    font-size: var(--fs-s);
    line-height: 1.5;
  }
  .bar {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
  }
  .grow {
    flex: 1;
  }
  .small {
    font-size: var(--fs-s);
  }
  .steps {
    list-style: none;
    margin: 4px 0;
    padding: 0;
    display: grid;
    gap: 10px;
  }
  .steps li {
    display: grid;
    grid-template-columns: 20px 1fr auto;
    align-items: center;
    gap: 4px 10px;
    color: var(--muted);
  }
  .steps li.now,
  .steps li.past {
    color: var(--ink);
  }
  .steps li.now .name {
    font-weight: 650;
  }
  .dot {
    width: 18px;
    height: 18px;
    display: grid;
    place-items: center;
    border-radius: 50%;
    border: 1.5px solid var(--line-strong);
  }
  .past .dot {
    background: var(--accent);
    border-color: var(--accent);
    color: var(--accent-ink);
  }
  .now .dot {
    border-color: var(--accent);
    box-shadow: 0 0 0 3px var(--accent-soft);
  }
  .meter {
    grid-column: 2 / -1;
    height: 4px;
    border-radius: 2px;
    background: var(--sunk);
    overflow: hidden;
  }
  .meter span {
    display: block;
    height: 100%;
    background: var(--accent);
    transition: width 0.6s var(--ease, ease);
  }
</style>
