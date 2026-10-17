<script lang="ts">
  import { orderedLineCorners } from './line-recovery.ts';
  export let points: [number, number][];
  export let onPoint: (point: [number, number]) => void;

  let pointer: [number, number] | null = null;

  function relativePoint(event: MouseEvent): [number, number] | null {
    const bounds = event.currentTarget instanceof Element ? event.currentTarget.getBoundingClientRect() : null;
    if (!bounds || !bounds.width || !bounds.height) return null;
    return [Math.max(0, Math.min(1, (event.clientX - bounds.left) / bounds.width)),
      Math.max(0, Math.min(1, (event.clientY - bounds.top) / bounds.height))];
  }

  function selectCorner(event: MouseEvent) {
    if (points.length >= 4 || !event.detail) return;
    const point = relativePoint(event);
    if (point) onPoint(point);
  }

  $: marked = orderedLineCorners(points).map(([x, y]) => `${x * 100},${y * 100}`).join(' ');
</script>

<button type="button" class="selection-surface" aria-label={points.length < 4 ? `Choose corner ${points.length + 1} of 4` : 'Four corners selected'} onclick={selectCorner} onmousemove={(event) => pointer = relativePoint(event)} onmouseleave={() => pointer = null}>
  <svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">
    {#if points.length === 4}<polygon points={marked} />{:else if points.length > 1}<polyline points={marked} />{/if}
    {#if pointer && points.length > 0 && points.length < 4}<line x1={points[points.length - 1][0] * 100} y1={points[points.length - 1][1] * 100} x2={pointer[0] * 100} y2={pointer[1] * 100} />{/if}
    {#each points as point, index}
      <circle cx={point[0] * 100} cy={point[1] * 100} r=".6" />
      <text x={point[0] * 100 + 1} y={point[1] * 100 - 1}>{index + 1}</text>
    {/each}
  </svg>
</button>

<style>
  .selection-surface { position: absolute; inset: 0; z-index: 15; width: 100%; height: 100%; padding: 0; border: 0; background: rgba(14, 86, 66, .1); cursor: crosshair; }
  .selection-surface svg { display: block; width: 100%; height: 100%; overflow: visible; pointer-events: none; }
  polygon, polyline, line { fill: rgba(25, 159, 109, .2); stroke: #ffe399; stroke-width: 2.5px; vector-effect: non-scaling-stroke; }
  polyline { fill: none; }
  circle { fill: #ffe399; stroke: #164d3d; stroke-width: .15; vector-effect: non-scaling-stroke; }
  text { fill: #fff; font-size: 2px; paint-order: stroke; stroke: #164d3d; stroke-width: .35px; }
</style>
