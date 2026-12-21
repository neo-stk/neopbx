# Upstream

Written new for NeoPBX after neo-stk/neodesk `neodesk-server/console/static` at commit 48f6d3f3d.

Kept: the files folder embedded with all:, the times from embedfs, and a folder on disk for development (NEOPBX_STATIC_DIR).

New: the folder holds only lang/ and themes/, which other parts fill; files/.gitkeep keeps the embed working while both are empty, and Sub gives an empty tree for a folder that does not exist.

