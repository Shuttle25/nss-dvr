<script context="module">
  export function loadDefaults() {
    return {
      host: localStorage.getItem('nssdvr_host') || '192.168.1.100',
      port: parseInt(localStorage.getItem('nssdvr_port') || '7000'),
      user: localStorage.getItem('nssdvr_user') || 'admin',
    }
  }
</script>

<script>
  import { onMount, createEventDispatcher } from 'svelte'
  import { GetLogPath } from '../../wailsjs/go/main/App.js'

  const dispatch = createEventDispatcher()

  let host = localStorage.getItem('nssdvr_host') || '192.168.1.100'
  let port = localStorage.getItem('nssdvr_port') || '7000'
  let user = localStorage.getItem('nssdvr_user') || 'admin'

  let logPath = ''
  let saved = false

  onMount(async () => {
    try {
      logPath = await GetLogPath()
    } catch (e) {
      logPath = '(unavailable)'
    }
  })

  function saveDefaults() {
    localStorage.setItem('nssdvr_host', host)
    localStorage.setItem('nssdvr_port', port)
    localStorage.setItem('nssdvr_user', user)
    saved = true
    setTimeout(() => { saved = false }, 2000)
  }

  function openLogDir() {
    if (!logPath) return
    const dir = logPath.substring(0, logPath.lastIndexOf('/')) || logPath
    window.runtime?.BrowserOpenURL(dir)
  }

  function close() {
    dispatch('close')
  }

  function onBackdrop(e) {
    if (e.target === e.currentTarget) close()
  }

  function onKey(e) {
    if (e.key === 'Escape') close()
  }
</script>

<svelte:window on:keydown={onKey} />

<!-- svelte-ignore a11y-click-events-have-key-events -->
<div class="backdrop" on:click={onBackdrop}>
  <div class="panel">
    <header>
      <h2>Settings</h2>
      <button class="close-btn" on:click={close}>&times;</button>
    </header>

    <!-- Connection defaults -->
    <section>
      <h3>Connection defaults</h3>
      <label>
        <span>Host</span>
        <input type="text" bind:value={host} />
      </label>
      <label>
        <span>Port</span>
        <input type="number" bind:value={port} />
      </label>
      <label>
        <span>Username</span>
        <input type="text" bind:value={user} />
      </label>
      <p class="hint">Password is not saved for security reasons.</p>
      <button class="accent-btn" on:click={saveDefaults}>
        {saved ? 'Saved!' : 'Save as default'}
      </button>
    </section>

    <!-- Log file -->
    <section>
      <h3>Log file</h3>
      <div class="log-row">
        <code class="log-path">{logPath || '...'}</code>
        <button class="accent-btn" on:click={openLogDir}>Open log directory</button>
      </div>
    </section>

    <!-- About -->
    <section>
      <h3>About</h3>
      <table class="about-table">
        <tr><td class="about-label">Application</td><td>NSS DVR Client</td></tr>
        <tr><td class="about-label">Version</td><td>0.1.0</td></tr>
        <tr><td class="about-label">Protocol docs</td><td><code>docs/protocol.md</code></td></tr>
      </table>
    </section>
  </div>
</div>

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.55);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 1000;
  }

  .panel {
    background: #16213e;
    border: 1px solid #1a1a4e;
    border-radius: 10px;
    width: 460px;
    max-height: 90vh;
    overflow-y: auto;
    padding: 24px;
    color: #eee;
    box-shadow: 0 8px 32px rgba(0, 0, 0, 0.5);
  }

  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 20px;
  }

  h2 {
    margin: 0;
    font-size: 1.3rem;
    color: #eee;
  }

  .close-btn {
    background: none;
    border: none;
    color: #8899aa;
    font-size: 1.6rem;
    cursor: pointer;
    padding: 0 4px;
    line-height: 1;
  }
  .close-btn:hover {
    color: #e94560;
  }

  section {
    margin-bottom: 22px;
    padding-bottom: 18px;
    border-bottom: 1px solid #1a1a4e;
  }
  section:last-child {
    border-bottom: none;
    margin-bottom: 0;
    padding-bottom: 0;
  }

  h3 {
    margin: 0 0 12px 0;
    font-size: 0.95rem;
    color: #8899aa;
    text-transform: uppercase;
    letter-spacing: 0.05em;
  }

  label {
    display: flex;
    align-items: center;
    margin-bottom: 8px;
    gap: 12px;
  }

  label span {
    width: 80px;
    flex-shrink: 0;
    color: #8899aa;
    font-size: 0.9rem;
  }

  input {
    flex: 1;
    background: #0f3460;
    border: 1px solid #1a1a4e;
    border-radius: 5px;
    color: #eee;
    padding: 6px 10px;
    font-size: 0.9rem;
    outline: none;
  }
  input:focus {
    border-color: #e94560;
  }

  .hint {
    margin: 4px 0 12px 0;
    font-size: 0.8rem;
    color: #8899aa;
    font-style: italic;
  }

  .accent-btn {
    background: #e94560;
    color: #eee;
    border: none;
    border-radius: 5px;
    padding: 7px 16px;
    font-size: 0.85rem;
    cursor: pointer;
    transition: opacity 0.15s;
  }
  .accent-btn:hover {
    opacity: 0.85;
  }

  .log-row {
    display: flex;
    align-items: center;
    gap: 12px;
    flex-wrap: wrap;
  }

  .log-path {
    background: #0f3460;
    padding: 5px 10px;
    border-radius: 4px;
    font-size: 0.82rem;
    color: #eee;
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .about-table {
    border-collapse: collapse;
    width: 100%;
  }
  .about-table td {
    padding: 4px 0;
    font-size: 0.9rem;
  }
  .about-label {
    color: #8899aa;
    width: 120px;
  }
  .about-table code {
    background: #0f3460;
    padding: 2px 6px;
    border-radius: 3px;
    font-size: 0.82rem;
  }
</style>
