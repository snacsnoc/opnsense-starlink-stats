<style>
  .sl-box {
    padding: 12px 14px;
  }

  .sl-box h2 {
    margin: 0 0 10px 0;
  }

  .sl-box p {
    margin: 0 0 10px 0;
  }

  .sl-box .table {
    margin-bottom: 0;
  }
</style>

<div class="page-header">
  <h1>Starlink Status</h1>
</div>

<div class="content-box sl-box">
  <h2>Collector Settings</h2>
  <p>These settings are stored in OPNsense configuration and apply when the collector starts or restarts.</p>
  <div class="table-responsive">
    {{ partial("layout_partials/base_form", ['fields': generalForm, 'id': 'frm_GeneralSettings']) }}
  </div>
  <p>
    <button id="sl-settings-save" class="btn btn-primary btn-xs" type="button">Save and Restart Collector</button>
    <span id="sl-settings-msg" style="margin-left:8px;"></span>
  </p>
</div>

<div class="content-box sl-box">
  <h2>Collector Service</h2>
  <p>
    Enable controls boot auto-start. Start/stop/restart controls the live collector process.
  </p>
  <p>
    <label style="margin-right:8px;">
      <input id="sl-enabled-toggle" type="checkbox">
      Enabled (auto-start at boot)
    </label>
    <button id="sl-enabled-apply" class="btn btn-default btn-xs" type="button">Apply</button>
    <button id="sl-start-btn" class="btn btn-default btn-xs" type="button">Start</button>
    <button id="sl-stop-btn" class="btn btn-default btn-xs" type="button">Stop</button>
    <button id="sl-restart-btn" class="btn btn-default btn-xs" type="button">Restart</button>
    <span id="sl-service-msg" style="margin-left:8px;"></span>
  </p>
  <table class="table table-striped">
    <tbody>
      <tr>
        <td>Running</td>
        <td id="sl-running">-</td>
      </tr>
      <tr>
        <td>Collector PID</td>
        <td id="sl-pid">-</td>
      </tr>
    </tbody>
  </table>
</div>

<div class="content-box sl-box">
  <table class="table table-striped">
    <tbody>
      <tr>
        <td>Status</td>
        <td id="sl-status">Loading...</td>
      </tr>
      <tr>
        <td>Latency (p50/p95, 5m)</td>
        <td id="sl-latency">-</td>
      </tr>
      <tr>
        <td>Loss (5m)</td>
        <td id="sl-loss">-</td>
      </tr>
      <tr>
        <td>Obstruction (current/max15m)</td>
        <td id="sl-obstruction">-</td>
      </tr>
      <tr>
        <td>Throughput (down/up)</td>
        <td id="sl-throughput">-</td>
      </tr>
      <tr>
        <td>Outages (15m)</td>
        <td id="sl-outages">-</td>
      </tr>
    </tbody>
  </table>
</div>

<div class="content-box sl-box">
  <h2>Details</h2>
  <p>
    History samples are compacted to recent tail values.
  </p>
  <p>
    <button id="sl-clear-btn" class="btn btn-danger btn-xs" type="button" title="Clears samples, outages, and details history from SQLite, runs VACUUM, and restarts the Starlink collector.">Clear Starlink Data</button>
    <span id="sl-clear-msg" style="margin-left:8px;"></span>
  </p>
  <table class="table table-striped">
    <tbody>
      <tr>
        <td>Raw Link (status)</td>
        <td id="sl-raw-link">-</td>
      </tr>
      <tr>
        <td>Alerts (raw)</td>
        <td><pre id="sl-alerts" style="margin:0;white-space:pre-wrap;">-</pre></td>
      </tr>
      <tr>
        <td>Device State (raw)</td>
        <td><pre id="sl-device-state" style="margin:0;white-space:pre-wrap;">-</pre></td>
      </tr>
      <tr>
        <td>Obstruction Stats (raw)</td>
        <td><pre id="sl-obstruction-stats" style="margin:0;white-space:pre-wrap;">-</pre></td>
      </tr>
      <tr>
        <td>History Samples (raw)</td>
        <td><pre id="sl-history-samples" style="margin:0;white-space:pre-wrap;">-</pre></td>
      </tr>
    </tbody>
  </table>
</div>

