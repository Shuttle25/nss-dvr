<script>
  import { SearchRecordings } from '../../wailsjs/go/main/App.js'
  import Timeline from './Timeline.svelte'

  export let channels = []

  let selectedChannel = 0
  let startDate = ''
  let endDate = ''
  let results = []
  let error = ''
  let loading = false
  let timelineDate = ''

  async function search() {
    if (!startDate || !endDate) {
      error = 'Select a start and end date'
      return
    }
    loading = true
    error = ''
    results = []
    try {
      const startISO = new Date(startDate).toISOString()
      const endISO = new Date(endDate).toISOString()
      results = await SearchRecordings(selectedChannel, startISO, endISO)
      if (!results || results.length === 0) {
        error = 'No recordings found'
      } else {
        timelineDate = startDate.split('T')[0]
      }
    } catch (e) {
      error = e.toString()
    } finally {
      loading = false
    }
  }

  function formatSize(bytes) {
    if (!bytes) return '--'
    const mb = bytes / (1024 * 1024)
    return mb.toFixed(1) + ' MB'
  }

  function formatTime(iso) {
    if (!iso) return '--'
    return new Date(iso).toLocaleString()
  }

  function onTimelineSelect(e) {
    const rec = e.detail
    // Future: start playback for selected recording
    console.log('Selected recording:', rec)
  }
</script>

<div class="playback">
  <div class="controls">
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
      Start
      <input type="datetime-local" bind:value={startDate} />
    </label>

    <label>
      End
      <input type="datetime-local" bind:value={endDate} />
    </label>

    <button on:click={search} disabled={loading}>
      {loading ? 'Searching...' : 'Search'}
    </button>
  </div>

  {#if error}
    <div class="error">{error}</div>
  {/if}

  {#if results.length > 0}
    <div class="timeline-section">
      <Timeline
        recordings={results}
        selectedDate={timelineDate}
        on:select={onTimelineSelect}
      />
    </div>

    <table>
      <thead>
        <tr>
          <th>Channel</th>
          <th>Start</th>
          <th>End</th>
          <th>Size</th>
        </tr>
      </thead>
      <tbody>
        {#each results as r}
          <tr>
            <td>{r.Channel}</td>
            <td>{formatTime(r.Start)}</td>
            <td>{formatTime(r.End)}</td>
            <td>{formatSize(r.Size)}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
</div>

<style>
  .playback { max-width: 900px; }
  .controls {
    display: flex;
    gap: 16px;
    align-items: flex-end;
    margin-bottom: 20px;
    flex-wrap: wrap;
  }
  label {
    display: flex;
    flex-direction: column;
    font-size: 12px;
    color: #8899aa;
    gap: 4px;
  }
  select, input {
    padding: 8px 12px;
    background: #0f3460;
    border: 1px solid #1a1a4e;
    color: #eee;
    border-radius: 4px;
    font-size: 14px;
  }
  input::-webkit-calendar-picker-indicator { filter: invert(1); }
  button {
    padding: 8px 20px;
    background: #0f9b58;
    border: none;
    color: #fff;
    border-radius: 4px;
    cursor: pointer;
    font-size: 14px;
  }
  button:hover { background: #0b7a42; }
  button:disabled { opacity: 0.6; cursor: wait; }
  .error {
    background: rgba(233, 69, 96, 0.12);
    border: 1px solid rgba(233, 69, 96, 0.3);
    border-radius: 6px;
    padding: 10px 12px;
    color: #ff6b8a;
    font-size: 13px;
    margin-bottom: 12px;
  }
  .timeline-section {
    margin-bottom: 20px;
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  th, td {
    padding: 10px 12px;
    text-align: left;
    border-bottom: 1px solid #0f3460;
    font-size: 13px;
  }
  th { color: #8899aa; font-weight: 600; }
  tbody tr:hover { background: #16213e; cursor: pointer; }
</style>
