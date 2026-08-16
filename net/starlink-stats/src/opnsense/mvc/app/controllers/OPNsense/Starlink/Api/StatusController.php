<?php

namespace OPNsense\Starlink\Api;

use OPNsense\Base\ApiControllerBase;

class StatusController extends ApiControllerBase
{
    private const DEFAULT_HOURS = 24;
    private const MAX_HOURS = 24 * 30;
    private const SECONDS_PER_HOUR = 3600;
    private const STATUS_WINDOWS = [60, 300, 900];

    private string $dbPath = '/var/db/starlink/starlink.db';

    public function statusAction(): array
    {
        try {
            return $this->collectStatus();
        } catch (\Throwable $e) {
            return array_merge($this->emptyStatusPayload(), [
                'db_readable' => false,
                'db_error' => $e->getMessage(),
            ]);
        }
    }

    public function outagesAction(): array
    {
        $hours = (int)($this->request->get('hours') ?? self::DEFAULT_HOURS);
        $hours = max(1, min($hours, self::MAX_HOURS));
        $nowTs = time();
        $sinceTs = $nowTs - ($hours * self::SECONDS_PER_HOUR);

        try {
            $db = $this->openDbOrNull();
            if ($db === null || !$this->tableExists($db, 'outages')) {
                return $this->emptyOutagesPayload($sinceTs);
            }
            $stmt = $db->prepare(
                'SELECT id, start_ts, end_ts, duration_s, reason
                 FROM outages
                 WHERE start_ts <= :now_ts AND COALESCE(end_ts, :now_ts_2) >= :since
                 ORDER BY start_ts DESC'
            );
            $stmt->bindValue(':now_ts', $nowTs, SQLITE3_INTEGER);
            $stmt->bindValue(':now_ts_2', $nowTs, SQLITE3_INTEGER);
            $stmt->bindValue(':since', $sinceTs, SQLITE3_INTEGER);
            $rows = $stmt->execute();

            $outages = [];
            while ($row = $rows->fetchArray(SQLITE3_ASSOC)) {
                $outages[] = $this->normalizeOutage($row, $nowTs);
            }

            return ['since_ts' => $sinceTs, 'outages' => $outages];
        } catch (\Throwable $e) {
            return $this->emptyOutagesPayload($sinceTs);
        }
    }

    public function clearAction(): array
    {
        if (!$this->request->isPost()) {
            return $this->methodNotAllowedPayload();
        }

        $this->runConfigctl('stop');

        $db = $this->openDbReadWriteOrNull();
        if ($db === null) {
            return [
                'status' => 'error',
                'message' => 'Unable to open Starlink database for clearing.',
            ];
        }

        try {
            $db->exec('BEGIN IMMEDIATE');
            if ($this->tableExists($db, 'samples')) {
                $db->exec('DELETE FROM samples');
            }
            if ($this->tableExists($db, 'outages')) {
                $db->exec('DELETE FROM outages');
            }
            if ($this->tableExists($db, 'details')) {
                $db->exec('DELETE FROM details');
            }
            $db->exec('COMMIT');
            $db->exec('VACUUM');
        } catch (\Throwable $e) {
            try {
                $db->exec('ROLLBACK');
            } catch (\Throwable $ignored) {
            }
            $this->runConfigctl('start');
            return [
                'status' => 'error',
                'message' => 'Failed to clear Starlink history data.',
            ];
        }

        $this->runConfigctl('start');
        return [
            'status' => 'ok',
            'message' => 'Cleared Starlink samples, outages, and details history.',
        ];
    }

    public function serviceAction(): array
    {
        return $this->serviceStatePayload();
    }

    public function startAction(): array
    {
        if (!$this->request->isPost()) {
            return $this->methodNotAllowedPayload();
        }
        return $this->runServiceAction('start', 'Collector start requested.');
    }

    public function stopAction(): array
    {
        if (!$this->request->isPost()) {
            return $this->methodNotAllowedPayload();
        }
        return $this->runServiceAction('stop', 'Collector stop requested.');
    }

    public function restartAction(): array
    {
        if (!$this->request->isPost()) {
            return $this->methodNotAllowedPayload();
        }
        return $this->runServiceAction('restart', 'Collector restart requested.');
    }

    public function enableAction(): array
    {
        if (!$this->request->isPost()) {
            return $this->methodNotAllowedPayload();
        }

        $enable = $this->runConfigctl('enable');
        if (!$enable['ok']) {
            return $this->serviceErrorPayload($enable, 'Failed to enable collector.');
        }

        $start = $this->runConfigctl('start');
        if (!$start['ok']) {
            return $this->serviceErrorPayload($start, 'Collector enabled but start failed.');
        }

        return [
            'status' => 'ok',
            'message' => $this->firstNonEmptyMessage([$start['output'], $enable['output'], 'Collector enabled.']),
            'service' => $this->serviceStatePayload(),
        ];
    }

