<script lang="ts">
  import { api, type Play, type Top } from '../lib/api'
  import Icon from '../lib/common/Icon.svelte'
  import { toastError } from '../lib/ui.svelte'

  type Span = 'day' | 'week' | 'month' | 'year'
  const spans: { id: Span; label: string; days: number }[] = [
    { id: 'day', label: 'Today', days: 1 },
    { id: 'week', label: '7 days', days: 7 },
    { id: 'month', label: '30 days', days: 30 },
    { id: 'year', label: 'Year', days: 365 },
  ]
  let span = $state<Span>('week')
  let plays = $state<Play[]>([])
  let top = $state<{ songs: Top[]; artists: Top[] }>({ songs: [], artists: [] })
  let loading = $state(true)

  const since = (s: Span) => {
    const d = new Date()
    if (s === 'day') d.setHours(0, 0, 0, 0)
    else d.setDate(d.getDate() - spans.find((x) => x.id === s)!.days)
    return d.toISOString()
  }

  $effect(() => {
    const from = since(span)
    loading = true
    Promise.all([api.history(from), api.top(from)])
      .then(([h, t]) => {
        plays = merged(h.plays)
        top = t
      })
      .catch((e) => toastError(e, "Couldn't load the history"))
      .finally(() => (loading = false))
  })

  // merged drops a play that only repeats another source's report of the
  // same song at the same time (Spotify and the phone both saying so).
  function merged(ps: Play[]): Play[] {
    const out: Play[] = []
    const key = (p: Play) => (p.title + '\u001f' + (p.artists[0] ?? '')).toLowerCase()
    for (const p of ps) {
      const start = Date.parse(p.startedAt)
      const twin = out.find((o) => key(o) === key(p) && o.sourceId !== p.sourceId && Math.abs(Date.parse(o.startedAt) - start) < 60_000)
      if (twin) twin.listenedMs = Math.max(twin.listenedMs, p.listenedMs)
      else out.push({ ...p })
    }
    return out.filter((p) => p.listenedMs >= 10_000 || !p.endedAt)
  }

  const total = $derived(plays.reduce((n, p) => n + p.listenedMs, 0))
  const days = $derived.by(() => {
    const m = new Map<string, Play[]>()
    for (const p of [...plays].reverse()) {
      const d = new Date(p.startedAt).toLocaleDateString(undefined, { weekday: 'long', month: 'long', day: 'numeric' })
      m.set(d, [...(m.get(d) ?? []), p])
    }
    return [...m]
  })

  const hours = (ms: number) => {
    const m = Math.round(ms / 60000)
    return m < 60 ? `${m} min` : `${Math.floor(m / 60)} h ${m % 60} min`
  }
  const time = (s: string) => new Date(s).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
</script>