<script>
(function() {
  const NO_DATA = '-';
  const HISTORY_SAMPLE_LIMIT = 20;
  const SERVICE_ACTIONS = ['start', 'stop', 'restart', 'enable', 'disable'];
  const statusEl = document.getElementById('sl-status');
  const latencyEl = document.getElementById('sl-latency');
  const lossEl = document.getElementById('sl-loss');
  const obstructionEl = document.getElementById('sl-obstruction');
  const throughputEl = document.getElementById('sl-throughput');
  const outagesEl = document.getElementById('sl-outages');
  const rawLinkEl = document.getElementById('sl-raw-link');
  const alertsEl = document.getElementById('sl-alerts');
  const deviceStateEl = document.getElementById('sl-device-state');
  const obstructionStatsEl = document.getElementById('sl-obstruction-stats');
  const historySamplesEl = document.getElementById('sl-history-samples');
  const clearBtn = document.getElementById('sl-clear-btn');
  const clearMsgEl = document.getElementById('sl-clear-msg');
  const enabledToggleEl = document.getElementById('sl-enabled-toggle');
  const enabledApplyEl = document.getElementById('sl-enabled-apply');
  const startBtnEl = document.getElementById('sl-start-btn');
  const stopBtnEl = document.getElementById('sl-stop-btn');
  const restartBtnEl = document.getElementById('sl-restart-btn');
  const serviceMsgEl = document.getElementById('sl-service-msg');
  const runningEl = document.getElementById('sl-running');
  const pidEl = document.getElementById('sl-pid');
  const settingsSaveBtn = document.getElementById('sl-settings-save');
  const settingsMsgEl = document.getElementById('sl-settings-msg');

  async function refreshStatus() {
    try {
      const data = await callApiJson('/api/starlink/status/status');
      if (!isObject(data)) {
        throw new Error(getErrorMessage(data, 'status fetch failed'));
      }
      const latest = isObject(data.latest) ? data.latest : {};
      const aggregates = isObject(data.aggregates) ? data.aggregates : {};
      const details = isObject(data.details) ? data.details : {};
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

      rawLinkEl.textContent = [
        `pop_ping_latency_ms=${fmtNumber(details.pop_ping_latency_ms)}`,
        `pop_ping_drop_rate=${fmtNumber(details.pop_ping_drop_rate)}`,
        `downlink_throughput_bps=${fmtNumber(details.downlink_throughput_bps, 0)}`,
        `uplink_throughput_bps=${fmtNumber(details.uplink_throughput_bps, 0)}`
      ].join(' | ');
      alertsEl.textContent = pretty(details.alerts);
      deviceStateEl.textContent = pretty(details.device_state);
      obstructionStatsEl.textContent = pretty(details.obstruction_stats);
      historySamplesEl.textContent = prettyHistorySamples(details.history_samples);
    } catch (error) {
      statusEl.textContent = `error: ${error.message}`;
      latencyEl.textContent = NO_DATA;
      lossEl.textContent = NO_DATA;
      obstructionEl.textContent = NO_DATA;
      throughputEl.textContent = NO_DATA;
      outagesEl.textContent = NO_DATA;
      rawLinkEl.textContent = NO_DATA;
      alertsEl.textContent = NO_DATA;
      deviceStateEl.textContent = NO_DATA;
      obstructionStatsEl.textContent = NO_DATA;
      historySamplesEl.textContent = NO_DATA;
    }
  }

  async function refreshService() {
    try {
      const data = await callApiJson('/api/starlink/status/service');
      if (!isObject(data)) {
        throw new Error('service fetch failed');
      }
      const enabled = !!data.enabled;
      const running = !!data.running;
      const pid = data.pid;

      if (enabledToggleEl) {
        enabledToggleEl.checked = enabled;
      }
      if (runningEl) {
        runningEl.textContent = running ? 'yes' : 'no';
      }
      if (pidEl) {
        pidEl.textContent = (pid === null || pid === undefined || pid === '') ? NO_DATA : String(pid);
      }
    } catch (error) {
      if (runningEl) {
        runningEl.textContent = `error: ${error.message}`;
      }
      if (pidEl) {
        pidEl.textContent = NO_DATA;
      }
    }
  }

  async function refresh() {
    await refreshStatus();
    await refreshService();
  }

  async function callApiJson(path) {
    const response = await fetch(path, { cache: 'no-store' });
    const bodyText = await response.text();
    let data = null;

    if (bodyText && bodyText.trim() !== '') {
      try {
        data = JSON.parse(bodyText);
      } catch (error) {
        throw new Error(`non-JSON response from ${path} (HTTP ${response.status})`);
      }
    }

    if (!response.ok) {
      throw new Error(getErrorMessage(data, `request failed (HTTP ${response.status})`));
    }
    return data;
  }

  function callMutation(path) {
    return new Promise((resolve, reject) => {
      ajaxCall(path, {}, function(data, status) {
        if (status && status !== 'success') {
          reject(new Error(getErrorMessage(data, `request failed: ${status}`)));
          return;
        }
        if (!isObject(data)) {
          reject(new Error(`non-JSON response from ${path}`));
          return;
        }
        resolve(data);
      });
    });
  }

  function pretty(value) {
    if (!isObject(value) && !Array.isArray(value)) {
      return NO_DATA;
    }
    try {
      return JSON.stringify(value, null, 2);
    } catch (e) {
      return NO_DATA;
    }
  }

  function prettyHistorySamples(value) {
    if (!isObject(value)) {
      return NO_DATA;
    }
    const compact = {};
    for (const [key, series] of Object.entries(value)) {
      if (!Array.isArray(series)) {
        compact[key] = series;
        continue;
      }
      const start = Math.max(0, series.length - HISTORY_SAMPLE_LIMIT);
      compact[key] = {
        total_samples: series.length,
        shown_samples: series.length - start,
        samples: series.slice(start)
      };
    }
    return pretty(compact);
  }

  async function clearData() {
    if (!clearBtn) {
      return;
    }
    const confirmed = window.confirm(
      'Clear all Starlink historical data? This removes samples, outages, and details history.'
    );
    if (!confirmed) {
      return;
    }

    clearBtn.disabled = true;
    clearMsgEl.textContent = 'Clearing...';
    try {
      const data = await callMutation('/api/starlink/status/clear');
      if (!isObject(data) || data.status !== 'ok') {
        throw new Error(getErrorMessage(data, 'clear request failed'));
      }
      clearMsgEl.textContent = 'History cleared.';
      await refresh();
    } catch (error) {
      clearMsgEl.textContent = `Clear failed: ${error.message}`;
    } finally {
      clearBtn.disabled = false;
    }
  }

  async function callServiceAction(action, pendingText) {
    if (!serviceMsgEl || SERVICE_ACTIONS.indexOf(action) === -1) {
      return;
    }

    if (pendingText) {
      serviceMsgEl.textContent = pendingText;
    }

    disableServiceControls(true);
    try {
      const data = await callMutation(`/api/starlink/status/${action}`);
      if (!isObject(data) || data.status !== 'ok') {
        throw new Error(getErrorMessage(data, `${action} request failed`));
      }
      serviceMsgEl.textContent = asText(data.message, 'OK');
      await refreshService();
    } catch (error) {
      serviceMsgEl.textContent = `${action} failed: ${error.message}`;
    } finally {
      disableServiceControls(false);
    }
  }

  function disableServiceControls(disabled) {
    if (enabledApplyEl) {
      enabledApplyEl.disabled = disabled;
    }
    if (startBtnEl) {
      startBtnEl.disabled = disabled;
    }
    if (stopBtnEl) {
      stopBtnEl.disabled = disabled;
    }
    if (restartBtnEl) {
      restartBtnEl.disabled = disabled;
    }
  }

  async function applyEnabled() {
    if (!enabledToggleEl) {
      return;
    }
    const action = enabledToggleEl.checked ? 'enable' : 'disable';
    await callServiceAction(action, 'Applying...');
  }

  function saveSettings() {
    if (!settingsSaveBtn || !settingsMsgEl) {
      return;
    }
    settingsSaveBtn.disabled = true;
    settingsMsgEl.textContent = 'Saving...';
    saveFormToEndpoint(
      '/api/starlink/settings/set',
      'frm_GeneralSettings',
      function(data) {
        if (!isObject(data) || data.result !== 'saved') {
          settingsMsgEl.textContent = getErrorMessage(data, 'Settings were not saved.');
          settingsSaveBtn.disabled = false;
          return;
        }
        settingsMsgEl.textContent = 'Saved. Restarting collector...';
        callMutation('/api/starlink/status/restart').then(function(restartData) {
          if (restartData.status !== 'ok') {
            throw new Error(getErrorMessage(restartData, 'Collector restart failed.'));
          }
          settingsMsgEl.textContent = 'Saved and collector restarted.';
          refreshService();
        }).catch(function(error) {
          settingsMsgEl.textContent = `Saved, but restart failed: ${error.message}`;
        }).finally(function() {
          settingsSaveBtn.disabled = false;
        });
      },
      false,
      function(data, status) {
        settingsSaveBtn.disabled = false;
        settingsMsgEl.textContent = getErrorMessage(
          data,
          status ? `Settings save failed: ${status}` : 'Settings save failed.'
        );
      }
    );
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
    return value && typeof value === 'object' && !Array.isArray(value);
  }

  function getErrorMessage(data, fallback) {
    if (isObject(data) && typeof data.message === 'string' && data.message.length) {
      return data.message;
    }
    if (isObject(data) && typeof data.error === 'string' && data.error.length) {
      return data.error;
    }
    return fallback;
  }

  refresh();
  setInterval(refresh, 5000);
  if (clearBtn) {
    clearBtn.addEventListener('click', clearData);
  }
  if (enabledApplyEl) {
    enabledApplyEl.addEventListener('click', applyEnabled);
  }
  if (startBtnEl) {
    startBtnEl.addEventListener('click', () => callServiceAction('start', 'Starting...'));
  }
  if (stopBtnEl) {
    stopBtnEl.addEventListener('click', () => callServiceAction('stop', 'Stopping...'));
  }
  if (restartBtnEl) {
    restartBtnEl.addEventListener('click', () => callServiceAction('restart', 'Restarting...'));
  }
  if (settingsSaveBtn) {
    settingsSaveBtn.addEventListener('click', saveSettings);
  }
  mapDataToFormUI({'frm_GeneralSettings': '/api/starlink/settings/get'});
})();
</script>