    public function disableAction(): array
    {
        if (!$this->request->isPost()) {
            return $this->methodNotAllowedPayload();
        }

        $disable = $this->runConfigctl('disable');
        if (!$disable['ok']) {
            return $this->serviceErrorPayload($disable, 'Failed to disable collector.');
        }

        $stop = $this->runConfigctl('stop');
        if (!$stop['ok']) {
            return $this->serviceErrorPayload($stop, 'Collector disabled but stop failed.');
        }

        return [
            'status' => 'ok',
            'message' => $this->firstNonEmptyMessage([$stop['output'], $disable['output'], 'Collector disabled.']),
            'service' => $this->serviceStatePayload(),
        ];
    }

    private function collectStatus(): array
    {
        $dbError = null;
        $db = $this->openDbOrNull($dbError);
        if ($db === null) {
            return array_merge($this->emptyStatusPayload(), [
                'db_readable' => false,
                'db_error' => $dbError,
            ]);
        }

        $nowTs = time();
        $hasSamples = $this->tableExists($db, 'samples');
        $hasOutages = $this->tableExists($db, 'outages');
        $hasDetails = $this->tableExists($db, 'details');

        $latest = null;
        if ($hasSamples) {
            $latestRow = $db->querySingle('SELECT * FROM samples ORDER BY timestamp DESC LIMIT 1', true);
            if (is_array($latestRow) && count($latestRow)) {
                $latest = $this->normalizeLatest($latestRow);
            }
        }

        $windows = self::STATUS_WINDOWS;
        $aggregates = $this->defaultAggregates();

        foreach ($windows as $seconds) {
            $since = $nowTs - $seconds;
            [$latencies, $losses, $obstructions] = $this->sampleWindowStats($db, $since, $hasSamples);

            [$outageCount, $outageSeconds] = $this->outageWindowStats($db, $since, $nowTs, $hasOutages);
            $key = (string)($seconds / 60) . 'm';
            $aggregates[$key] = [
                'latency_p50_ms' => $this->percentile($latencies, 50),
                'latency_p95_ms' => $this->percentile($latencies, 95),
                'loss_avg_pct' => !empty($losses) ? array_sum($losses) / count($losses) : null,
                'obstruction_max_pct' => !empty($obstructions) ? max($obstructions) : null,
                'outage_count' => $outageCount,
                'outage_seconds' => $outageSeconds,
            ];
        }

        $details = $this->defaultDetails();
        if ($hasDetails) {
            $detailsRow = $db->querySingle('SELECT * FROM details ORDER BY timestamp DESC LIMIT 1', true);
            if (is_array($detailsRow) && count($detailsRow)) {
                $details = $this->normalizeDetails($detailsRow);
            }
        }

        return [
            'latest' => $latest,
            'aggregates' => $aggregates,
            'details' => $details,
            'db_readable' => true,
            'db_error' => null,
        ];
    }

    private function openDbOrNull(?string &$error = null): ?\SQLite3
    {
        if ($this->dbPath === '') {
            $error = 'Database path is empty';
            return null;
        }
        if (!is_file($this->dbPath)) {
            $error = 'Database file not found: ' . $this->dbPath;
            return null;
        }
        if (!is_readable($this->dbPath)) {
            $error = 'Database file not readable by web server: ' . $this->dbPath;
            return null;
        }

        try {
            $db = new \SQLite3($this->dbPath, SQLITE3_OPEN_READONLY);
            $db->enableExceptions(true);
            return $db;
        } catch (\Throwable $e) {
            $error = $e->getMessage();
            return null;
        }
    }

    private function openDbReadWriteOrNull(): ?\SQLite3
    {
        if ($this->dbPath === '') {
            return null;
        }
        if (!is_file($this->dbPath)) {
            return null;
        }
        if (!is_writable($this->dbPath) || !is_readable($this->dbPath)) {
            return null;
        }

        try {
            $db = new \SQLite3($this->dbPath, SQLITE3_OPEN_READWRITE);
            $db->enableExceptions(true);
            return $db;
        } catch (\Throwable $e) {
            return null;
        }
    }

    private function sampleWindowStats(\SQLite3 $db, int $sinceTs, bool $hasSamples): array
    {
        $latencies = [];
        $losses = [];
        $obstructions = [];
        if (!$hasSamples) {
            return [$latencies, $losses, $obstructions];
        }

        $stmt = $db->prepare('SELECT pop_ping_ms, packet_loss_pct, obstruction_pct FROM samples WHERE timestamp >= :since');
        $stmt->bindValue(':since', $sinceTs, SQLITE3_INTEGER);
        $rows = $stmt->execute();

        while ($row = $rows->fetchArray(SQLITE3_ASSOC)) {
            if ($row['pop_ping_ms'] !== null) {
                $latencies[] = (float)$row['pop_ping_ms'];
            }
            if ($row['packet_loss_pct'] !== null) {
                $losses[] = (float)$row['packet_loss_pct'];
            }
            if ($row['obstruction_pct'] !== null) {
                $obstructions[] = (float)$row['obstruction_pct'];
            }
        }

        return [$latencies, $losses, $obstructions];
    }

