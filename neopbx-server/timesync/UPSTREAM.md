# Upstream

Copied from neo-stk/neodesk, `neodesk-server/timesync`, at commit 48f6d3f3d.

## What changed

- The billing parts are gone: RequireSync, AllowsBilling, NowUTC and the require_sync_for_billing field.
- The status is no longer written to NeoDesk's database; Config.OnStatus gets each status instead.
- DefaultServers names the NTP servers asked without a setting.
- The persisted-config key, which belonged to NeoDesk's console, is gone.
- A test that OnStatus gets the status was added.
