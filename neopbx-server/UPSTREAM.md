# Upstream

The files of package main at this folder's top follow neo-stk/neodesk
`neodesk-server/` at commit 48f6d3f3d.

## What changed

- flags.go is copied (the on/off flag that takes every on/off value) with the module path renamed.
- main.go, subcommands.go, serve.go and ports.go are written new in the shape of NeoDesk's
  main.go, subcommands.go, ports.go and console_start.go: the env file first, a table of
  commands, a port clash check, a start order, SIGHUP reload, a graceful stop and exit status 3
  for a restart. Left out: the RustDesk signal and relay servers, the second store, the relay
  node mode, the Windows service, the updater, backups and the old-install migrations.
- cli.go follows NeoDesk's cli_cmd.go and the parts of subcommands.go that dispatch to ndcli: the
  binary started as neopbx, or as `neopbx-server cli ...`, is the command line (package pbxcli),
  and `neopbx local <command>` runs the commands of subcommands.go. Left out: the installer and
  desktop app dispatch (cli_setup.go, cli_client.go).
- Flags win over their variables here (NeoDesk let the variable win): a flag on the command line
  is the more specific choice.
- The env file gets the settings a new release adds as commented-out lines (envdefaults.go in
  NeoDesk added them as settings).
- The port check knows the ports Asterisk takes on the same machine (decision P8).
