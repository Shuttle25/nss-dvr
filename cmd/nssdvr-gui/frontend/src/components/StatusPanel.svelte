<script>
  export let status

  function formatUptime(seconds) {
    if (!seconds) return '--'
    const h = Math.floor(seconds / 3600)
    const m = Math.floor((seconds % 3600) / 60)
    const s = seconds % 60
    return `${h}h ${m}m ${s}s`
  }
</script>

<div class="status">
  {#if status}
    <span>Serial: <b>{status.DeviceInfo?.Serial || '--'}</b></span>
    <span>FW: <b>{status.DeviceInfo?.Firmware || '--'}</b></span>
    <span>Channels: <b>{status.DeviceInfo?.Channels || '--'}</b></span>
    <span>Recording: <b class:rec={status.Recording}>{status.Recording ? 'YES' : 'NO'}</b></span>
    <span>Uptime: <b>{formatUptime(status.Uptime)}</b></span>
  {:else}
    <span>No status data</span>
  {/if}
</div>

<style>
  .status {
    display: flex;
    gap: 24px;
    font-size: 12px;
    color: #8899aa;
  }
  b { color: #eee; }
  .rec { color: #e94560; }
</style>
