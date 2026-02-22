/*
 * Starlink dashboard widget for OPNsense 26.1+ widget 
 */

export default class Starlink extends BaseTableWidget {
    constructor() {
        super();
        this.tickTimeout = 5;
    }

    getMarkup() {
        const $container = $('<div></div>');
        const $table = this.createTable('starlink-table', {
            headerPosition: 'left',
        });
        $container.append($table);
        return $container;
    }

    async onWidgetTick() {
        const data = await this.ajaxCall('/api/starlink/status/status');
        if (!data || typeof data !== 'object') {
            super.updateTable('starlink-table', [
                [[this.translations.status], this.translations.nodata],
            ]);
            return;
        }

        const latest = (data.latest && typeof data.latest === 'object') ? data.latest : {};
        const aggregates = (data.aggregates && typeof data.aggregates === 'object') ? data.aggregates : {};
        const agg5 = (aggregates['5m'] && typeof aggregates['5m'] === 'object') ? aggregates['5m'] : {};
        const agg15 = (aggregates['15m'] && typeof aggregates['15m'] === 'object') ? aggregates['15m'] : {};

        const rows = [
            [[this.translations.status], this.asText(latest.dish_state, 'unknown')],
            [[this.translations.latency], this.fmtPair(this.fmtNumber(agg5.latency_p50_ms), this.fmtNumber(agg5.latency_p95_ms), 'ms')],
            [[this.translations.loss], this.fmtWithUnit(this.fmtNumber(agg5.loss_avg_pct), '%')],
            [[this.translations.obstruction], this.fmtPair(this.fmtNumber(latest.obstruction_pct), this.fmtNumber(agg15.obstruction_max_pct), '%')],
            [[this.translations.throughput], this.fmtPair(this.fmtBps(latest.downlink_throughput_bps), this.fmtBps(latest.uplink_throughput_bps))],
            [[this.translations.outages], this.fmtPair(this.fmtNumber(agg15.outage_count, 0), this.fmtNumber(agg15.outage_seconds, 0), 'count / s')],
        ];

        super.updateTable('starlink-table', rows);
    }

    fmtNumber(value, digits = 2) {
        if (value === null || value === undefined || value === '') {
            return this.translations.nodata;
        }
        const num = Number(value);
        if (!Number.isFinite(num)) {
            return this.translations.nodata;
        }
        return num.toFixed(digits);
    }

    fmtBps(value) {
        if (value === null || value === undefined || value === '') {
            return this.translations.nodata;
        }
        const num = Number(value);
        if (!Number.isFinite(num)) {
            return this.translations.nodata;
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

    fmtWithUnit(value, unit) {
        return value === this.translations.nodata ? this.translations.nodata : `${value} ${unit}`;
    }

    fmtPair(left, right, unit = '') {
        if (left === this.translations.nodata && right === this.translations.nodata) {
            return this.translations.nodata;
        }
        if (unit === 'count / s') {
            return `${left} count / ${right} s`;
        }
        if (!unit) {
            return `${left} / ${right}`;
        }
        return `${left} / ${right} ${unit}`;
    }

    asText(value, fallback) {
        if (value === null || value === undefined || value === '') {
            return fallback;
        }
        return String(value);
    }
}
