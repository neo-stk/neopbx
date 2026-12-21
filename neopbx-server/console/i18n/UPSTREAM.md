# Upstream

Written new for NeoPBX after neo-stk/neodesk `neodesk-server/console/i18n` at commit 48f6d3f3d.

NeoDesk's package emulates JavaScript values so its answers match the Node console byte for byte, and serves the translations page with uploads. Kept: the language files' shape (nested objects, a meta object, {name} placeholders, plural forms after #), the order account, cookie, Accept-Language with the regional mapping of zh and no, the strings endpoint's revision, and English as the fallback.

New: Go JSON, the 26 NeoPBX languages without Hebrew, plural forms picked by CLDR rules from package humanize (humanize.PluralCategory was added for this), and no ?lang= or upload handling.

