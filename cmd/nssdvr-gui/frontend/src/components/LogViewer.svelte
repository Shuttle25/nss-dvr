<script>
  import { onMount, onDestroy, afterUpdate, tick } from 'svelte'
  import { GetRecentLogs, GetLogPath } from '../../wailsjs/go/main/App.js'

  let logText = ''
  let logPath = ''
  let autoRefresh = false
  let intervalId = null
  let container

  async function loadLogs() {
    try {
      logText = await GetRecentLogs(100)
    } catch (e) {
      logText = 'Failed to load logs: ' + e
    }
  }

  async function loadLogPath() {
    try {
      logPath = await GetLogPath()
    } catch (_) {
      logPath = ''
    }
  }

  function clearDisplay() {
    logText = ''
  }

  async function copyLogs() {
    try {
      await navigator.clipboard.writeText(logText)
    } catch (_) {
      // fallback
      const ta = document.createElement('textarea')
      ta.value = logText
      document.body.appendChild(ta)
      ta.select()
      document.execCommand('copy')
      document.body.removeChild(ta)
    }
  }

  function scrollToBottom() {
    if (container) {
      container.scrollTop = container.scrollHeight
    }
  }

  function toggleAutoRefresh() {
    autoRefresh = !autoRefresh
    if (autoRefresh) {
      intervalId = setInterval(loadLogs, 3000)
    } else {
      clearInterval(intervalId)
      intervalId = null
    }
  }

  afterUpdate(() => {
    scrollToBottom()
  })

  onMount(async () => {
    await Promise.all([loadLogs(), loadLogPath()])
    await tick()
    scrollToBottom()
  })

  onDestroy(() => {
    if (intervalId) {
      clearInterval(intervalId)
    }
  })

  $: lines = logText ? logText.split('\n') : []
</script>

<div class="log-viewer">
  {#if logPath}
    <div class="log-path">{logPath}</div>
  {/if}

  <div class="toolbar">
    <button on:click={loadLogs}>Refresh</button>
    <button class:active={autoRefresh} on:click={toggleAutoRefresh}>
      Auto-refresh {autoRefresh ? 'ON' : 'OFF'}
    </button>
    <button on:click={clearDisplay}>Clear</button>
    <button on:click={copyLogs}>Copy All</button>
  </div>

  <div class="log-container" bind:this={container}>
    {#each lines as line}
      <div
        class="log-line"
        class:error={line.includes('ERROR')}
        class:ok={line.includes('Started') || line.includes('OK')}
      >{line}</div>
    {/each}
  </div>
</div>

<style>
  .log-viewer {
    display: flex;
    flex-direction: column;
    height: 100%;
    gap: 8px;
  }

  .log-path {
    font-size: 11px;
    color: #667788;
    font-family: monospace;
    user-select: text;
  }

  .toolbar {
    display: flex;
    gap: 8px;
  }

  .toolbar button {
    padding: 4px 12px;
    font-size: 12px;
    border: 1px solid #2a3545;
    border-radius: 4px;
    background: #1a2535;
    color: #8899aa;
    cursor: pointer;
    font-family: inherit;
  }

  .toolbar button:hover {
    background: #243040;
    color: #ccc;
  }

  .toolbar button.active {
    background: #1a3a2a;
    border-color: #0f9b58;
    color: #0f9b58;
  }

  .log-container {
    flex: 1;
    overflow-y: auto;
    background: #0f1520;
    border: 1px solid #2a3545;
    border-radius: 4px;
    padding: 10px;
    font-family: 'Fira Mono', 'Consolas', 'Courier New', monospace;
    font-size: 12px;
    line-height: 1.5;
    color: #8899aa;
    min-height: 200px;
  }

  .log-container::-webkit-scrollbar {
    width: 8px;
  }

  .log-container::-webkit-scrollbar-track {
    background: #0f1520;
  }

  .log-container::-webkit-scrollbar-thumb {
    background: #2a3545;
    border-radius: 4px;
  }

  .log-line {
    white-space: pre-wrap;
    word-break: break-all;
  }

  .log-line.error {
    color: #e94560;
  }

  .log-line.ok {
    color: #0f9b58;
  }
</style>
