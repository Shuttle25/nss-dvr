<script>
  import { createEventDispatcher, onMount, onDestroy } from 'svelte';

  export let recordings = [];
  export let selectedDate = '';

  const dispatch = createEventDispatcher();

  const HOURS = 24;
  const PADDING_LEFT = 30;
  const PADDING_RIGHT = 10;
  const BAR_TOP = 20;
  const BAR_HEIGHT = 28;
  const SVG_HEIGHT = 80;

  const channelColors = {
    0: '#e94560',
    1: '#0f9b58',
    2: '#533483',
    3: '#0ff',
  };

  let svgWidth = 800;
  let containerEl;
  let tooltip = { visible: false, x: 0, y: 0, channel: 0, start: '', end: '', duration: '' };
  let now = new Date();
  let timerInterval;

  $: barWidth = svgWidth - PADDING_LEFT - PADDING_RIGHT;
  $: isToday = selectedDate === formatDateLocal(now);
  $: currentTimeX = (() => {
    if (!isToday) return null;
    const seconds = now.getHours() * 3600 + now.getMinutes() * 60 + now.getSeconds();
    return PADDING_LEFT + (seconds / 86400) * barWidth;
  })();

  $: segments = recordings.map((rec) => {
    const start = new Date(rec.Start);
    const end = new Date(rec.End);
    const dayStart = new Date(selectedDate + 'T00:00:00');
    const dayEnd = new Date(selectedDate + 'T23:59:59.999');

    const clampedStart = start < dayStart ? dayStart : start;
    const clampedEnd = end > dayEnd ? dayEnd : end;

    const startSec = (clampedStart - dayStart) / 1000;
    const endSec = (clampedEnd - dayStart) / 1000;

    return {
      rec,
      x: PADDING_LEFT + (startSec / 86400) * barWidth,
      w: ((endSec - startSec) / 86400) * barWidth,
      color: channelColors[rec.Channel] || '#888',
      channel: rec.Channel,
      startTime: formatTime(clampedStart),
      endTime: formatTime(clampedEnd),
      duration: formatDuration(endSec - startSec),
    };
  });

  $: hourMarkers = Array.from({ length: HOURS }, (_, i) => ({
    x: PADDING_LEFT + (i / HOURS) * barWidth,
    label: String(i).padStart(2, '0'),
  }));

  $: usedChannels = [...new Set(recordings.map((r) => r.Channel))].sort((a, b) => a - b);

  function formatDateLocal(d) {
    const y = d.getFullYear();
    const m = String(d.getMonth() + 1).padStart(2, '0');
    const day = String(d.getDate()).padStart(2, '0');
    return `${y}-${m}-${day}`;
  }

  function formatTime(d) {
    return d.toTimeString().slice(0, 8);
  }

  function formatDuration(totalSeconds) {
    const h = Math.floor(totalSeconds / 3600);
    const m = Math.floor((totalSeconds % 3600) / 60);
    const s = Math.floor(totalSeconds % 60);
    const parts = [];
    if (h > 0) parts.push(`${h}h`);
    if (m > 0) parts.push(`${m}m`);
    parts.push(`${s}s`);
    return parts.join(' ');
  }

  function handleMouseEnter(e, seg) {
    const rect = containerEl.getBoundingClientRect();
    tooltip = {
      visible: true,
      x: e.clientX - rect.left,
      y: BAR_TOP - 4,
      channel: seg.channel,
      start: seg.startTime,
      end: seg.endTime,
      duration: seg.duration,
    };
  }

  function handleMouseLeave() {
    tooltip = { ...tooltip, visible: false };
  }

  function handleClick(seg) {
    dispatch('select', seg.rec);
  }

  function measure() {
    if (containerEl) {
      svgWidth = containerEl.clientWidth || 800;
    }
  }

  onMount(() => {
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(containerEl);

    timerInterval = setInterval(() => {
      now = new Date();
    }, 30000);

    return () => {
      ro.disconnect();
      clearInterval(timerInterval);
    };
  });

  onDestroy(() => {
    if (timerInterval) clearInterval(timerInterval);
  });
