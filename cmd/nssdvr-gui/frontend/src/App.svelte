<script>
  import ConnectionForm from './components/ConnectionForm.svelte'
  import StatusPanel from './components/StatusPanel.svelte'
  import LiveView from './components/LiveView.svelte'
  import PTZControls from './components/PTZControls.svelte'
  import PlaybackSearch from './components/PlaybackSearch.svelte'
  import Settings from './components/Settings.svelte'
  import LogViewer from './components/LogViewer.svelte'

  let connected = false
  let status = null
  let activeTab = 'live'
  let showSettings = false

  const tabs = [
    { id: 'live', label: 'Live' },
    { id: 'ptz', label: 'PTZ' },
    { id: 'playback', label: 'Playback' },
    { id: 'logs', label: 'Logs' },
  ]

  function onConnected(e) {
    connected = true
    status = e.detail.status
  }

  function onDisconnected() {
    connected = false
    status = null
  }
</script>

<div class="app">
  {#if !connected}
    <div class="center">
      <ConnectionForm on:connected={onConnected} />
    </div>
  {:else}
    <header>
      <div class="tabs">
        {#each tabs as tab}
          <button
            class="tab"
            class:active={activeTab === tab.id}
            on:click={() => activeTab = tab.id}
          >{tab.label}</button>
        {/each}
      </div>
      <div class="header-right">
        <button class="settings-btn" on:click={() => showSettings = true} title="Settings">
          <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2">
            <circle cx="12" cy="12" r="3"/>
            <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83-2.83l.06-.06A1.65 1.65 0 0 0 4.68 15a1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 2.83-2.83l.06.06A1.65 1.65 0 0 0 9 4.68a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 2.83l-.06.06A1.65 1.65 0 0 0 19.4 9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/>
          </svg>
        </button>
        <button class="disconnect" on:click={onDisconnected}>Disconnect</button>
      </div>
    </header>

    <main>
      {#if activeTab === 'live'}
        <LiveView channels={status?.Channels || []} />
      {:else if activeTab === 'ptz'}
        <PTZControls channels={status?.Channels || []} />
      {:else if activeTab === 'playback'}
        <PlaybackSearch channels={status?.Channels || []} />
      {:else if activeTab === 'logs'}
        <LogViewer />
      {/if}
    </main>

    <footer>
      <StatusPanel {status} />
    </footer>

    {#if showSettings}
      <Settings on:close={() => showSettings = false} />
    {/if}
  {/if}
</div>

<style>
  .app {
    height: 100vh;
    display: flex;
    flex-direction: column;
  }
  .center {
    flex: 1;
    display: flex;
    align-items: center;
    justify-content: center;
  }
  header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    background: #16213e;
    padding: 0 16px;
    border-bottom: 1px solid #0f3460;
  }
  .tabs {
    display: flex;
    gap: 0;
  }
  .tab {
    padding: 12px 24px;
    background: none;
    border: none;
    color: #8899aa;
    cursor: pointer;
    font-size: 14px;
    border-bottom: 2px solid transparent;
    transition: all 0.2s;
  }
  .tab:hover { color: #eee; }
  .tab.active {
    color: #e94560;
    border-bottom-color: #e94560;
  }
  .header-right {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .settings-btn {
    padding: 6px 8px;
    background: none;
    border: none;
    color: #8899aa;
    cursor: pointer;
    border-radius: 4px;
    display: flex;
    align-items: center;
  }
  .settings-btn:hover { color: #eee; background: rgba(255,255,255,0.05); }
  .disconnect {
    padding: 6px 16px;
    background: #533483;
    border: none;
    color: #eee;
    border-radius: 4px;
    cursor: pointer;
    font-size: 13px;
  }
  .disconnect:hover { background: #e94560; }
  main {
    flex: 1;
    padding: 20px;
    overflow-y: auto;
  }
  footer {
    background: #16213e;
    border-top: 1px solid #0f3460;
    padding: 8px 16px;
  }
</style>
