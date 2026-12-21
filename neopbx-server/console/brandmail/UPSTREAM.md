# Where this comes from

NeoDesk's `neodesk-server/console/brandmail` at commit 48f6d3f3d: the idea of one layout for every
mail, written as content (heading, paragraphs, facts, one button, a note, a footer) and rendered to
an HTML part and a plain-text part that say the same.

What changed:

- Written new and much smaller. NeoDesk's version reproduces the bytes of the old Node console,
  draws Outlook buttons in VML, recolours uploaded logos and carries the "Powered by" badge; none
  of that is here.
- The HTML comes from `html/template`, so every value is escaped.
- No branding settings yet: the mail shows the NeoPBX logo and name. The branding part makes them
  configurable.

`logo/logo-on-light-64h.png` is a copy of `neopbx/png/logo-on-light-64h.png` from
neo-stk/branding at commit a46653b, unchanged.