    private function outageWindowStats(\SQLite3 $db, int $windowStartTs, int $windowEndTs, bool $hasOutages): array
    {
        if ($windowEndTs <= $windowStartTs) {
            return [0, 0.0];
        }
        if (!$hasOutages) {
            return [0, 0.0];
        }

        $stmt = $db->prepare(
            'SELECT start_ts, COALESCE(end_ts, :window_end_1) AS effective_end_ts
             FROM outages
             WHERE start_ts < :window_end_2
               AND COALESCE(end_ts, :window_end_3) > :window_start'
        );
        $stmt->bindValue(':window_end_1', $windowEndTs, SQLITE3_INTEGER);
        $stmt->bindValue(':window_end_2', $windowEndTs, SQLITE3_INTEGER);
        $stmt->bindValue(':window_end_3', $windowEndTs, SQLITE3_INTEGER);
        $stmt->bindValue(':window_start', $windowStartTs, SQLITE3_INTEGER);
        $rows = $stmt->execute();

        $count = 0;
        $durationSeconds = 0.0;
        while ($row = $rows->fetchArray(SQLITE3_ASSOC)) {
            $outageStart = (int)$row['start_ts'];
            $outageEnd = (int)$row['effective_end_ts'];
            $overlapStart = max($outageStart, $windowStartTs);
            $overlapEnd = min($outageEnd, $windowEndTs);
            if ($overlapEnd > $overlapStart) {
                $count += 1;
                $durationSeconds += ($overlapEnd - $overlapStart);
            }
        }

        return [$count, $durationSeconds];
    }

    private function tableExists(\SQLite3 $db, string $table): bool
    {
        $stmt = $db->prepare(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name = :name LIMIT 1"
        );
        $stmt->bindValue(':name', $table, SQLITE3_TEXT);
        $result = $stmt->execute();
        $row = $result ? $result->fetchArray(SQLITE3_ASSOC) : false;
        return $row !== false;
    }

    private function emptyStatusPayload(): array
    {
        return [
            'latest' => null,
            'aggregates' => $this->defaultAggregates(),
            'details' => $this->defaultDetails(),
        ];
    }

    private function percentile(array $values, int $pct): ?float
    {
        if (empty($values)) {
            return null;
        }

        sort($values);
        $index = (int)round(($pct / 100) * (count($values) - 1));
        return (float)$values[$index];
    }

    private function emptyOutagesPayload(int $sinceTs): array
    {
        return [
            'since_ts' => $sinceTs,
            'outages' => [],
        ];
    }

    private function defaultAggregates(): array
    {
        return [
            '1m' => $this->emptyAggregate(),
            '5m' => $this->emptyAggregate(),
            '15m' => $this->emptyAggregate(),
        ];
    }

    private function emptyAggregate(): array
    {
        return [
            'latency_p50_ms' => null,
            'latency_p95_ms' => null,
            'loss_avg_pct' => null,
            'obstruction_max_pct' => null,
            'outage_count' => 0,
            'outage_seconds' => 0.0,
        ];
    }

    private function defaultDetails(): array
    {
        return [
            'pop_ping_latency_ms' => null,
            'pop_ping_drop_rate' => null,
            'downlink_throughput_bps' => null,
            'uplink_throughput_bps' => null,
            'alerts' => null,
            'obstruction_stats' => null,
            'device_state' => null,
            'history_samples' => null,
        ];
    }

    private function normalizeLatest(array $latest): array
    {
        return array_merge($latest, [
            'timestamp' => $this->toIntOrNull($latest['timestamp'] ?? null),
            'dish_state' => $this->toStringOrNull($latest['dish_state'] ?? null),
            'pop_ping_ms' => $this->toFloatOrNull($latest['pop_ping_ms'] ?? null),
            'packet_loss_pct' => $this->toFloatOrNull($latest['packet_loss_pct'] ?? null),
            'obstruction_pct' => $this->toFloatOrNull($latest['obstruction_pct'] ?? null),
            'downlink_throughput_bps' => $this->toFloatOrNull($latest['downlink_throughput_bps'] ?? null),
            'uplink_throughput_bps' => $this->toFloatOrNull($latest['uplink_throughput_bps'] ?? null),
        ]);
    }

