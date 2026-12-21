# Upstream

Copied from neo-stk/neodesk, `neodesk-server/pdfdoc` (with `pdftest` and the gzipped fonts and
their licence texts in `fonts/`), at commit 48f6d3f3d.

## What changed

- `Table` writes a table of columns with weights, numbers at the column's end, headers that
  repeat on every page, and rows that are never split over pages; the reports' PDFs use it.
- `Options.Landscape` turns the paper on its side for wide tables.
- The document's producer is NeoPBX.
- Import paths of the tests point at this module.
