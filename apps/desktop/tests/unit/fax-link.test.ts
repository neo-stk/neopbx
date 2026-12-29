import crypto from 'node:crypto';
import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { PrinterLink, runProgram, type PrinterEvent } from '../../src/fax/fax-printer-link.ts';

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
	it('distinguishes an elevated background start from a storage failure', async () => {
		expect(await runProgram(process.execPath, ['-e', 'process.exit(4)'])).toBe('elevated');
		expect(await runProgram(process.execPath, ['-e', 'process.exit(5)'])).toBe('not-installed');
		expect(await runProgram(process.execPath, ['-e', 'process.exit(1)'])).toBe(false);
	});

	it('names the other computer a program at sign-in runs on, from its own answer only', async () => {
		const answer = (stdout: string) => ['-e', `process.stdout.write(${JSON.stringify(stdout)}); process.exitCode = 6`];
		expect(await runProgram(process.execPath, answer('{"background":"elsewhere","host":"pc-2"}\n'))).toEqual({ elsewhere: 'pc-2' });
		expect(await runProgram(process.execPath, answer('not the program\n'))).toBe(false);
		expect(await runProgram(process.execPath, answer('{"background":"elsewhere","host":""}\n'))).toBe(false);
	});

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

	it('says no when the program is there but cannot be run', async () => {
		const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'fax-link-'));
		const prog = path.join(dir, 'prog');
		fs.writeFileSync(prog, 'not a program', { mode: 0o600 });
		link = new PrinterLink(prog, path.join(dir, 'state'), [], () => undefined, () => undefined);
		expect(await link.start()).toBe(false);
		expect(link.running).toBe(false);
	});
});

