<script lang="ts">
  import { onMount } from 'svelte'
  import { api, type Kind, type Source } from '../lib/api'
  import Icon from '../lib/common/Icon.svelte'
  import { toast, toastError } from '../lib/ui.svelte'

  let sources = $state<Source[]>([])
  let kinds = $state<Kind[]>([])
  let adding = $state(false)
  let forms = $state<Record<number, Record<string, string>>>({})
  let hooks = $state<Record<number, { url: string; secret: string }>>({})

  async function reload() {
    sources = await api.sources()
    for (const s of sources) {
      forms[s.id] ??= {}
      if (s.hook && !hooks[s.id]) {
        const h = await api.hook(s.id)
        hooks[s.id] = { url: location.origin + h.path, secret: h.secret }
      }
    }
  }

  onMount(() => {
    api.kinds().then((k) => (kinds = k))
    reload().catch((e) => toastError(e, "Couldn't load the sources"))
    const t = setInterval(() => reload().catch(() => {}), 5000)
    return () => clearInterval(t)
  })

  async function add(k: Kind) {
    try {
      await api.addSource(k.name)
      adding = false
      await reload()
    } catch (e) {
      toastError(e, "Couldn't add it")
    }
  }

  async function submit(s: Source, e: SubmitEvent) {
    e.preventDefault()
    try {
      await api.setup(s.id, forms[s.id])
      forms[s.id] = {}
      toast('Saved')
      setTimeout(reload, 400)
    } catch (err) {
      toastError(err, "Couldn't set it up")
    }
  }

  // signInAgain asks Spotify for a fresh sign-in with the same app, for
  // the scopes lirik asks for now; the card then shows the link to open.
  async function signInAgain(s: Source) {
    try {
      await api.setup(s.id, { signIn: 'again' })
      toast('Нажми «Open» на карточке, чтобы войти в Spotify')
      setTimeout(reload, 400)
    } catch (e) {
      toastError(e, 'Не удалось начать вход')
    }
  }

  async function toggle(s: Source) {
    await api.updateSource(s.id, { enabled: !s.enabled }).catch((e) => toastError(e, "Couldn't change it"))
    reload()
  }

  async function remove(s: Source) {
    if (!confirm(`Remove ${s.label}? lirik forgets its sign-in; its plays stay in the history.`)) return
    await api.removeSource(s.id).catch((e) => toastError(e, "Couldn't remove it"))
    reload()
  }

  const link = (d: string) => d.match(/https?:\/\/\S+/)?.[0]
  const copy = (v: string) => navigator.clipboard.writeText(v).then(() => toast('Copied'))
</script>

<header>
  <h1>Sources</h1>
  <button class="btn primary" onclick={() => (adding = !adding)}><Icon name="plus" size={16} /> Connect a player</button>
</header>
<p class="muted lede">Every player lirik reads. Each one reports what plays on it; lirik shows it with its lyrics and keeps the history.</p>

{#if adding}
  <div class="kinds">
    {#each kinds as k (k.name)}
      <button class="kind" onclick={() => add(k)}>
        <strong>{k.label}</strong>
        <span class="muted">{k.description}</span>
      </button>
    {/each}
  </div>
{/if}

{#if !sources.length && !adding}
  <div class="empty">
    <Icon name="speaker" size={28} />
    <p>No players yet. Connect Spotify, a TV, the browser extension or your phone.</p>
  </div>
{/if}

<ul class="list">
  {#each sources as s (s.id)}
    <li>
      <div class="top">
        <span class="dot {s.state}" title={s.state}></span>
        <div class="name">
          <strong>{s.label}</strong>
          <span class="muted">{s.name}</span>
        </div>
        {#if s.kind === 'spotify' && s.state === 'connected'}
          <button class="btn" title="Войти в Spotify заново с тем же приложением: нужно, если вход был до звука в браузере" onclick={() => signInAgain(s)}>Войти заново</button>
        {/if}
        <button class="btn" onclick={() => toggle(s)}>{s.enabled ? 'Pause' : 'Resume'}</button>
        <button class="btn danger" aria-label="Remove {s.label}" onclick={() => remove(s)}><Icon name="trash" size={16} /></button>
      </div>
      {#if s.detail}
        <p class="detail">
          {#if link(s.detail)}
            {s.detail.replace(link(s.detail)!, '').trim()} <a class="btn primary" href={link(s.detail)}>Open</a>
          {:else}{s.detail}{/if}
        </p>
      {/if}
      {#if s.setup}
        <form onsubmit={(e) => submit(s, e)}>
          <p class="muted">{s.setup.message}</p>
          {#each s.setup.fields as f (f.name)}
            <label>
              <span>{f.label}{f.required ? '' : ' (optional)'}</span>
              <input class="input" type={f.type === 'secret' ? 'password' : 'text'} placeholder={f.placeholder} required={f.required} bind:value={forms[s.id][f.name]} />
              {#if f.help}<small class="muted">{f.help}</small>{/if}
            </label>
          {/each}
          <button class="btn primary">Save</button>
        </form>
      {/if}
      {#if hooks[s.id]}
        <div class="hook">
          <p class="muted">Players post their reports here, with the secret as a Bearer token.</p>
          <div class="kv"><span>Address</span><code>{hooks[s.id].url}</code><button class="btn" onclick={() => copy(hooks[s.id].url)}><Icon name="copy" size={14} /></button></div>
          <div class="kv"><span>Secret</span><code>{hooks[s.id].secret.slice(0, 6)}...</code><button class="btn" onclick={() => copy(hooks[s.id].secret)}><Icon name="copy" size={14} /></button></div>
        </div>
      {/if}
    </li>
  {/each}
</ul>

<style>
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
  .lede {
    margin: 6px 0 22px;
    max-width: 60ch;
  }
  .kinds {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
    gap: 10px;
    margin-bottom: 22px;
  }
  .kind {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 14px;
    text-align: left;
    border: 1px solid var(--line);
    border-radius: var(--radius);
    background: var(--panel);
  }
  .kind:hover {
    border-color: var(--accent);
  }
  .kind span {
    font-size: var(--fs-s);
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
  .list {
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
  }
  .top {
    display: flex;
    align-items: center;
    gap: 10px;
  }
  .name {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .name span {
    font-size: var(--fs-s);
  }
  .dot {
    width: 10px;
    height: 10px;
    border-radius: 50%;
    background: var(--muted);
    flex: none;
  }
  .dot.connected {
    background: var(--ok);
  }
  .dot.waiting {
    background: var(--star);
  }
  .dot.failed {
    background: var(--bad);
  }
  .detail {
    margin: 10px 0 0;
    font-size: var(--fs-s);
    color: var(--ink-2);
    overflow-wrap: anywhere;
  }
  form {
    display: flex;
    flex-direction: column;
    gap: 10px;
    margin-top: 12px;
    max-width: 520px;
  }
  form p {
    margin: 0;
    font-size: var(--fs-s);
  }
  label {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: var(--fs-s);
    font-weight: 500;
  }
  form .btn {
    align-self: flex-start;
  }
  .hook {
    margin-top: 12px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .hook p {
    margin: 0;
    font-size: var(--fs-s);
  }
  .kv {
    display: grid;
    grid-template-columns: 64px 1fr auto;
    align-items: center;
    gap: 8px;
    font-size: var(--fs-s);
  }
  code {
    font-family: var(--mono);
    overflow-wrap: anywhere;
  }
</style>
