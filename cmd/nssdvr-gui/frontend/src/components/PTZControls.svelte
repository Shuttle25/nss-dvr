<script>
  import { PTZMove, PTZStopCmd } from '../../wailsjs/go/main/App.js'

  export let channels = []

  let selectedChannel = 0
  let speed = 5

  function send(command) {
    PTZMove(selectedChannel, command, speed).catch(() => {})
  }

  function stop() {
    PTZStopCmd(selectedChannel).catch(() => {})
  }
</script>

<div class="ptz">
  <div class="settings">
    <label>
      Channel
      <select bind:value={selectedChannel}>
        {#each channels as ch}
          <option value={ch.ID}>{ch.Name || `Channel ${ch.ID}`}</option>
        {/each}
        {#if channels.length === 0}
          <option value={0}>Channel 0</option>
        {/if}
      </select>
    </label>

    <label>
      Speed: {speed}
      <input type="range" min="1" max="10" bind:value={speed} />
    </label>
  </div>

  <div class="pad">
    <div class="row">
      <div class="spacer"></div>
      <button on:mousedown={() => send('up')} on:mouseup={stop} on:mouseleave={stop}>Up</button>
      <div class="spacer"></div>
    </div>
    <div class="row">
      <button on:mousedown={() => send('left')} on:mouseup={stop} on:mouseleave={stop}>Left</button>
      <button class="center" on:click={stop}>Stop</button>
      <button on:mousedown={() => send('right')} on:mouseup={stop} on:mouseleave={stop}>Right</button>
    </div>
    <div class="row">
      <div class="spacer"></div>
      <button on:mousedown={() => send('down')} on:mouseup={stop} on:mouseleave={stop}>Down</button>
      <div class="spacer"></div>
    </div>
    <div class="row zoom">
      <button on:mousedown={() => send('zoom_in')} on:mouseup={stop} on:mouseleave={stop}>Zoom +</button>
      <button on:mousedown={() => send('zoom_out')} on:mouseup={stop} on:mouseleave={stop}>Zoom -</button>
    </div>
  </div>
</div>

<style>
  .ptz { max-width: 400px; }
  .settings {
    display: flex;
    gap: 24px;
    margin-bottom: 24px;
    align-items: flex-end;
  }
  label {
    display: flex;
    flex-direction: column;
    font-size: 12px;
    color: #8899aa;
    gap: 4px;
  }
  select, input[type="range"] {
    padding: 6px;
    background: #0f3460;
    border: 1px solid #1a1a4e;
    color: #eee;
    border-radius: 4px;
  }
  .pad {
    display: flex;
    flex-direction: column;
    gap: 4px;
    align-items: center;
  }
  .row {
    display: flex;
    gap: 4px;
  }
  .row button, .spacer {
    width: 72px;
    height: 48px;
  }
  .spacer { visibility: hidden; }
  button {
    background: #0f3460;
    border: 1px solid #1a1a4e;
    color: #eee;
    border-radius: 6px;
    cursor: pointer;
    font-size: 13px;
    display: flex;
    align-items: center;
    justify-content: center;
    user-select: none;
    transition: background 0.15s;
  }
  button:hover { background: #533483; }
  button:active { background: #e94560; }
  .center { background: #e94560; }
  .center:hover { background: #c23152; }
  .zoom { margin-top: 12px; }
  .zoom button { width: 100px; }
</style>