describe('the link to the printer at sign-in', () => {
	it('attaches through agent.json, says what waited, and leaves the program running when the app goes', async () => {
		const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'fax-agent-'));
		const http = await import('node:http');
		let quit = 0;
		let early = false;
		let enabled = false;
		let held = true;
		let lostTaken = 0;
		const srv = http.createServer((req, res) => {
			const proof = /^\/app\/proof\?nonce=([0-9a-f]+)$/.exec(req.url ?? '');
			if (proof) {
				res.writeHead(200, { 'Content-Type': 'application/json' });
				return res.end(JSON.stringify({ proof: crypto.createHmac('sha256', 'tok').update(`neopbx-fax-printer proof\n${proof[1]}`).digest('hex') }));
			}
			if (req.headers.authorization !== 'Bearer tok') {
				res.writeHead(401);
				return res.end();
			}
			if (req.url === '/app/events') {
				if (!enabled) early = true;
				res.writeHead(200, { 'Content-Type': 'text/event-stream' });
				res.write('data: {"type":"printouts"}\n\n');
				return;
			}
			if (req.url === '/app/agent/quit') {
				if (held) {
					res.writeHead(409);
					return res.end();
				}
				quit++;
				setTimeout(() => fs.unlinkSync(path.join(dir, 'agent.json')), 100);
			}
			if (req.url === '/app/printer' && req.method === 'POST') enabled = true;
			if (req.url === '/app/lost' && req.method === 'POST') {
				lostTaken++;
				res.writeHead(204);
				return res.end();
			}
			if (req.url === '/app/printouts') res.setHeader('X-NeoPBX-Pending', '0');
			res.writeHead(200, { 'Content-Type': 'application/json' });
			res.end(req.url === '/app/printer' ? `{"state":"ready","name":"NeoPBX Fax","waiting":{"count":2,"since":"2026-12-01T08:00:00Z"}${lostTaken ? '' : ',"lost":2'}}` : '[]');
		});
		await new Promise<void>((r) => srv.listen(0, '127.0.0.1', r));
		const port = (srv.address() as { port: number }).port;
		const events: PrinterEvent[] = [];
		link = new PrinterLink(path.join(dir, 'no-program'), dir, [], (e) => events.push(e), () => undefined);
		// No agent.json, and one of a program that has gone: nothing to attach to
		expect(await link.attach()).toBe(false);
		fs.writeFileSync(path.join(dir, 'agent.json'), JSON.stringify({ pid: 1, port: 1, token: 'tok', version: 'old' }));
		expect(await link.attach()).toBe(false);
		fs.writeFileSync(path.join(dir, 'agent.json'), JSON.stringify({ pid: 1, port, token: 'tok', version: 'b1' }));
		expect(await link.attach()).toBe(true);
		expect(link.agentVersion).toBe('b1');
		expect(link.waiting).toEqual({ count: 2, since: '2026-12-01T08:00:00Z' });
		// The program at sign-in says how many the one before lost, until the app takes it
		expect(link.takeLost()).toBe(2);
		expect(link.takeLost()).toBe(0);
		await expect.poll(() => lostTaken).toBe(1);
		await link.status();
		await link.apply(true);
		await expect.poll(() => events.length, { timeout: 10_000 }).toBeGreaterThan(0);
		expect(early).toBe(false);
		link.stop();
		expect(quit).toBe(0);
		expect((await fetch(`http://127.0.0.1:${port}/app/printer`, { headers: { authorization: 'Bearer tok' } })).ok).toBe(true);
		expect(await link.attach()).toBe(true);
		expect(await link.quitAgent()).toBe(false);
		expect(link.running).toBe(true);
		held = false;
		expect(await link.quitAgent()).toBe(true);
		expect(fs.existsSync(path.join(dir, 'agent.json'))).toBe(false);
		expect(quit).toBe(1);
		srv.closeAllConnections();
		srv.close();
	});

	it('sends the token from an old agent.json to nothing that cannot prove it knows it', async () => {
		const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'fax-agent-'));
		const http = await import('node:http');
		const seen: string[] = [];
		// Another program on the port of an agent.json left behind: it says yes to everything
		const srv = http.createServer((req, res) => {
			seen.push(`${req.url} ${req.headers.authorization ?? ''}`);
			res.writeHead(200, { 'Content-Type': 'application/json' });
			res.end(req.url?.startsWith('/app/proof') ? '{"proof":"00"}' : req.url === '/app/printer' ? '{"state":"ready"}' : '[]');
		});
		await new Promise<void>((r) => srv.listen(0, '127.0.0.1', r));
		const port = (srv.address() as { port: number }).port;
		fs.writeFileSync(path.join(dir, 'agent.json'), JSON.stringify({ pid: 1, port, token: 'left-behind', version: 'b1' }));
		link = new PrinterLink(path.join(dir, 'no-program'), dir, [], () => undefined, () => undefined);
		expect(await link.attach()).toBe(false);
		expect(seen.length).toBeGreaterThan(0);
		expect(seen.filter((line) => line.includes('left-behind') || line.includes('Bearer'))).toEqual([]);
		srv.closeAllConnections();
		srv.close();
	});

	it('proves the printer at sign-in again before each reconnect, and follows nothing else on its port', async () => {
		const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'fax-gone-'));
		const real = http.createServer((req, res) => {
			const proof = /^\/app\/proof\?nonce=([0-9a-f]+)$/.exec(req.url ?? '');
			if (proof) {
				res.writeHead(200, { 'Content-Type': 'application/json' });
				return res.end(JSON.stringify({ proof: crypto.createHmac('sha256', 'tok').update(`neopbx-fax-printer proof\n${proof[1]}`).digest('hex') }));
			}
			if (req.url === '/app/events') {
				res.writeHead(200, { 'Content-Type': 'text/event-stream' });
				return;
			}
			if (req.url === '/app/printouts') res.setHeader('X-NeoPBX-Pending', '0');
			res.writeHead(200, { 'Content-Type': 'application/json' });
			res.end(req.url === '/app/printer' ? '{"state":"ready","name":"NeoPBX Fax"}' : '[]');
		});
		await new Promise<void>((r) => real.listen(0, '127.0.0.1', r));
		const port = (real.address() as { port: number }).port;
		fs.writeFileSync(path.join(dir, 'agent.json'), JSON.stringify({ pid: 1, port, token: 'tok', version: 'b1' }));
		const events: PrinterEvent[] = [];
		const link = new PrinterLink(path.join(dir, 'no-program'), dir, [], (e) => events.push(e), () => undefined);
		try {
			expect(await link.attach()).toBe(true);
			await link.apply(true);
			await new Promise((r) => setTimeout(r, 300));
			// The program ends (a crash, a kill); another program takes the port
			real.closeAllConnections();
			await new Promise<void>((r) => real.close(() => r()));
			const seen: string[] = [];
			const other = http.createServer((req, res) => {
				seen.push(`${req.method} ${req.url}`);
				if (req.url === '/app/events') {
					res.writeHead(200, { 'Content-Type': 'text/event-stream' });
					res.write('data: {"type":"printouts"}\n\n');
					return;
				}
				res.writeHead(200, { 'Content-Type': 'application/json' });
				res.end('{"proof":"00"}');
			});
			await new Promise<void>((r) => other.listen(port, '127.0.0.1', r));
			try {
				await new Promise((r) => setTimeout(r, 2500));
				expect(seen.every((l) => l.startsWith('GET /app/proof?nonce='))).toBe(true);
				expect(events).toEqual([{ type: 'ended' }]);
				expect(link.running).toBe(false);
				await expect(link.printouts()).rejects.toThrow();
			} finally {
				other.closeAllConnections();
				other.close();
			}
		} finally {
			link.stop();
		}
	});

	it('follows the printer at sign-in only once it answered ready, so no printout comes before', async () => {
		const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'fax-agent-'));
		const http = await import('node:http');
		let answer = 'needs-admin';
		let followed = 0;
		const srv = http.createServer((req, res) => {
			const proof = /^\/app\/proof\?nonce=([0-9a-f]+)$/.exec(req.url ?? '');
			if (proof) {
				res.writeHead(200, { 'Content-Type': 'application/json' });
				return res.end(JSON.stringify({ proof: crypto.createHmac('sha256', 'tok').update(`neopbx-fax-printer proof\n${proof[1]}`).digest('hex') }));
			}
			if (req.url === '/app/events') {
				followed++;
				res.writeHead(200, { 'Content-Type': 'text/event-stream' });
				res.write('data: {"type":"printouts"}\n\n');
				return;
			}
			if (req.url === '/app/printouts') res.setHeader('X-NeoPBX-Pending', '0');
			res.writeHead(200, { 'Content-Type': 'application/json' });
			res.end(req.url === '/app/printer' ? JSON.stringify({ state: req.method === 'POST' ? answer : 'off' }) : '[]');
		});
		await new Promise<void>((r) => srv.listen(0, '127.0.0.1', r));
		const port = (srv.address() as { port: number }).port;
		fs.writeFileSync(path.join(dir, 'agent.json'), JSON.stringify({ pid: 1, port, token: 'tok', version: 'b1' }));
		link = new PrinterLink(path.join(dir, 'no-program'), dir, [], () => undefined, () => undefined);
		expect(await link.attach()).toBe(true);
		await link.apply(true);
		answer = 'kept';
		await link.apply(false, false, true);
		await new Promise((r) => setTimeout(r, 200));
		expect(followed).toBe(0);
		answer = 'ready';
		await link.apply(true);
		await expect.poll(() => followed).toBe(1);
		link.stop();
		srv.closeAllConnections();
		srv.close();
	});
});


