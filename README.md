# opnsense-starlink-stats

Starlink telemetry plugin for OPNsense. A dashboard widget and status summary page for telemetry from your Starlink dish over gRPC via the bundled Go collector.


![os-starlink-stats plugin page](https://geekness.eu/sites/default/files/os-starlink-stats-opnsense-screenshot-ui2-v0.2.jpg)

![os-starlink-stats dashboard widget](https://geekness.eu/sites/default/files/os-starlink-stats-opnsense-screenshot-v0.1-resized.png)
## Plugin 

- Main dashboard widget with status, latency, loss, obstruction, throughput, and outage summary stats - stats you already view in the Starlink app
- Adds `/ui/starlink` status page summary 
- API endpoints for status + outages
- Service controls on `/ui/starlink`  for the collector (enable/disable/start/stop/restart)
- Rolling metrics + outage lifecycle in SQLite via the `starlink-cli/cmd/opnsense-collector` Go collector daemon

## Requirements

- FreeBSD builder with [OPNsense tools/plugins](https://github.com/opnsense/tools) tree 
   - Tested on FreeBSD 14.3
- OPNsense target router (amd64)
   - Note: this plugin has only been tested on OPNsense 26.1, your mileage may vary
- `go`, `rsync`, `make`, `sqlite3`
- A smile on your face

## Build package - FreeBSD builder

```bash
cd ./opnsense-starlink-stats
./scripts/build_pkg_on_freebsd.sh
```

Output package:

- `/your/path/opnsense-tools/plugins/net/starlink-stats/work/pkg/os-starlink-stats-0.3.pkg`

## Install on OPNsense

Install the latest release from the [Releases](https://github.com/snacsnoc/opnsense-starlink-stats/releases) page or compile yourself:

```bash
scp /path/to/os-starlink-stats-X.pkg admin@your-opnsense-box:/tmp
pkg add -f /tmp/os-starlink-stats-X.pkg
service configd restart
configctl starlink start
configctl starlink status
```


## Verify details pipeline

```bash
sqlite3 /var/db/starlink/starlink.db ".schema details"
sqlite3 /var/db/starlink/starlink.db "select count(*) from details;"
```

Open:

- `https://<opnsense>/ui/starlink`
or add the widget to the homepage dashboard.

## API
API paths used by UI with an authenticated OPNsense session:

- `/api/starlink/status/status`
- `/api/starlink/status/outages?hours=24`
- `/api/starlink/status/service`
- `POST /api/starlink/status/clear`
- `POST /api/starlink/status/start|stop|restart|enable|disable`
- `/api/starlink/settings/get` and `POST /api/starlink/settings/set`

Use `--addr` and `--interval` to override the config file. If you do not set these
flags, the collector reads `dish_host` and `poll_interval` from `/conf/config.xml`.
If a value is missing or invalid, it uses `192.168.100.1` and polls every 5 seconds.
The default gRPC port is `9200`.

## Diagnostics

Run the helper script from this repo on OPNsense as root to print RSS/threads/DB sizes + tables:

```bash
sh ./scripts/starlink_diag.sh
```

## License

- This plugin is licensed under BSD-2-Clause (`LICENSE`)
- `starlink-cli/` is a forked and keeps its upstream MIT license (`starlink-cli/LICENSE`)
