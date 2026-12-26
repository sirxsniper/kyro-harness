<script lang="ts" module>
  let next = 0;
</script>

<script lang="ts">
  // The app's mark (spec 1a): the dark tile, its window rule and the pixel K.
  // It looks the same in both themes.
  let { size = 16 }: { size?: number } = $props();
  const g = `kds-tile-g${++next}`;
</script>

<svg width={size} height={size} viewBox="0 0 32 32" aria-hidden="true" class="tile">
  <defs>
    <linearGradient id={g} x1="0" y1="0" x2="32" y2="20" gradientUnits="userSpaceOnUse">
      <stop offset="0" stop-color="#7FA5FF" /><stop offset="1" stop-color="#5ED3E0" />
    </linearGradient>
  </defs>
  <rect width="32" height="32" rx="8" fill="#0E1A36" />
  <rect x="0.5" y="0.5" width="31" height="31" rx="7.5" fill="none" stroke="#5ED3E0" stroke-opacity="0.35" />
  <path d="M5 8.5h22" stroke="#5ED3E0" stroke-opacity="0.35" />
  <path
    transform="translate(10 13)"
    fill={`url(#${g})`}
    d="M0 0h4v2h-4zM8 0h4v2h-4zM0 2h4v2h-4zM7 2h4v2h-4zM0 4h9v2h-9zM0 6h9v2h-9zM0 8h4v2h-4zM7 8h4v2h-4zM0 10h4v2h-4zM8 10h4v2h-4z" />
</svg>

<style>
  .tile {
    flex: none;
    display: block;
  }
</style>
