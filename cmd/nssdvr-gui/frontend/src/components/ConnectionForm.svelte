<script>
  import { createEventDispatcher, onMount } from 'svelte'
  import { Connect, GetStatus } from '../../wailsjs/go/main/App.js'
  import { loadDefaults } from './Settings.svelte'

  const dispatch = createEventDispatcher()
  const defaults = loadDefaults()

  let host = defaults.host
  let port = defaults.port
  let user = defaults.user
  let pass = '000000'
  let error = ''
  let loading = false
  let phase = ''
  let showPass = false
  let elapsed = 0
  let timer = null

  function startTimer() {
    elapsed = 0
    timer = setInterval(() => { elapsed++ }, 1000)
  }

  function stopTimer() {
    if (timer) { clearInterval(timer); timer = null }
  }

  async function connect() {
    loading = true
    error = ''
    phase = 'Connecting to the device...'
    startTimer()

    try {
      await Connect(host, port, user, pass)
      phase = 'Requesting status...'
      const status = await GetStatus()
      stopTimer()
      dispatch('connected', { status })
    } catch (e) {
      stopTimer()
      error = e.toString()
    } finally {
      loading = false
      phase = ''
    }
  }
</script>

<div class="form">
  <h1>NSS DVR</h1>
  <p class="subtitle">NSD5000AHD-H Client</p>

  <label>
    <span>Host</span>
    <input type="text" bind:value={host} disabled={loading} />
  </label>
  <label>
    <span>Port</span>
    <input type="number" bind:value={port} disabled={loading} />
  </label>
  <label>
    <span>Username</span>
    <input type="text" bind:value={user} disabled={loading} />
  </label>
  <label>
    <span>Password</span>
    <div class="pass-wrap">
      {#if showPass}
        <input type="text" bind:value={pass} disabled={loading} />
      {:else}
        <input type="password" bind:value={pass} disabled={loading} />
      {/if}
      <button
        class="eye"
        type="button"
        on:click={() => showPass = !showPass}
        tabindex="-1"
        title={showPass ? 'Hide password' : 'Show password'}
      >
        {#if showPass}
          <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94"/>
            <path d="M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19"/>
            <path d="M14.12 14.12a3 3 0 1 1-4.24-4.24"/>
            <line x1="1" y1="1" x2="23" y2="23"/>
          </svg>
        {:else}
          <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z"/>
            <circle cx="12" cy="12" r="3"/>
          </svg>
        {/if}
      </button>
    </div>
  </label>

  {#if error}
    <div class="error">{error}</div>
  {/if}

  {#if loading}
    <div class="progress">
      <div class="spinner"></div>
      <span>{phase}</span>
      {#if elapsed > 2}
        <span class="timer">{elapsed}s</span>
      {/if}
    </div>
  {/if}

  <button class="connect-btn" on:click={connect} disabled={loading}>
    {#if loading}
      Connecting...
    {:else}
      Connect
    {/if}
  </button>
</div>

<style>
  .form {
    background: #16213e;
    padding: 40px;
    border-radius: 12px;
    width: 360px;
    box-shadow: 0 8px 32px rgba(0,0,0,0.4);
  }
  h1 {
    text-align: center;
    color: #e94560;
    margin-bottom: 4px;
  }
  .subtitle {
    text-align: center;
    color: #8899aa;
    margin-bottom: 24px;
    font-size: 13px;
  }
  label {
    display: block;
    margin-bottom: 12px;
  }
  label span {
    display: block;
    font-size: 12px;
    color: #8899aa;
    margin-bottom: 4px;
  }
  input {
    width: 100%;
    padding: 8px 12px;
    background: #0f3460;
    border: 1px solid #1a1a4e;
    color: #eee;
    border-radius: 4px;
    font-size: 14px;
  }
  input:focus {
    outline: none;
    border-color: #e94560;
  }
  input:disabled {
    opacity: 0.5;
  }
  .pass-wrap {
    position: relative;
    display: flex;
    align-items: center;
  }
  .pass-wrap input {
    padding-right: 40px;
  }
  .eye {
    position: absolute;
    right: 4px;
    background: none;
    border: none;
    color: #667;
    cursor: pointer;
    padding: 4px 6px;
    display: flex;
    align-items: center;
    border-radius: 3px;
    width: auto;
  }
  .eye:hover {
    color: #eee;
    background: rgba(255,255,255,0.05);
  }
  .error {
    background: rgba(233, 69, 96, 0.12);
    border: 1px solid rgba(233, 69, 96, 0.3);
    border-radius: 6px;
    padding: 10px 12px;
    color: #ff6b8a;
    font-size: 13px;
    margin-bottom: 12px;
    line-height: 1.4;
  }
  .progress {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-bottom: 12px;
    font-size: 13px;
    color: #8899aa;
  }
  .timer {
    margin-left: auto;
    color: #667;
    font-variant-numeric: tabular-nums;
  }
  .spinner {
    width: 16px;
    height: 16px;
    border: 2px solid #0f3460;
    border-top-color: #e94560;
    border-radius: 50%;
    animation: spin 0.8s linear infinite;
  }
  @keyframes spin {
    to { transform: rotate(360deg); }
  }
  .connect-btn {
    width: 100%;
    padding: 10px;
    background: #e94560;
    border: none;
    color: #fff;
    border-radius: 4px;
    cursor: pointer;
    font-size: 15px;
    margin-top: 8px;
  }
  .connect-btn:hover { background: #c23152; }
  .connect-btn:disabled { opacity: 0.6; cursor: wait; }
</style>