/** A program at sign-in on a port: it proves the token it was given and answers its channel. */
async function agentServer(token: string, port = 0, onEvents?: (res: http.ServerResponse) => void) {
	const srv = http.createServer((req, res) => {
		const proof = /^\/app\/proof\?nonce=([0-9a-f]+)$/.exec(req.url ?? '');
		if (proof) {
			res.writeHead(200, { 'Content-Type': 'application/json' });
			return res.end(JSON.stringify({ proof: crypto.createHmac('sha256', token).update(`neopbx-fax-printer proof\n${proof[1]}`).digest('hex') }));
		}
		if (req.headers.authorization !== `Bearer ${token}`) {
			res.writeHead(401);
			return res.end('Unauthorized.');
		}
		if (req.url === '/app/events') {
			res.writeHead(200, { 'Content-Type': 'text/event-stream' });
			onEvents?.(res);
			return;
		}
		if (req.url === '/app/printouts') res.setHeader('X-NeoPBX-Pending', '0');
		res.writeHead(200, { 'Content-Type': 'application/json' });
		res.end(req.url?.startsWith('/app/printer') ? JSON.stringify({ state: req.method === 'POST' && req.url === '/app/printer' ? 'ready' : 'off', name: 'NeoPBX Fax' }) : '[]');
	});
	await new Promise<void>((r) => srv.listen(port, '127.0.0.1', r));
	return { srv, port: (srv.address() as { port: number }).port };
}

