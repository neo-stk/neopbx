# Upstream

Follows the pattern of neo-stk/neodesk, `neodesk-server/console/statuspush`, at commit 48f6d3f3d:
a service that reads the event bus, keeps the open sockets with the account of each, sends a
message only to the accounts that may see it, and checks every open socket's session again on a
timer.

## What changed

- Written anew for NeoPBX's live state (package `live`): calls, device registrations, trunk states,
  presence and the link to Asterisk, instead of NeoDesk's device status and panel events.
- One socket, `/ws/console-events`, instead of `/ws/device-status` and `/ws/panel-events`.
- The audience of a message is a permission in a department (or anywhere), or the person's own
  extension, checked with NeoPBX's grants; NeoDesk checks a device scope.
- The checks of an open socket also cover the console's allow list, the account's status, the
  second factor to enrol first and the end of "sign in as" (issue #85), run again at once after a
  settings change, and reload the permissions and extension, so a changed role changes what the
  socket gets.
- Messages are coalesced per thing and sent as one frame per flush, with a `resync` frame when
  too much changed at once or messages were lost. NeoDesk sends each event as it comes.
- No compatibility with the old console's bytes (`JSON.stringify` order), no remote instances, no
  device id cascade.
