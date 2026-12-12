/**
 * A phone system for the fax printer's tests where no test stack runs (the
 * Windows and macOS runners), and a second system next to the stack on
 * Linux. It answers what the app asks (health, sign-in state, fax boxes
 * and limits, the send route and a sent fax's state) and keeps every fax it gets, with its pages
 * read back. GET /__test/faxes lists them; POST /__test/signed-in?on=0
 * signs the person out.
 *
 * Its /phone page stands in for the web caller's fax sender (on Linux the
 * tests drive the real one against the test stack): it listens for
 * printouts through the app's bridge as the web caller does, opens a
 * sender with them ("New fax", To, "Send 2 pages", Cancel), offers the
 * ones that waited with "Open" and "Discard", adds the next with "Add its
 * pages to this fax", and sends the pages with POST /api/faxes. Cancel lets
 * the printouts wait again, as the web caller's sender does.
 *
 *   node e2e/fake-pbx.ts --port=18700
 */

import http from 'node:http';
import type { AddressInfo } from 'node:net';
import { decodeMH, isBlack, readTiffPages } from './tiff-read.ts';

export interface ReceivedFax {
	id: string;
	box_id: string;
	number: string;
	note: string;
	bytes: number;
	pages: { width: number; height: number; xres: number; yres: number; bars: number[] }[];
}

/**
 * The lengths in millimetres of the black bars a test document draws, read
 * at a height: the longest run of black on the rows around it.
 */
export function barsOf(page: { width: number; height: number; bits: Uint8Array; stride: number }, xres: number): number[] {
	const out: number[] = [];
	for (let y = 0; y < page.height; y += 4) {
		let best = 0;
		let run = 0;
		for (let x = 0; x < page.width; x++) {
			if (isBlack(page, x, y)) best = Math.max(best, ++run);
			else run = 0;
		}
		out.push(Math.round((best / xres) * 25.4));
	}
	return out;
}

/**
 * The stand-in for the web caller's fax sender: the same bridge calls
 * (onFaxPrintouts, takeFaxPrintout, faxPrintoutDone) and the same words.
 * The pages are data from the app; the page sends them as files.
 */
const PHONE_PAGE = `<!doctype html>
<meta charset="utf-8">
<title>Fernhill fake PBX</title>
<h1>Phone</h1>
<nav><a href="/phone/recent">Recent</a> <a href="/phone/fax">Fax</a></nav>
<p id="offer" hidden><span id="offer-text"></span> <button id="offer-discard">Discard</button> <button id="offer-open">Open</button></p>
<section id="sender" role="dialog" aria-label="New fax" hidden>
	<ol id="files" aria-label="Documents"></ol>
	<p id="more" hidden><span id="more-text"></span> <button id="join">Add its pages to this fax</button></p>
	<label>To <input id="to" placeholder="Fax number or name"></label>
	<button id="send"></button> <button id="cancel">Cancel</button>
</section>
<script>
const b = window.neopbxDesktop;
const $ = (id) => document.getElementById(id);
const n = (count, one, other) => count + ' ' + (count === 1 ? one : other);
let held = [];
let files = [];
let waiting = 0;
let since = '';
function draw() {
	$('sender').hidden = !held.length;
	$('files').replaceChildren(...files.map((f) => Object.assign(document.createElement('li'), { textContent: f.name + ', ' + n(f.pages, 'page', 'pages') })));
	$('send').textContent = 'Send ' + n(files.reduce((x, f) => x + f.pages, 0), 'page', 'pages');
	$('more').hidden = !held.length || !waiting;
	$('more-text').textContent = n(waiting, 'more printout waiting', 'more printouts waiting');
	$('offer').hidden = !!held.length || !waiting;
	$('offer-text').textContent = n(waiting, 'printout', 'printouts') + ' waiting since ' + (since ? new Date(since).toLocaleTimeString() : '');
}
async function take() {
	const p = await b.takeFaxPrintout();
	if (p) {
		held.push(p.id);
		files.push(p);
		waiting = Math.max(0, waiting - 1);
	}
	draw();
}
if (b && typeof b.onFaxPrintouts === 'function') {
	b.onFaxPrintouts((e) => {
		waiting = e.waiting;
		since = e.since;
		if (e.open) {
			held = [e.open.id];
			files = [e.open];
		}
		draw();
	});
}
$('offer-open').onclick = take;
$('offer-discard').onclick = async () => {
	if (await b.discardFaxPrintouts()) waiting = 0;
	draw();
};
$('join').onclick = take;
$('cancel').onclick = () => {
	b.faxPrintoutDone(held, { sent: false });
	held = [];
	files = [];
	draw();
};
$('send').onclick = async () => {
	const st = await (await fetch('/api/auth/state')).json();
	const form = new FormData();
	form.set('box_id', '7');
	form.set('number', $('to').value.replace(/[^0-9+]/g, ''));
	for (const f of files) form.append('file', new File([f.file], f.name + '.tif', { type: 'image/tiff' }));
	const r = await fetch('/api/faxes', { method: 'POST', headers: { 'X-CSRF-Token': st.data.csrf_token }, body: form });
	const fax = (await r.json()).data;
	b.faxPrintoutDone(held, { sent: true, faxId: fax.id });
	held = [];
	files = [];
	draw();
};
draw();
</script>`;

