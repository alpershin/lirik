<script lang="ts">
  import QR from 'qrcode'

  let { value, size = 240 }: { value: string; size?: number } = $props()
  let svg = $state('')
  let error = $state('')

  $effect(() => {
    const v = value
    QR.toString(v, { type: 'svg', margin: 3, errorCorrectionLevel: 'M', color: { dark: '#111111', light: '#ffffff' } })
      .then((s) => {
        if (v === value) {
          svg = s
          error = ''
        }
      })
      .catch((e: Error) => (error = e.message))
  })
</script>

<div class="qr" style="--s:{size}px" role="img" aria-label="QR code to scan with your phone">
  {#if error}
    <span class="err">{error}</span>
  {:else}
    {@html svg}
  {/if}
</div>

<style>
  .qr {
    width: var(--s);
    height: var(--s);
    max-width: 100%;
    background: #fff;
    border-radius: var(--radius);
    border: 1px solid var(--line);
    overflow: hidden;
  }
  .qr :global(svg) {
    display: block;
    width: 100%;
    height: 100%;
  }
  .err {
    display: block;
    padding: 12px;
    color: var(--bad);
    font-size: var(--fs-s);
  }
</style>