</script>

<div class="timeline-container" bind:this={containerEl}>
  <svg width="100%" height={SVG_HEIGHT} xmlns="http://www.w3.org/2000/svg">
    <!-- Bar background -->
    <rect
      x={PADDING_LEFT}
      y={BAR_TOP}
      width={barWidth}
      height={BAR_HEIGHT}
      rx="3"
      fill="#1a1a2e"
    />

    <!-- Hour markers -->
    {#each hourMarkers as marker}
      <line
        x1={marker.x}
        y1={BAR_TOP}
        x2={marker.x}
        y2={BAR_TOP + BAR_HEIGHT}
        stroke="#8899aa"
        stroke-opacity="0.3"
        stroke-width="1"
      />
      <text
        x={marker.x}
        y={BAR_TOP + BAR_HEIGHT + 14}
        fill="#8899aa"
        font-size="9"
        text-anchor="middle"
        font-family="monospace"
      >
        {marker.label}
      </text>
    {/each}

    <!-- Recording segments -->
    {#each segments as seg}
      <!-- svelte-ignore a11y-click-events-have-key-events -->
      <!-- svelte-ignore a11y-no-static-element-interactions -->
      <rect
        x={seg.x}
        y={BAR_TOP + 2}
        width={Math.max(seg.w, 1)}
        height={BAR_HEIGHT - 4}
        rx="2"
        fill={seg.color}
        opacity="0.85"
        class="segment"
        on:mouseenter={(e) => handleMouseEnter(e, seg)}
        on:mouseleave={handleMouseLeave}
        on:click={() => handleClick(seg)}
      />
    {/each}

    <!-- Current time indicator -->
    {#if currentTimeX !== null}
      <line
        x1={currentTimeX}
        y1={BAR_TOP - 4}
        x2={currentTimeX}
        y2={BAR_TOP + BAR_HEIGHT + 4}
        stroke="#ff0000"
        stroke-width="2"
      />
      <circle cx={currentTimeX} cy={BAR_TOP - 4} r="3" fill="#ff0000" />
    {/if}
  </svg>

  <!-- Tooltip -->
  {#if tooltip.visible}
    <div
      class="tooltip"
      style="left: {tooltip.x}px; top: {tooltip.y}px;"
    >
      <strong>Ch {tooltip.channel}</strong><br />
      {tooltip.start} &ndash; {tooltip.end}<br />
      Duration: {tooltip.duration}
    </div>
  {/if}

  <!-- Legend -->
  {#if usedChannels.length > 0}
    <div class="legend">
      {#each usedChannels as ch}
        <span class="legend-item">
          <span class="legend-swatch" style="background: {channelColors[ch] || '#888'}"></span>
          Ch {ch}
        </span>
      {/each}
    </div>
  {/if}
</div>

<style>
  .timeline-container {
    position: relative;
    width: 100%;
    background: #0f3460;
    border-radius: 6px;
    padding: 4px 0;
    box-sizing: border-box;
  }

  .segment {
    cursor: pointer;
    transition: opacity 0.15s;
  }

  .segment:hover {
    opacity: 1 !important;
    filter: brightness(1.3);
  }

  .tooltip {
    position: absolute;
    transform: translate(-50%, -100%);
    background: #16213e;
    color: #ccd6e0;
    border: 1px solid #8899aa44;
    border-radius: 4px;
    padding: 6px 10px;
    font-size: 11px;
    line-height: 1.5;
    pointer-events: none;
    white-space: nowrap;
    z-index: 10;
    font-family: monospace;
  }

  .legend {
    display: flex;
    gap: 14px;
    padding: 2px 10px 4px;
    justify-content: flex-end;
  }

  .legend-item {
    display: flex;
    align-items: center;
    gap: 4px;
    color: #8899aa;
    font-size: 11px;
    font-family: monospace;
  }

  .legend-swatch {
    display: inline-block;
    width: 10px;
    height: 10px;
    border-radius: 2px;
  }
</style>
