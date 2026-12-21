# Upstream

Written new for NeoPBX after neo-stk/neodesk `neodesk-server/console/config` at commit 48f6d3f3d.

NeoDesk's package reads the old Node console's variables with Node's parsing rules, searches install folders and carries the RustDesk API settings. Kept: the table of every variable in the package comment, on/off values read by envvar.Switch, and a saved value winning over the variable.

New: one NEOPBX_ prefix, the Settings slice that drives the table test and the env file template, errors for every value that does not read (NeoDesk fell back silently), and LoadSecret.