    private function normalizeOutage(array $outage, int $nowTs): array
    {
        $startTs = $this->toIntOrNull($outage['start_ts'] ?? null);
        $endTs = $this->toIntOrNull($outage['end_ts'] ?? null);
        $durationSeconds = $this->toFloatOrNull($outage['duration_s'] ?? null);

        if ($startTs !== null) {
            $effectiveEnd = $endTs ?? $nowTs;
            $durationSeconds = $effectiveEnd >= $startTs ? (float)($effectiveEnd - $startTs) : null;
        }

        return [
            'id' => $this->toIntOrNull($outage['id'] ?? null),
            'start_ts' => $startTs,
            'end_ts' => $endTs,
            'duration_s' => $durationSeconds,
            'reason' => $this->toStringOrNull($outage['reason'] ?? null),
        ];
    }

    private function normalizeDetails(array $details): array
    {
        return [
            'pop_ping_latency_ms' => $this->toFloatOrNull($details['pop_ping_latency_ms'] ?? null),
            'pop_ping_drop_rate' => $this->toFloatOrNull($details['pop_ping_drop_rate'] ?? null),
            'downlink_throughput_bps' => $this->toFloatOrNull($details['downlink_throughput_bps'] ?? null),
            'uplink_throughput_bps' => $this->toFloatOrNull($details['uplink_throughput_bps'] ?? null),
            'alerts' => $this->decodeJsonMapOrNull($details['alerts_json'] ?? null),
            'obstruction_stats' => $this->decodeJsonMapOrNull($details['obstruction_stats_json'] ?? null),
            'device_state' => $this->decodeJsonMapOrNull($details['device_state_json'] ?? null),
            'history_samples' => $this->decodeJsonMapOrNull($details['history_samples_json'] ?? null),
        ];
    }

    private function decodeJsonMapOrNull($value): ?array
    {
        if (!is_string($value) || trim($value) === '') {
            return null;
        }

        $decoded = json_decode($value, true);
        if (!is_array($decoded)) {
            return null;
        }

        return $decoded;
    }

    private function runServiceAction(string $action, string $fallbackOkMessage): array
    {
        $result = $this->runConfigctl($action);
        if (!$result['ok']) {
            return $this->serviceErrorPayload($result, sprintf('Collector %s failed.', $action));
        }

        return [
            'status' => 'ok',
            'message' => $this->firstNonEmptyMessage([$result['output'], $fallbackOkMessage]),
            'service' => $this->serviceStatePayload(),
        ];
    }

    private function methodNotAllowedPayload(): array
    {
        $this->response->setStatusCode(405, 'Method Not Allowed');
        return [
            'status' => 'error',
            'message' => 'POST required for this action.',
        ];
    }

    private function serviceErrorPayload(array $result, string $fallbackMessage): array
    {
        return [
            'status' => 'error',
            'message' => $this->firstNonEmptyMessage([$result['output'], $fallbackMessage]),
            'service' => $this->serviceStatePayload(),
        ];
    }

    private function serviceStatePayload(): array
    {
        $enabledResult = $this->runConfigctl('enabled');
        $runningResult = $this->runConfigctl('running');

        $enabled = true;
        if ($enabledResult['ok']) {
            $enabled = trim((string)$enabledResult['output']) !== '0';
        }

        return [
            'enabled' => $enabled,
            'running' => $runningResult['ok'],
            'pid' => $this->extractPid($runningResult['output']),
            'running_message' => $runningResult['output'],
        ];
    }

    private function runConfigctl(string $action): array
    {
        $safeAction = preg_replace('/[^a-z]/', '', strtolower($action ?? ''));
        if ($safeAction === '') {
            return ['ok' => false, 'code' => 1, 'output' => 'invalid action'];
        }

        $outputLines = [];
        $code = 0;
        @exec('/usr/local/sbin/configctl starlink ' . $safeAction . ' 2>&1', $outputLines, $code);
        $output = trim(implode("\n", $outputLines));

        return [
            'ok' => $code === 0,
            'code' => $code,
            'output' => $output,
        ];
    }

    private function extractPid(string $text): ?int
    {
        if (!preg_match('/pid=([0-9]+)/', $text, $match)) {
            return null;
        }
        return (int)$match[1];
    }

    private function firstNonEmptyMessage(array $messages): string
    {
        foreach ($messages as $message) {
            if (is_string($message) && trim($message) !== '') {
                return trim($message);
            }
        }
        return '';
    }

    private function toIntOrNull($value): ?int
    {
        if ($value === null || $value === '') {
            return null;
        }
        return is_numeric($value) ? (int)$value : null;
    }

    private function toFloatOrNull($value): ?float
    {
        if ($value === null || $value === '') {
            return null;
        }
        return is_numeric($value) ? (float)$value : null;
    }

    private function toStringOrNull($value): ?string
    {
        if ($value === null || $value === '') {
            return null;
        }
        return is_scalar($value) ? (string)$value : null;
    }
}
