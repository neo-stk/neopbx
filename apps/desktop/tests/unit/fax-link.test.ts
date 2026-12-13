import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { PrinterLink, type PrinterEvent } from '../../src/fax/fax-printer-link.ts';

// A stand-in for neopbx-fax-printer: prints its first line, serves the
// app's channel with one event, and ends when its input closes
const FAKE = `
const http = require('node:http');
const readline = require('node:readline');
const srv = http.createServer((req, res) => {
	if (req.headers.authorization !== 'Bearer tok') { res.writeHead(401); return res.end(); }
	if (req.url === '/app/events') {
		res.writeHead(200, { 'Content-Type': 'text/event-stream' });
		res.write('data: {"type":"printouts"}\\n\\n');
		return;
	}
	if (req.url === '/app/printouts') { res.writeHead(503); return res.end('[]'); }
	res.writeHead(200, { 'Content-Type': 'application/json' });
	if (req.url === '/app/printer' && req.method === 'POST') {
		let body = '';
		req.on('data', chunk => body += chunk);
		req.on('end', () => {
			const request = JSON.parse(body);
			if (request.want === false && request.keep === true && request.admin === false) return res.end('{"state":"kept"}');
			if (request.want === true && request.keep === false) return res.end('{"state":"ready","secret_changed":true,"secret":"replacement","waiting":{"count":0}}');
			if (request.want === false && request.keep === false && request.admin === true) return res.end('{"state":"off","secret_changed":true}');
			res.end('{"state":"failed"}');
		});
		return;
	}
	res.end(req.url === '/app/printer' ? '{"state":"ready","name":"NeoPBX Fax"}' : '[]');
});
readline.createInterface({ input: process.stdin }).once('line', line => {
	const { secret } = JSON.parse(line);
	if (secret !== '' && secret !== 'saved') process.exit(1);
	const waiting = secret ? { count: 2, since: '2026-12-10T09:00:00Z' } : { count: 0 };
	srv.listen(0, '127.0.0.1', () => console.log(JSON.stringify({ port: srv.address().port, token: 'tok', registered: !!secret, waiting })));
});
process.stdin.on('end', () => process.exit(0));
process.stdin.resume();
`;

let link: PrinterLink | null = null;
afterEach(() => link?.stop());

describe('the link to the printer program', () => {
	it('starts the program, follows its events, and starts again after a stop', async () => {
		const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'fax-link-'));
		const script = path.join(dir, 'fake.cjs');
		fs.writeFileSync(script, FAKE);
		const prog = path.join(dir, 'prog');
		fs.writeFileSync(prog, `#!/bin/sh\nexec "${process.execPath}" "${script}"\n`, { mode: 0o755 });
		const events: PrinterEvent[] = [];
		let saved = '';
		link = new PrinterLink(prog, path.join(dir, 'state'), [], (e) => events.push(e), () => undefined, () => saved);
		// Stopped before it ever ran, as the app does while nobody is signed in
		link.stop();
		expect(await link.start()).toBe(true);
		expect(link.waiting).toEqual({ count: 0 });
		expect((await link.status()).state).toBe('ready');
		await expect.poll(() => events.length, { timeout: 10_000 }).toBeGreaterThan(0);
		expect(events[0]).toEqual({ type: 'printouts' });
		link.stop();
		saved = 'saved';
		expect(await link.start()).toBe(true);
		expect(link.registered).toBe(true);
		expect(link.waiting).toEqual({ count: 2, since: '2026-12-10T09:00:00Z' });
		expect(await link.apply(false, false, true)).toEqual({ state: 'kept' });
		await expect(link.printouts()).rejects.toThrow();
		expect(await link.apply(true)).toEqual({ state: 'ready', secret_changed: true, secret: 'replacement', waiting: { count: 0 } });
		expect(await link.apply(false, true)).toEqual({ state: 'off', secret_changed: true });
		await expect.poll(() => events.length, { timeout: 10_000 }).toBeGreaterThan(1);
	});
});
