# Upstream

Written new for NeoPBX after neo-stk/neodesk `neodesk-server/console/webui` at commit 48f6d3f3d.

NeoDesk's host emulates Express and send (path decoding, ranges, error pages), reads routes.json to answer 404 pages, keeps redirects from old addresses and decides sign-in redirects. Kept: the build in the binary or on disk with stable Last-Modified and ETag, a year of caching for immutable files, the page's policy from SvelteKit's meta tag (readCSP and HeaderPolicy are copied), and /api never getting the page.

New: files are served with net/http's ServeContent and an ETag of size and time, every address without an extension gets index.html, a .gz next to a file is used for clients that take gzip, and a binary without a build answers / with a page that says so.

