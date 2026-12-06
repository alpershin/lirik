<script lang="ts">
  let { playing = false, size = 14 }: { playing?: boolean; size?: number } = $props()
</script>

<span class="bars" class:on={playing} style="--h: {size}px" aria-hidden="true"><i></i><i></i><i></i></span>

<style>
  .bars {
    display: inline-flex;
    align-items: flex-end;
    gap: 2px;
    height: var(--h);
    width: calc(var(--h) * 0.9);
  }
  i {
    flex: 1;
    height: 28%;
    border-radius: var(--radius-xs);
    background: currentColor;
    transform-origin: bottom;
  }
  .on i {
    height: 100%;
    animation: bounce 0.9s ease-in-out infinite alternate;
  }
  .on i:nth-child(2) {
    animation: bounce 0.7s ease-in-out -0.4s infinite alternate;
  }
  .on i:nth-child(3) {
    animation: bounce 1.1s ease-in-out -0.2s infinite alternate;
  }
  @keyframes bounce {
    from {
      transform: scaleY(0.25);
    }
    to {
      transform: scaleY(1);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .on i {
      animation: none;
      height: 70%;
    }
  }
</style>