<header>
  <h1>History</h1>
  <div class="spans" role="tablist">
    {#each spans as s (s.id)}
      <button role="tab" aria-selected={span === s.id} class:on={span === s.id} onclick={() => (span = s.id)}>{s.label}</button>
    {/each}
  </div>
</header>

<div class="stats">
  <div><strong class="tnum">{hours(total)}</strong><span class="muted">listened</span></div>
  <div><strong class="tnum">{plays.length}</strong><span class="muted">plays</span></div>
  <div><strong class="tnum">{new Set(plays.map((p) => p.artists[0])).size}</strong><span class="muted">artists</span></div>
</div>

{#if !loading && !plays.length}
  <div class="empty"><Icon name="clock" size={28} /><p>Nothing played in this time yet. Every song lirik hears is kept here for good.</p></div>
{:else}
  <div class="tops">
    <section>
      <h2>Top songs</h2>
      <ol>
        {#each top.songs.slice(0, 10) as t, i (i)}
          <li>
            <span class="rank tnum">{i + 1}</span>
            {#if t.art}<img src={t.art} alt="" loading="lazy" />{:else}<span class="noart"><Icon name="music" size={14} /></span>{/if}
            <span class="what"><strong>{t.title}</strong><span class="muted">{t.artists?.join(', ')}</span></span>
            <span class="muted tnum">{t.plays}x</span>
          </li>
        {/each}
      </ol>
    </section>
    <section>
      <h2>Top artists</h2>
      <ol>
        {#each top.artists.slice(0, 10) as t, i (i)}
          <li>
            <span class="rank tnum">{i + 1}</span>
            <span class="what"><strong>{t.artist}</strong><span class="muted">{hours(t.listenedMs)}</span></span>
            <span class="muted tnum">{t.plays}x</span>
          </li>
        {/each}
      </ol>
    </section>
  </div>

  <h2>Every play</h2>
  {#each days as [day, ps] (day)}
    <h3>{day}</h3>
    <ul class="plays">
      {#each ps as p (p.id)}
        <li>
          <span class="when muted tnum">{time(p.startedAt)}</span>
          {#if p.art}<img src={p.art} alt="" loading="lazy" />{:else}<span class="noart"><Icon name="music" size={14} /></span>{/if}
          <span class="what">
            {#if p.link}<a href={p.link} target="_blank" rel="noreferrer"><strong>{p.title}</strong></a>{:else}<strong>{p.title}</strong>{/if}
            <span class="muted">{p.artists.join(', ')}</span>
          </span>
          <span class="where muted">{p.device || p.player}</span>
        </li>
      {/each}
    </ul>
  {/each}
{/if}

<style>
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 12px;
  }
  h1 {
    margin: 0;
    font-size: var(--fs-h1);
    letter-spacing: -0.02em;
  }
  h2 {
    font-size: var(--fs-l);
    margin: 28px 0 10px;
  }
  h3 {
    font-size: var(--fs-s);
    color: var(--muted);
    font-weight: 600;
    margin: 18px 0 6px;
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  .spans {
    display: flex;
    gap: 2px;
    padding: 3px;
    border-radius: var(--radius);
    background: var(--sunk);
  }
  .spans button {
    padding: 5px 12px;
    border-radius: var(--radius-s);
    font-size: var(--fs-s);
    font-weight: 500;
    color: var(--ink-2);
  }
  .spans button.on {
    background: var(--panel);
    color: var(--ink);
    box-shadow: var(--shadow-1);
  }
  .stats {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 10px;
    margin-top: 20px;
  }
  .stats div {
    display: flex;
    flex-direction: column;
    padding: 14px 16px;
    border-radius: var(--radius-l);
    background: var(--panel);
    border: 1px solid var(--line);
  }
  .stats strong {
    font-size: var(--fs-xl);
    letter-spacing: -0.02em;
  }
  .tops {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 24px;
  }
  @media (max-width: 720px) {
    .tops {
      grid-template-columns: 1fr;
    }
  }
  ol,
  .plays {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  li {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 6px 0;
    border-bottom: 1px solid var(--line);
  }
  .rank {
    width: 20px;
    color: var(--muted);
    text-align: right;
  }
  img,
  .noart {
    width: 36px;
    height: 36px;
    border-radius: var(--radius-xs);
    object-fit: cover;
    flex: none;
    background: var(--sunk);
    display: grid;
    place-items: center;
    color: var(--muted);
  }
  .what {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .what > *,
  .what a strong {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .what a {
    text-decoration: none;
  }
  .what span {
    font-size: var(--fs-s);
  }
  .when {
    width: 68px;
    flex: none;
    white-space: nowrap;
    font-size: var(--fs-s);
  }
  .where {
    font-size: var(--fs-s);
    max-width: 140px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .empty {
    display: grid;
    place-items: center;
    gap: 6px;
    padding: 48px 16px;
    margin-top: 20px;
    color: var(--muted);
    border: 1px dashed var(--line-strong);
    border-radius: var(--radius-l);
    text-align: center;
  }
</style>
