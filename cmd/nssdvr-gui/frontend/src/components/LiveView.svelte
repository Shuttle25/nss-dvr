<script>
  import { StartLiveProxy, StopLiveProxy } from '../../wailsjs/go/main/App.js'

  export let channels = []

  let streamType = 0 // 0 = main, 1 = sub

  // Per-camera state keyed by grid index (0..3)
  let cameras = [
    { port: 0, streaming: false, loading: false, error: '' },
    { port: 0, streaming: false, loading: false, error: '' },
    { port: 0, streaming: false, loading: false, error: '' },
    { port: 0, streaming: false, loading: false, error: '' },
  ]

  let startingAll = false
  let stoppingAll = false

  function getChannelIndex(gridIdx) {
    if (channels.length > gridIdx) return channels[gridIdx].ID
    return gridIdx
  }

  function getChannelName(gridIdx) {
    if (channels.length > gridIdx && channels[gridIdx].Name) return channels[gridIdx].Name
    return `Camera ${gridIdx}`
  }

  function streamUrl(port) {
    return `http://127.0.0.1:${port}/`
  }

  async function startCamera(idx) {
    cameras[idx].error = ''
    cameras[idx].loading = true
    cameras = cameras // trigger reactivity
    try {
      const port = await StartLiveProxy(getChannelIndex(idx), streamType)
      cameras[idx].port = port
      cameras[idx].streaming = true
    } catch (e) {
      cameras[idx].error = e.toString()
    } finally {
      cameras[idx].loading = false
      cameras = cameras
    }
  }

  async function stopCamera(idx) {
    // StopLiveProxy stops all proxies since StopChannelProxy is not yet available.
    // We mark only this camera as stopped in the UI; other cameras remain visually
    // active but their underlying proxies may have been torn down. When
    // StopChannelProxy(channel) becomes available, replace this call.
    cameras[idx].loading = true
    cameras = cameras
    try {
      await StopLiveProxy()
      // Since StopLiveProxy stops everything, mark all cameras offline
      for (let i = 0; i < cameras.length; i++) {
        cameras[i].streaming = false
        cameras[i].port = 0
      }
    } catch (_) {}
    cameras[idx].loading = false
    cameras = cameras
  }

  async function startAll() {
    startingAll = true
    // StartAllProxies binding not yet available; start each sequentially
    for (let i = 0; i < 4; i++) {
      if (!cameras[i].streaming) {
        await startCamera(i)
      }
    }
    startingAll = false
  }

  async function stopAll() {
    stoppingAll = true
    try {
      await StopLiveProxy()
    } catch (_) {}
    for (let i = 0; i < cameras.length; i++) {
      cameras[i].streaming = false
      cameras[i].port = 0
      cameras[i].error = ''
    }
    cameras = cameras
    stoppingAll = false
  }

  function copyUrl(port) {
    navigator.clipboard.writeText(streamUrl(port))
  }

  $: anyStreaming = cameras.some(c => c.streaming)
</script>

