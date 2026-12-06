<script lang="ts">
  import { api } from '../lib/api'

  let { onin }: { onin: () => void } = $props()
  let token = $state('')
  let error = $state('')
  let busy = $state(false)

  async function submit(e: SubmitEvent) {
    e.preventDefault()
    busy = true
    error = ''
    try {
      await api.login(token.trim())
      onin()
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
    } finally {
      busy = false
    }
  }
</script>

<div class="login">
  <form onsubmit={submit}>
    <img src="/icon.svg" alt="" width="48" height="48" />
    <h1>lirik</h1>
    <p class="muted">Sign in with a token. Make one on the server with <code>lirik token NAME</code>.</p>
    <label class="sr-only" for="token">Token</label>
    <input id="token" class="input" type="password" autocomplete="current-password" placeholder="lirik_..." bind:value={token} required />
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <button class="btn primary" disabled={busy || !token.trim()}>Sign in</button>
  </form>
</div>

<style>
  .login {
    min-height: 100dvh;
    display: grid;
    place-items: center;
    padding: 24px;
    background: radial-gradient(120% 80% at 50% 0%, var(--accent-soft), var(--canvas));
  }
  form {
    width: min(360px, 100%);
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 28px;
    border-radius: var(--radius-l);
    background: var(--panel);
    box-shadow: var(--shadow-pop);
  }
  h1 {
    margin: 0;
    font-size: var(--fs-2xl);
    letter-spacing: -0.02em;
  }
  p {
    margin: 0;
  }
  code {
    font-family: var(--mono);
    font-size: 0.92em;
  }
  .error {
    color: var(--bad);
    font-size: var(--fs-s);
  }
</style>
