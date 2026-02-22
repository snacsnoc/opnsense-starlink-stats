<?php
?>
<div class="content-box">
  <table class="table table-striped">
    <tbody>
      <tr>
        <td>Status</td>
        <td id="starlink-status">Loading...</td>
      </tr>
      <tr>
        <td>Latency (p50/p95, 5m)</td>
        <td id="starlink-latency">-</td>
      </tr>
      <tr>
        <td>Loss (5m)</td>
        <td id="starlink-loss">-</td>
      </tr>
      <tr>
        <td>Obstruction (current/max15m)</td>
        <td id="starlink-obstruction">-</td>
      </tr>
      <tr>
        <td>Throughput (down/up)</td>
        <td id="starlink-throughput">-</td>
      </tr>
      <tr>
        <td>Outages (15m)</td>
        <td id="starlink-outages">-</td>
      </tr>
    </tbody>
  </table>
</div>

<script>
(function() {
  const NO_DATA = '-';
  const statusEl = document.getElementById('starlink-status');
  const latencyEl = document.getElementById('starlink-latency');
  const lossEl = document.getElementById('starlink-loss');
  const obstructionEl = document.getElementById('starlink-obstruction');
  const throughputEl = document.getElementById('starlink-throughput');
  const outagesEl = document.getElementById('starlink-outages');

  async function refresh() {
    try {
      const response = await fetch('/api/starlink/status/status', { cache: 'no-store' });
      const data = await response.json();
      if (!response.ok || !isObject(data)) {
        throw new Error(getErrorMessage(data, 'status fetch failed'));
      }

      const latest = isObject(data.latest) ? data.latest : {};
      const aggregates = isObject(data.aggregates) ? data.aggregates : {};
      const agg5 = isObject(aggregates['5m']) ? aggregates['5m'] : {};
      const agg15 = isObject(aggregates['15m']) ? aggregates['15m'] : {};

      statusEl.textContent = asText(latest.dish_state, 'unknown');
      latencyEl.textContent = fmtPair(
        fmtNumber(agg5.latency_p50_ms),
        fmtNumber(agg5.latency_p95_ms),
        'ms'
      );
      lossEl.textContent = fmtWithUnit(fmtNumber(agg5.loss_avg_pct), '%');
      obstructionEl.textContent = fmtPair(
        fmtNumber(latest.obstruction_pct),
        fmtNumber(agg15.obstruction_max_pct),
        '%'
      );
      throughputEl.textContent = fmtPair(
        fmtBps(latest.downlink_throughput_bps),
        fmtBps(latest.uplink_throughput_bps)
      );
      outagesEl.textContent = fmtPair(
        fmtNumber(agg15.outage_count, 0),
        fmtNumber(agg15.outage_seconds, 0),
        'count / s'
      );
    } catch (error) {
      statusEl.textContent = `error: ${error.message}`;
      latencyEl.textContent = NO_DATA;
      lossEl.textContent = NO_DATA;
      obstructionEl.textContent = NO_DATA;
      throughputEl.textContent = NO_DATA;
      outagesEl.textContent = NO_DATA;
    }
  }

  function fmtNumber(value, digits = 2) {
    if (value === null || value === undefined || value === '') {
      return NO_DATA;
    }
    const num = Number(value);
    if (!Number.isFinite(num)) {
      return NO_DATA;
    }
    return num.toFixed(digits);
  }

  function fmtBps(value) {
    if (value === null || value === undefined || value === '') {
      return NO_DATA;
    }
    const num = Number(value);
    if (!Number.isFinite(num)) {
      return NO_DATA;
    }
    if (num >= 1000000000) {
      return `${(num / 1000000000).toFixed(2)} Gbps`;
    }
    if (num >= 1000000) {
      return `${(num / 1000000).toFixed(2)} Mbps`;
    }
    if (num >= 1000) {
      return `${(num / 1000).toFixed(2)} Kbps`;
    }
    return `${num.toFixed(0)} bps`;
  }

  function fmtWithUnit(value, unit) {
    return value === NO_DATA ? NO_DATA : `${value} ${unit}`;
  }

  function fmtPair(left, right, unit = '') {
    if (left === NO_DATA && right === NO_DATA) {
      return NO_DATA;
    }
    if (unit === 'count / s') {
      return `${left} count / ${right} s`;
    }
    if (!unit) {
      return `${left} / ${right}`;
    }
    return `${left} / ${right} ${unit}`;
  }

  function asText(value, fallback) {
    if (value === null || value === undefined || value === '') {
      return fallback;
    }
    return String(value);
  }

  function isObject(value) {
    return value && typeof value === 'object';
  }

  function getErrorMessage(data, fallback) {
    if (isObject(data) && typeof data.error === 'string' && data.error.length) {
      return data.error;
    }
    return fallback;
  }

  refresh();
  setInterval(refresh, 5000);
})();
</script>
