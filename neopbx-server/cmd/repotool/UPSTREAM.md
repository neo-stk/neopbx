# Upstream

main.go, bumpversion.go and their tests were written for NeoPBX when the repository started. checkjs.go and checkjs_test.go are copied from neo-stk/neodesk `neodesk-server/cmd/repotool` at commit 48f6d3f3d, with the folder name neopbx-server; the allow list is NeoPBX's own (.github/javascript-allowlist.txt).

i18ncheck.go is written new after NeoDesk's i18ncheck.go: one system (the console's language files), en.json as the key list instead of English and Polish together, the 26 languages of package i18n, plural forms checked against their key, and an empty folder passes while the language files are not there yet. NeoDesk's JavaScript value readers (js.go) are not taken. test-shards is not taken yet: the Go tests run in one job until they take long enough to need shards.
