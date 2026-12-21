# Upstream

Copied from neo-stk/neodesk, `neodesk-server/events`, at commit 48f6d3f3d.

## What changed

- Written anew in the shape of NeoDesk's bus (Subscribe, SubscribeBuffered, Unsubscribe, a non-blocking Publish), because NeoDesk's file holds its peer, relay and workflow event types and the cluster link.
- Event types are plain strings; only settings_changed is defined here. Parts define their own types.
- The time field is `at` (RFC 3339 UTC with milliseconds) instead of `timestamp`.
- No cluster link, no Remote flag: NeoPBX runs one process per install.
- `Payload` carries details that are more than strings (the live state of package `live`); NeoDesk has only string data.