export function startFakePbx(port = 0): Promise<{ server: http.Server; url: string; faxes: ReceivedFax[]; state: { signedIn: boolean } }> {
	const faxes: ReceivedFax[] = [];
	const state = { signedIn: true };
	const json = (res: http.ServerResponse, status: number, body: unknown) => {
		res.writeHead(status, { 'Content-Type': 'application/json', 'Cache-Control': 'no-store' });
		res.end(JSON.stringify(body));
	};
	const ok = (res: http.ServerResponse, data: unknown, status = 200) => json(res, status, { success: true, data });
	const server = http.createServer((req, res) => {
		const url = new URL(req.url ?? '/', 'http://127.0.0.1');
		const chunks: Buffer[] = [];
		req.on('data', (c: Buffer) => chunks.push(c));
		req.on('end', () => {
			void (async () => {
				const p = url.pathname;
				if (p === '/api/health') return ok(res, { product: 'neopbx', version: '0.0.0', status: 'ok' });
				if (p === '/phone' || p === '/' || p.startsWith('/phone/')) {
					res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
					res.end(state.signedIn ? PHONE_PAGE : '<!doctype html><title>Fernhill fake PBX</title><h1>Sign in</h1>');
					return;
				}
				if (p === '/__test/faxes') return ok(res, faxes);
				if (p === '/__test/signed-in' && req.method === 'POST') {
					state.signedIn = url.searchParams.get('on') !== '0';
					return ok(res, state);
				}
				if (p === '/api/auth/state')
					return ok(res, { setup_needed: false, signed_in: state.signedIn, must_enrol: false, csrf_token: 'fake-csrf-token', password_reset: false, passkey_sign_in: false, setup_code_required: false });
				if (!state.signedIn && p.startsWith('/api/')) return json(res, 401, { success: false, error: 'Sign in first.', code: 'unauthenticated' });
				if (p === '/api/me/status') return ok(res, { extension_id: '', status: 'available', names: { custom_1: 'One', custom_2: 'Two' } });
				if (p === '/api/fax/boxes')
					return ok(res, { items: [{ id: '7', name: 'Fernhill office fax', fax_number: '+493023125009' }], total: 1, limit: 500, offset: 0 });
				if (p === '/api/fax/limits') return ok(res, { max_upload_bytes: 20 * 1024 * 1024, max_pages: 50, pdf: true, types: ['pdf'], cover_placeholders: [] });
				if (p === '/api/phonebook')
					return ok(res, { items: [{ id: '1', display_name: 'Hotel am See', first_name: '', last_name: '', company: 'Hotel am See', numbers: [{ kind: 'fax', number: '+493023125941' }] }], total: 1 });
				if (p === '/api/faxes' && req.method === 'GET')
					return ok(res, { items: faxes.map((f) => ({ remote_number: f.number, remote_name: '' })).reverse(), total: faxes.length });
				if (p === '/api/faxes' && req.method === 'POST') {
					if (req.headers['x-csrf-token'] !== 'fake-csrf-token') return json(res, 403, { success: false, error: 'No token.', code: 'csrf' });
					const form = await new Request('http://x/', { method: 'POST', headers: { 'Content-Type': String(req.headers['content-type']) }, body: Buffer.concat(chunks) }).formData();
					// The documents in their order, as the server takes them
					const files = form.getAll('file').filter((x): x is File => typeof x !== 'string');
					const tifs = await Promise.all(files.map(async (x) => new Uint8Array(await x.arrayBuffer())));
					const pages = tifs.flatMap((tif) =>
						readTiffPages(tif).map((pg) => {
							const bits = decodeMH(pg.mh, pg.width, pg.height);
							return { width: pg.width, height: pg.height, xres: pg.xres, yres: pg.yres, bars: barsOf(bits, pg.xres) };
						})
					);
					const bytes = tifs.reduce((n, t) => n + t.length, 0);
					const f: ReceivedFax = { id: String(100 + faxes.length), box_id: String(form.get('box_id')), number: String(form.get('number')), note: String(form.get('note') ?? ''), bytes, pages };
					faxes.push(f);
					return ok(res, { id: f.id, box_id: f.box_id, status: 'queued', error: '', remote_number: f.number, pages: pages.length, attempts: 0, max_attempts: 3 }, 201);
				}
				const one = /^\/api\/faxes\/(\d+)$/.exec(p);
				if (one) {
					const f = faxes.find((x) => x.id === one[1]);
					if (!f) return json(res, 404, { success: false, error: 'No such fax.', code: 'fax_not_found' });
					return ok(res, { id: f.id, box_id: f.box_id, status: 'sent', error: '', remote_number: f.number, pages: f.pages.length, attempts: 1, max_attempts: 3 });
				}
				json(res, 404, { success: false, error: 'Not found.', code: 'not_found' });
			})().catch((e: Error) => json(res, 500, { success: false, error: e.message, code: 'internal' }));
		});
	});
	return new Promise((resolve) => {
		server.listen(port, '127.0.0.1', () => {
			resolve({ server, url: `http://127.0.0.1:${(server.address() as AddressInfo).port}`, faxes, state });
		});
	});
}

// Run on its own: node e2e/fake-pbx.ts --port=18700
if (process.argv[1] && /fake-pbx\.ts$/.test(process.argv[1])) {
	const port = Number(process.argv.find((a) => a.startsWith('--port='))?.slice(7) ?? '0');
	void startFakePbx(port).then((f) => console.log(JSON.stringify({ url: f.url })));
}
