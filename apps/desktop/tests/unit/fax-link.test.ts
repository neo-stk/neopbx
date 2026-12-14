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
let reads = 0;
const srv = http.createServer((req, res) => {
	if (req.headers.authorization !== 'Bearer tok') { res.writeHead(401); return res.end(); }
	if (req.url === '/app/events') {
		res.writeHead(200, { 'Content-Type': 'text/event-stream' });
		res.write('data: {"type":"printouts"}\\n\\n');
		return;
	}
	if (req.url === '/app/printouts') {
		if (reads++ === 0) res.writeHead(503);
		else res.setHeader('X-NeoPBX-Pending', '2');
		return res.end('[]');
	}
	if (req.url === '/app/quit' && req.method === 'POST') {
		let body = '';
		req.on('data', chunk => body += chunk);
		req.on('end', () => {
			const { action } = JSON.parse(body);
			if (action === 'pause') return res.end('{"pending":2,"listed":1}');
			if (action === 'resume') return res.end('{}');
			res.writeHead(409);
			res.end('{"pending":0,"listed":0}');
		});
		return;
	}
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
	// The program before this one ended with two printouts held
	const lost = secret ? 2 : undefined;
	srv.listen(0, '127.0.0.1', () => console.log(JSON.stringify({ port: srv.address().port, token: 'tok', registered: !!secret, waiting, lost })));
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
		expect(link.takeLost()).toBe(0);
		expect((await link.status()).state).toBe('ready');
		await expect.poll(() => events.length, { timeout: 10_000 }).toBeGreaterThan(0);
		expect(events[0]).toEqual({ type: 'printouts' });
		link.stop();
		saved = 'saved';
		expect(await link.start()).toBe(true);
		expect(link.registered).toBe(true);
		expect(link.waiting).toEqual({ count: 2, since: '2026-12-10T09:00:00Z' });
		// Said once: the count is the app's to show, not again at the next read
		expect(link.takeLost()).toBe(2);
		expect(link.takeLost()).toBe(0);
		expect(await link.apply(false, false, true)).toEqual({ state: 'kept' });
		await expect(link.printouts()).rejects.toThrow();
		expect(await link.printouts()).toEqual([]);
		expect(link.pending).toBe(2);
		expect(await link.quit('pause')).toEqual({ pending: 2, listed: 1 });
		await expect(link.quit('resume')).rejects.toThrow();
		await expect(link.quit('discard')).rejects.toThrow();
		expect(await link.apply(true)).toEqual({ state: 'ready', secret_changed: true, secret: 'replacement', waiting: { count: 0 } });
		expect(await link.apply(false, true)).toEqual({ state: 'off', secret_changed: true });
		await expect.poll(() => events.length, { timeout: 10_000 }).toBeGreaterThan(1);
	});
});
