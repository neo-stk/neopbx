# Plugin runtime

NeoPBX runs installed WebAssembly plugins inside a separate helper process started from the `neopbx-server` binary. The helper holds no database connection, no server secrets, no network access, and no filesystem access: before any plugin code runs, it drops capabilities across all threads, sets `no_new_privs`, and installs Landlock and seccomp filters.

All active plugins currently share one helper process, so a plugin that escapes the WebAssembly runtime could reach running invocations of other plugins.

## Limits and recovery

- **Isolation:** each host call from a plugin travels over an inherited Unix socketpair to the server, bound to a server-generated per-invocation token. Host calls are capped per invocation (64), per plugin per second (200), and in concurrent frames per helper (64); exceeding in-flight limits, write deadlines, or sending a broken frame terminates the helper so a fresh process starts.
- **Resource ceilings:** memory (`RLIMIT_DATA`, shared WebAssembly linear-memory pool, Go soft memory limit, and `oom_score_adj=1000`), CPU scheduling (`nice`), module size, compile time, and call timeouts are enforced by default and scale down on small servers.
- **Emergency stop:** run `neopbx-server plugins disable` to stop the helper immediately and keep plugins disabled across restarts until `neopbx-server plugins enable` is run. Setting `NEOPBX_PLUGINS=0` disables plugins in configuration.
- **Systemd:** the shipped service unit includes `@sandbox` in `SystemCallFilter` so the helper can install seccomp and Landlock. On an older unit without `@sandbox`, plugins stay disabled (`sandbox`) while the phone system continues normally.
