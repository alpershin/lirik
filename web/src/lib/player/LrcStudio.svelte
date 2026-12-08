<script lang="ts" module>
  // StudioSong is the song whose lyrics LRC Studio edits; session, when it
  // is the one playing, so saving pins them to exactly that recording.
  export interface StudioSong {
    title: string
    artist?: string
    album?: string
    durationMs?: number
    session?: string
  }
</script>

<script lang="ts">
  import { onDestroy, tick, untrack } from 'svelte'
  import { api, type Lyrics } from '../api'
  import Icon from '../common/Icon.svelte'
  import Modal from '../common/Modal.svelte'
  import { load, save } from '../local'
  import { readText, stamp, textOf, writeLRC, type StudioLine } from '../lrc'
  import { artists, canDo, control, fmtTime, lineAt, lyricsDelay, player, positionOf, sungAt, ticking, togglePlay } from '../player.svelte'
  import { toast, toastError } from '../ui.svelte'

  // draft is text to start from in place of the lyrics (LRC from listening
  // to the song); source is what the saved lyrics say they came from.
  let {
    song,
    lyrics,
    draft,
    source = 'LRC Studio',
    onclose,
    onsaved,
  }: { song: StudioSong; lyrics?: Lyrics; draft?: string; source?: string; onclose: () => void; onsaved?: () => void } = $props()

  const fold = (x: string) => x.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase().trim()

  // live is the session playing this song, if one does: syncing taps along
  // with it.
  const live = $derived(
    player.sessions.find((x) => (song.session ? x.key === song.session : true) && fold(x.track.title) === fold(song.title) && (!song.artist || fold(artists(x)).includes(fold(song.artist.split(',')[0])))),
  )

  let step = $state<'text' | 'sync'>('text')
  // The lyrics as they were when the studio opened; later updates from
  // the player do not overwrite what is being edited.
  const initial = untrack(() => draft ?? textOf(lyrics))
  let text = $state(initial)
  let lines = $state<StudioLine[]>([])
  let cursor = $state(0)
  let pos = $state(0)
  let busy = $state(false)
  let dirty = $state(false)
  // reaction is how late a tap lands after the line is heard, taken off
  // every tag; people are quite steady at it, so one setting does.
  let reaction = $state(load('studio.reaction', 150))
  let list = $state<HTMLElement>()

  const tagged = $derived(lines.filter((l) => l.at !== undefined).length)
  const playing = $derived.by(() => {
    const timed = lines.map((l, i) => ({ at: l.at ?? Infinity, i })).filter((x) => x.at !== Infinity)
    const k = lineAt(timed, pos)
    return k >= 0 ? timed[k].i : -1
  })

  const stop = ticking((now) => {
    if (live && step === 'sync') pos = sungAt(live, now)
  })
  onDestroy(stop)

  function toSync() {
    lines = readText(text)
    if (!lines.length) return toastError(new Error('Вставь текст песни'), 'Нечего синхронизировать')
    const first = lines.findIndex((l) => l.at === undefined)
    cursor = first < 0 ? 0 : first
    step = 'sync'
    scrollTo(cursor)
  }

  function toText() {
    // Back to the text with what was tagged so far, as LRC where a line has
    // a time, so nothing tapped is lost.
    text = lines.map((l) => (l.at !== undefined ? stamp(l.at) : '') + l.text).join('\n')
    step = 'text'
  }

  async function scrollTo(i: number) {
    await tick()
    list?.querySelector<HTMLElement>(`[data-i="${i}"]`)?.scrollIntoView({ block: 'center', behavior: 'smooth' })
  }

  function tag() {
    if (!live || cursor >= lines.length) return
    const at = Math.max(0, Math.round(sungAt(live) - reaction))
    lines[cursor].at = at
    // A line tagged again earlier than those after it makes their times
    // wrong; they are cleared to be tapped again.
    for (let j = cursor + 1; j < lines.length; j++) if ((lines[j].at ?? Infinity) < at) lines[j].at = undefined
    cursor++
    dirty = true
    scrollTo(cursor)
  }

  function undo() {
    if (cursor === 0) return
    cursor--
    lines[cursor].at = undefined
    dirty = true
    scrollTo(cursor)
  }

  function moveCursor(d: number) {
    cursor = Math.max(0, Math.min(lines.length, cursor + d))
    scrollTo(cursor)
  }

  function shiftAll(ms: number) {
    for (const l of lines) if (l.at !== undefined) l.at = Math.max(0, l.at + ms)
    dirty = true
  }

  function seek(ms: number) {
    if (live && canDo(live, 'seek')) control(live, { op: 'seek', positionMs: Math.max(0, Math.round(ms)) })
  }

  // listen plays from just before a tagged line; its time is the lyrics',
  // so the player is that plus the screen's delay.
  const listen = (at: number) => seek(at - 1500 + lyricsDelay.ms)

  function fromStart() {
    cursor = 0
    seek(0)
    scrollTo(0)
  }

  // Keys while syncing: caught before the player's own (space would pause
  // it), and only those the studio uses, so Escape still closes.
  $effect(() => {
    if (step !== 'sync') return
    const onkey = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey || (e.target instanceof Element && e.target.closest('input, textarea'))) return
      const act: Record<string, () => void> = { ' ': tag, Enter: tag, Backspace: undo, ArrowUp: () => moveCursor(-1), ArrowDown: () => moveCursor(1) }
      const f = act[e.key]
      if (!f) return
      e.preventDefault()
      e.stopImmediatePropagation()
      if (!e.repeat) f()
    }
    window.addEventListener('keydown', onkey, true)
    return () => window.removeEventListener('keydown', onkey, true)
  })

  function setReaction(v: number) {
    reaction = Math.max(0, Math.min(600, v))
    save('studio.reaction', reaction === 150 ? undefined : reaction)
  }

  async function store(body: string, synced: boolean) {
    busy = true
    try {
      const same = live && (!song.session || live.key === song.session)
      await api.setLyrics({
        session: same ? live.key : undefined,
        title: same ? live.track.title : song.title,
        artist: song.artist,
        album: song.album,
        durationMs: song.durationMs,
        text: body,
        source,
      })
      dirty = false
      toast(synced ? 'Синхронизированный текст сохранён' : 'Текст сохранён')
      onsaved?.()
      onclose()
    } catch (e) {
      toastError(e, 'Не удалось сохранить текст')
    } finally {
      busy = false
    }
  }

  const saveText = () => store(text, /^\s*\[\d{1,3}:\d/m.test(text))
  const saveSynced = () => store(writeLRC(lines), true)

  function close() {
    if ((dirty || (step === 'text' && text !== initial)) && !confirm('Закрыть без сохранения? Тайминги и правки пропадут.')) return
    onclose()
  }
</script>

<Modal label="LRC Studio: {song.title}" title="LRC Studio · {song.title}" icon="edit" width={680} onclose={close}>
  <div class="studio">
    <p class="who muted">{[song.artist, song.durationMs ? fmtTime(song.durationMs) : ''].filter(Boolean).join(' · ')}</p>

    {#if step === 'text'}
      <label class="lbl" for="lrc-text">Текст песни: по строке на строку. Тайминги [мм:сс.xx] в начале строк сохранятся, их можно поправить при синхронизации.</label>
      <!-- svelte-ignore a11y_autofocus -->
      <textarea id="lrc-text" class="input area" spellcheck="false" autofocus placeholder="Вставь сюда текст песни…" bind:value={text}></textarea>
      <div class="bar">
        {#if !live}
          <p class="hint muted"><Icon name="info" size={14} /> Чтобы расставить тайминги, включи эту песню. Пока можно сохранить текст без них.</p>
        {/if}
        <span class="grow"></span>
        <button class="btn" disabled={busy || !text.trim()} onclick={saveText}>Сохранить как есть</button>
        <button class="btn primary" disabled={busy || !text.trim() || !live} onclick={toSync}>Синхронизировать<Icon name="navigate" size={14} /></button>
      </div>
    {:else}
      <div class="deck">
        <div class="clock tnum">
          <span class="now">{fmtTime(pos)}<small>.{String(Math.floor(Math.max(0, pos) / 100) % 10)}</small></span>
          <span class="muted">{tagged} из {lines.length} строк</span>
        </div>
        <div class="tools">
          {#if live}
            <button class="btn icon" disabled={!canDo(live, 'seek')} title="Назад на 5 с" aria-label="Назад на 5 с" onclick={() => seek(positionOf(live) - 5000)}><Icon name="undo" size={16} /></button>
            <button class="btn icon" disabled={!canDo(live, live.playing ? 'pause' : 'play')} aria-label={live.playing ? 'Пауза' : 'Играть'} onclick={() => togglePlay(live)}><Icon name={live.playing ? 'pause' : 'play'} size={16} fill stroke={0} /></button>
            <button class="btn" disabled={!canDo(live, 'seek')} onclick={fromStart}>С начала</button>
          {/if}
          <span class="grow"></span>
          <span class="muted small">Все строки</span>
          <button class="btn icon" aria-label="Все строки раньше на 0.1 с" disabled={!tagged} onclick={() => shiftAll(-100)}><Icon name="minus" size={14} /></button>
          <button class="btn icon" aria-label="Все строки позже на 0.1 с" disabled={!tagged} onclick={() => shiftAll(100)}><Icon name="plus" size={14} /></button>
        </div>
      </div>

      {#if !live}
        <p class="warn"><Icon name="alert" size={14} /> Песня больше не играет. Включи её снова, чтобы продолжить.</p>
      {/if}

      <ol class="lines" bind:this={list} aria-label="Строки">
        {#each lines as l, i (i)}
          <li data-i={i} class:cursor={i === cursor} class:playing={i === playing} class:done={l.at !== undefined}>
            <button class="at tnum" title={l.at !== undefined ? 'Перейти к строке' : ''} disabled={l.at === undefined} onclick={() => l.at !== undefined && listen(l.at)}>
              {l.at !== undefined ? stamp(l.at).slice(1, -1) : '—'}
            </button>
            <button class="txt" onclick={() => (cursor = i)}>{l.text || '♪'}</button>
          </li>
        {/each}
        <li data-i={lines.length} class="end" class:cursor={cursor === lines.length}>Конец: все строки отмечены</li>
      </ol>

      <button class="tap" disabled={!live || cursor >= lines.length} onclick={tag}>
        <span>Отметить строку</span>
        <kbd>Пробел</kbd>
      </button>
      <p class="keys muted">
        <kbd>Пробел</kbd>/<kbd>Enter</kbd> — строка началась · <kbd>⌫</kbd> — отменить последнюю · <kbd>↑</kbd><kbd>↓</kbd> — выбрать строку. Клик по времени — прослушать строку.
      </p>

      <div class="bar">
        <label class="react muted small">
          Поправка на реакцию
          <input class="input num tnum" type="number" min="0" max="600" step="10" value={reaction} onchange={(e) => setReaction(Number(e.currentTarget.value))} />
          мс
        </label>
        <span class="grow"></span>
        <button class="btn" onclick={toText}><Icon name="back" size={14} />К тексту</button>
        <button class="btn primary" disabled={busy || tagged < lines.length} title={tagged < lines.length ? `Осталось отметить строк: ${lines.length - tagged}` : ''} onclick={saveSynced}>
          <Icon name="check" size={14} />Сохранить LRC
        </button>
      </div>
    {/if}
  </div>
</Modal>

<style>
  .studio {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 4px 16px 16px;
  }
  .who {
    margin: -6px 0 0;
    font-size: var(--fs-s);
  }
  .lbl {
    font-size: var(--fs-s);
    color: var(--ink-2);
  }
  .area {
    min-height: 44dvh;
    resize: vertical;
    font-family: var(--mono);
    font-size: var(--fs-s);
    line-height: 1.55;
    white-space: pre;
  }
  .bar,
  .tools {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
  }
  .grow {
    flex: 1;
  }
  .hint,
  .warn {
    display: flex;
    align-items: center;
    gap: 6px;
    margin: 0;
    font-size: var(--fs-s);
  }
  .warn {
    color: var(--bad);
  }
  .btn {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .btn.icon {
    padding-inline: 10px;
  }
  .small {
    font-size: var(--fs-xs);
  }
  .deck {
    display: grid;
    gap: 10px;
    padding: 12px;
    border-radius: var(--radius);
    background: var(--sunk);
  }
  .clock {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
  }
  .now {
    font-size: var(--fs-2xl);
    font-weight: 750;
  }
  .now small {
    font-size: 0.6em;
    opacity: 0.6;
  }
  .lines {
    list-style: none;
    margin: 0;
    padding: 6px;
    max-height: 38dvh;
    overflow: auto;
    border: 1px solid var(--line);
    border-radius: var(--radius);
  }
  .lines li {
    display: flex;
    align-items: baseline;
    gap: 10px;
    padding: 4px 8px;
    border-radius: var(--radius-s);
    scroll-margin: 40px;
  }
  .lines li.done .txt {
    color: var(--ink);
  }
  .lines li.playing {
    background: var(--accent-soft);
  }
  .lines li.cursor {
    outline: 2px solid var(--accent, var(--ink));
    outline-offset: -2px;
  }
  .at {
    flex: none;
    width: 5.2em;
    text-align: right;
    font-size: var(--fs-s);
    color: var(--muted);
  }
  .at:not(:disabled):hover {
    color: var(--ink);
    text-decoration: underline;
  }
  .txt {
    flex: 1;
    min-width: 0;
    text-align: left;
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .end {
    justify-content: center;
    font-size: var(--fs-xs);
    color: var(--muted);
  }
  .tap {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 12px;
    padding: 18px;
    border-radius: var(--radius-l);
    font-size: var(--fs-l);
    font-weight: 700;
    color: var(--on-accent, #fff);
    background: var(--accent, #6d3fc9);
    transition: transform var(--dur-2) var(--ease);
  }
  .tap:active:not(:disabled) {
    transform: scale(0.98);
  }
  .tap:disabled {
    opacity: 0.45;
  }
  .tap kbd {
    background: rgb(255 255 255 / 0.2);
    color: inherit;
  }
  .keys {
    margin: 0;
    font-size: var(--fs-xs);
  }
  kbd {
    font-family: var(--mono);
    font-size: 0.9em;
    padding: 1px 5px;
    border-radius: 4px;
    background: var(--sunk);
  }
  .react {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .num {
    width: 5.5em;
    padding-block: 4px;
  }
</style>