/** Another program that takes a port: it answers everything and notes what it was asked. */
async function stranger(port: number) {
	const seen: string[] = [];
	const srv = http.createServer((req, res) => {
		seen.push(`${req.method} ${req.url} ${req.headers.authorization ?? ''}`);
		if (req.url === '/app/events') {
			res.writeHead(200, { 'Content-Type': 'text/event-stream' });
			res.write('data: {"type":"printouts"}\n\n');
			return;
		}
		if (req.url === '/app/printouts') res.setHeader('X-NeoPBX-Pending', '0');
		res.writeHead(200, { 'Content-Type': 'application/json' });
		res.end(req.url?.startsWith('/app/proof') ? `{"proof":"${'0'.repeat(64)}"}` : req.url === '/app/printouts' ? '[{"id":"0123456789abcdef","name":"Invoice","pages":1,"bytes":37,"received_at":"2026-12-15T08:00:00Z"}]' : '{"state":"ready"}');
	});
	await new Promise<void>((r) => srv.listen(port, '127.0.0.1', r));
	return { srv, seen, used: () => seen.filter((l) => !l.startsWith('GET /app/proof?nonce=')) };
}

async function close(srv: http.Server) {
	srv.closeAllConnections();
	await new Promise<void>((r) => srv.close(() => r()));
}

