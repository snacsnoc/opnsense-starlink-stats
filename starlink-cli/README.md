# starlink-cli

Fork of:

- https://github.com/starlink-community/starlink-cli/tree/main/cmd/basic-cli

Used by `opnsense-starlink-stats`.

`cmd/opnsense-collector` is the plugin collector used by `opnsense-starlink-stats`.

Changes in this fork:

- added `cmd/opnsense-collector`, long-running collector mode for OPNsense plugin use
- SQLite output/retention for plugin telemetry
- removed unused `cmd/basic-cli`