<div class="live-view">
  <div class="controls-bar">
    <label class="control-label">
      Stream Type
      <select bind:value={streamType}>
        <option value={0}>Main</option>
        <option value={1}>Sub</option>
      </select>
    </label>

    <div class="control-buttons">
      <button class="btn btn-start" on:click={startAll} disabled={startingAll}>
        {startingAll ? 'Starting...' : 'Start All'}
      </button>
      <button class="btn btn-stop" on:click={stopAll} disabled={stoppingAll || !anyStreaming}>
        {stoppingAll ? 'Stopping...' : 'Stop All'}
      </button>
    </div>
  </div>

  <div class="camera-grid">
    {#each [0, 1, 2, 3] as idx}
      <div class="camera-panel">
        <div class="camera-header">
          <span class="camera-name">{getChannelName(idx)}</span>
          <span class="status-indicator" class:online={cameras[idx].streaming}>
            {#if cameras[idx].streaming}
              Streaming on port {cameras[idx].port}
            {:else}
              Offline
            {/if}
          </span>
        </div>

        <div class="preview-area">
          {#if cameras[idx].streaming}
            <div class="preview-text">
              Port {cameras[idx].port}
            </div>
          {:else if cameras[idx].loading}
            <div class="preview-text loading">Connecting...</div>
          {:else}
            <div class="preview-text offline-text">No Signal</div>
          {/if}
        </div>

        {#if cameras[idx].error}
          <div class="camera-error">{cameras[idx].error}</div>
        {/if}

        <div class="camera-actions">
          {#if cameras[idx].streaming}
            <button class="btn btn-sm btn-stop" on:click={() => stopCamera(idx)} disabled={cameras[idx].loading}>
              Stop
            </button>
            <button class="btn btn-sm btn-copy" on:click={() => copyUrl(cameras[idx].port)}>
              Copy URL
            </button>
          {:else}
            <button class="btn btn-sm btn-start" on:click={() => startCamera(idx)} disabled={cameras[idx].loading}>
              {cameras[idx].loading ? 'Starting...' : 'Start'}
            </button>
          {/if}
        </div>
      </div>
    {/each}
  </div>
</div>

<style>
  .live-view {
    width: 100%;
  }

  /* --- Controls bar --- */
  .controls-bar {
    display: flex;
    align-items: flex-end;
    justify-content: space-between;
    gap: 16px;
    margin-bottom: 20px;
    flex-wrap: wrap;
  }

  .control-label {
    display: flex;
    flex-direction: column;
    font-size: 12px;
    color: #8899aa;
    gap: 4px;
  }

  .control-label select {
    padding: 8px 12px;
    background: #0f3460;
    border: 1px solid #1a1a4e;
    color: #eee;
    border-radius: 4px;
    font-size: 14px;
  }

  .control-buttons {
    display: flex;
    gap: 10px;
  }

  /* --- Buttons --- */
  .btn {
    padding: 8px 20px;
    border: none;
    border-radius: 4px;
    cursor: pointer;
    font-size: 14px;
    color: #fff;
    transition: background 0.15s;
  }

  .btn:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }

  .btn-start { background: #0f9b58; }
  .btn-start:hover:not(:disabled) { background: #0b7a42; }

  .btn-stop { background: #e94560; }
  .btn-stop:hover:not(:disabled) { background: #c23152; }

  .btn-copy { background: #533483; }
  .btn-copy:hover:not(:disabled) { background: #6b44a8; }

  .btn-sm {
    padding: 5px 14px;
    font-size: 12px;
  }

  /* --- Camera grid --- */
  .camera-grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 16px;
  }

  @media (max-width: 720px) {
    .camera-grid {
      grid-template-columns: 1fr;
    }
  }

  /* --- Camera panel --- */
  .camera-panel {
    background: #16213e;
    border-radius: 8px;
    overflow: hidden;
    display: flex;
    flex-direction: column;
  }

  .camera-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 10px 14px;
    background: #1a1a2e;
    gap: 8px;
    flex-wrap: wrap;
  }

  .camera-name {
    font-size: 14px;
    font-weight: 600;
    color: #dde;
  }

  .status-indicator {
    font-size: 11px;
    padding: 3px 10px;
    border-radius: 10px;
    background: #333;
    color: #888;
    white-space: nowrap;
  }

  .status-indicator.online {
    background: rgba(15, 155, 88, 0.2);
    color: #0f9b58;
  }

  /* --- Preview area --- */
  .preview-area {
    aspect-ratio: 16 / 9;
    background: #000;
    display: flex;
    align-items: center;
    justify-content: center;
  }

  .preview-text {
    color: #4a4a6a;
    font-size: 14px;
    text-align: center;
  }

  .preview-text.loading {
    color: #8899aa;
  }

  .offline-text {
    color: #3a3a4a;
  }

  /* --- Error --- */
  .camera-error {
    padding: 6px 14px;
    font-size: 12px;
    color: #e94560;
    background: rgba(233, 69, 96, 0.08);
  }

  /* --- Actions row --- */
  .camera-actions {
    display: flex;
    gap: 8px;
    padding: 10px 14px;
    background: #16213e;
  }
</style>