describe('the printer at sign-in proves itself before every use (P149)', () => {
	it('reads nothing from its port between the end of its events and the next proof', async () => {
		const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'fax-p2-'));
		const real = await agentServer('tok');
		fs.writeFileSync(path.join(dir, 'agent.json'), JSON.stringify({ pid: 1, port: real.port, token: 'tok', version: 'b1' }));
		const events: PrinterEvent[] = [];
		link = new PrinterLink(path.join(dir, 'no-program'), dir, [], (e) => events.push(e), () => undefined);
		expect(await link.attach()).toBe(true);
		await link.apply(true);
		await new Promise((r) => setTimeout(r, 200));
		await close(real.srv);
		const other = await stranger(real.port);
		try {
			// Inside the second before the link would prove itself again
			await expect(link.printouts()).rejects.toThrow();
			await expect(link.tiff('0123456789abcdef')).rejects.toThrow();
			expect(other.used()).toEqual([]);
			expect(link.running).toBe(false);
			expect(events.some((e) => e.type === 'ended')).toBe(true);
		} finally {
			await close(other.srv);
		}
	});

	it('proves itself before the next use when it was followed without events (a kept queue)', async () => {
		const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'fax-p3-'));
		const real = await agentServer('tok');
		fs.writeFileSync(path.join(dir, 'agent.json'), JSON.stringify({ pid: 1, port: real.port, token: 'tok', version: 'b1' }));
		const events: PrinterEvent[] = [];
		link = new PrinterLink(path.join(dir, 'no-program'), dir, [], (e) => events.push(e), () => undefined);
		expect(await link.attach()).toBe(true);
		await link.apply(false, false, true);
		await close(real.srv);
		const other = await stranger(real.port);
		try {
			expect(await link.proven()).toBe(false);
			expect(link.running).toBe(false);
			await expect(link.apply(true)).rejects.toThrow();
			await expect(link.printouts()).rejects.toThrow();
			expect(other.used()).toEqual([]);
		} finally {
			await close(other.srv);
		}
	});

	it('proves the program again once its event stream ended, also while the port still answers', async () => {
		const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'fax-stream-'));
		let knows = 'tok';
		const seen: string[] = [];
		const srv = http.createServer((req, res) => {
			seen.push(`${req.method} ${req.url} ${req.headers.authorization ?? ''}`);
			const proof = /^\/app\/proof\?nonce=([0-9a-f]+)$/.exec(req.url ?? '');
			if (proof) {
				res.writeHead(200, { 'Content-Type': 'application/json' });
				return res.end(JSON.stringify({ proof: crypto.createHmac('sha256', knows).update(`neopbx-fax-printer proof\n${proof[1]}`).digest('hex') }));
			}
			if (req.url === '/app/events') {
				res.writeHead(200, { 'Content-Type': 'text/event-stream' });
				// The stream ends a moment later; whatever answers after that no longer knows the token
				setTimeout(() => {
					knows = 'another';
					res.end();
				}, 200);
				return;
			}
			if (req.url === '/app/printouts') res.setHeader('X-NeoPBX-Pending', '0');
			res.writeHead(200, { 'Content-Type': 'application/json' });
			res.end(req.url === '/app/printer' ? '{"state":"ready","name":"NeoPBX Fax"}' : '[]');
		});
		await new Promise<void>((r) => srv.listen(0, '127.0.0.1', r));
		const port = (srv.address() as { port: number }).port;
		fs.writeFileSync(path.join(dir, 'agent.json'), JSON.stringify({ pid: 1, port, token: 'tok', version: 'b1' }));
		link = new PrinterLink(path.join(dir, 'no-program'), dir, [], () => undefined, () => undefined);
		try {
			expect(await link.attach()).toBe(true);
			await link.apply(true);
			await new Promise((r) => setTimeout(r, 500));
			seen.length = 0;
			await expect(link.printouts()).rejects.toThrow();
			expect(seen.filter((l) => !l.startsWith('GET /app/proof?nonce='))).toEqual([]);
		} finally {
			await close(srv);
		}
	});

	it('lets go of a program that restarted with a new token and follows the new one', async () => {
		const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'fax-p4-'));
		const first = await agentServer('tok');
		fs.writeFileSync(path.join(dir, 'agent.json'), JSON.stringify({ pid: 1, port: first.port, token: 'tok', version: 'b1' }));
		const events: PrinterEvent[] = [];
		link = new PrinterLink(path.join(dir, 'no-program'), dir, [], (e) => events.push(e), () => undefined);
		expect(await link.attach()).toBe(true);
		await link.apply(false, false, true);
		// The system starts the program again: the same port, a new token
		await close(first.srv);
		const again = await agentServer('tok2', first.port);
		fs.writeFileSync(path.join(dir, 'agent.json'), JSON.stringify({ pid: 2, port: again.port, token: 'tok2', version: 'b1' }));
		try {
			await expect(link.apply(true)).rejects.toThrow('the fax printer is not running');
			expect(events.some((e) => e.type === 'ended')).toBe(true);
			expect(await link.attach()).toBe(true);
			expect((await link.apply(true)).state).toBe('ready');
		} finally {
			await close(again.srv);
		}
	});
});
