// @vitest-environment node
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import { KeptSocket } from '#lib/softphone/keptsocket.ts';

/**
 * The web caller's socket for JsSIP (#2356) against a fake WebSocket: a
 * restart (4012) and a renewal (4010) stay hidden from JsSIP for the
 * keeper's 30 seconds, what JsSIP sends meanwhile waits and goes out after
 * the REGISTER in the order hang-ups, answers, the rest, and anything else
 * is a real disconnect for JsSIP.
 */

class FakeWS {
	static all: FakeWS[] = [];
	readonly CONNECTING = 0;
	readonly OPEN = 1;
	readonly CLOSING = 2;
	readonly CLOSED = 3;
	readyState = 0;
	binaryType = 'blob';
	sent: string[] = [];
	closedWith: number | null = null;
	onopen: ((e: Event) => void) | null = null;
	onclose: ((e: CloseEvent) => void) | null = null;
	onmessage: ((e: MessageEvent) => void) | null = null;
	onerror: ((e: Event) => void) | null = null;
	constructor(
		readonly url: string,
		readonly protocol: string
	) {
		FakeWS.all.push(this);
	}
	send(text: string) {
		this.sent.push(text);
	}
	close(code?: number) {
		this.closedWith = code ?? 1005;
		this.readyState = 3;
	}
	open() {
		this.readyState = 1;
		this.onopen?.(new Event('open'));
	}
	/** The other side closes, or the attempt fails (1006 before it opened). */
	gone(code: number) {
		this.readyState = 3;
		this.onclose?.({ code } as CloseEvent);
	}
	receive(text: string) {
		this.onmessage?.({ data: text } as MessageEvent);
	}
}

const last = () => FakeWS.all[FakeWS.all.length - 1]!;
/** The first line of each message sent on a socket. */
const lines = (ws: FakeWS) => ws.sent.map((t) => t.split('\r\n')[0]);

function request(method: string, branch: string, cseq = method) {
	return `${method} sip:202@pbx.example.com SIP/2.0\r\nVia: SIP/2.0/WSS x.invalid;branch=${branch}\r\nCSeq: 1 ${cseq}\r\n\r\n`;
}
function response(status: number, branch: string, method: string) {
	return `SIP/2.0 ${status} Something\r\nVia: SIP/2.0/WSS x.invalid;branch=${branch}\r\nCSeq: 1 ${method}\r\n\r\n`;
}

/** JsSIP's side: what the socket told it. */
interface Told {
	connects: number;
	disconnects: (number | undefined)[];
	data: string[];
}

let told: Told;
let events: string[];

function socket(): KeptSocket {
	const s = new KeptSocket('wss://pbx.example.com/ws/sip?device=web1', {
		WebSocket: FakeWS as unknown as typeof WebSocket
	});
	s.onconnect = () => told.connects++;
	s.ondisconnect = (_error, code) => told.disconnects.push(code);
	s.ondata = (d) => told.data.push(String(d));
	s.on('reopened', () => events.push('reopened'));
	s.on('hiddenClose', (code) => events.push(`hidden ${code}`));
	return s;
}

/** A socket JsSIP connected and registered on. */
function up(): KeptSocket {
	const s = socket();
	s.connect();
	last().open();
	s.release();
	return s;
}

beforeEach(() => {
	vi.useFakeTimers();
	FakeWS.all = [];
	told = { connects: 0, disconnects: [], data: [] };
	events = [];
});

afterEach(() => {
	vi.useRealTimers();
});

describe('a restart the SIP keeper holds (4012)', () => {
	test('stays hidden from JsSIP, and what it sends waits for the new socket and its REGISTER', async () => {
		const s = up();
		const first = last();
		first.gone(4012);
		expect(told.disconnects).toEqual([]);
		expect(s.isConnected()).toBe(true);
		expect(events).toEqual(['hidden 4012']);

		// JsSIP sends as if nothing happened: a re-INVITE, a BYE, a refusal, an answer, an ACK
		expect(s.send(request('INVITE', 'b-reinvite'))).toBe(true);
		expect(s.send(request('BYE', 'b-bye'))).toBe(true);
		expect(s.send(response(486, 'b-in2', 'INVITE'))).toBe(true);
		expect(s.send(response(200, 'b-in1', 'INVITE'))).toBe(true);
		// JsSIP sends its 2xx again until the ACK: it waits once
		expect(s.send(response(200, 'b-in1', 'INVITE'))).toBe(true);
		expect(s.send(request('ACK', 'b-ack'))).toBe(true);
		expect(s.send(request('CANCEL', 'b-out', 'CANCEL'))).toBe(true);
		// JsSIP's refresh of the registration, open when the socket went
		expect(s.send(request('REGISTER', 'b-reg-old'))).toBe(true);
		expect(s.send(request('REGISTER', 'b-reg-open'))).toBe(true);
		expect(s.waitingHangups).toBe(3);

		// The new socket comes half a second later
		await vi.advanceTimersByTimeAsync(500);
		const second = last();
		expect(second).not.toBe(first);
		second.open();
		expect(events).toEqual(['hidden 4012', 'reopened']);
		expect(told.connects).toBe(1);
		// Only JsSIP's newest REGISTER goes out before its answer
		expect(second.sent).toEqual([request('REGISTER', 'b-reg-open')]);
		s.release();
		expect(lines(second).slice(1)).toEqual([
			'BYE sip:202@pbx.example.com SIP/2.0',
			'SIP/2.0 486 Something',
			'CANCEL sip:202@pbx.example.com SIP/2.0',
			'SIP/2.0 200 Something',
			'INVITE sip:202@pbx.example.com SIP/2.0',
			'ACK sip:202@pbx.example.com SIP/2.0'
		]);
		expect(s.waitingHangups).toBe(0);
		// Afterwards messages go straight out
		s.send(request('INFO', 'b-info'));
		expect(lines(second)).toHaveLength(8);
	});

	test('what waits goes out without the REGISTER answer after three seconds', async () => {
		const s = up();
		last().gone(4012);
		s.send(request('BYE', 'b-bye'));
		await vi.advanceTimersByTimeAsync(500);
		last().open();
		expect(last().sent).toEqual([]);
		await vi.advanceTimersByTimeAsync(3000);
		expect(lines(last())).toEqual(['BYE sip:202@pbx.example.com SIP/2.0']);
	});

	test('a BYE or INVITE without an answer on the socket that went is sent again first; answered ones are not', async () => {
		const s = up();
		const first = last();
		s.send(request('BYE', 'b-bye-lost'));
		s.send(request('BYE', 'b-bye-done'));
		s.send(request('INVITE', 'b-inv-lost'));
		s.send(request('INVITE', 'b-inv-trying'));
		s.send(request('OPTIONS', 'b-opt'));
		first.receive(response(200, 'b-bye-done', 'BYE'));
		first.receive(response(100, 'b-inv-trying', 'INVITE'));
		expect(told.data).toHaveLength(2);
		first.gone(4012);
		await vi.advanceTimersByTimeAsync(500);
		last().open();
		s.release();
		expect(last().sent).toEqual([request('BYE', 'b-bye-lost'), request('INVITE', 'b-inv-lost')]);
	});

	test('a socket that keeps failing is tried every half second, still hidden', async () => {
		const s = up();
		last().gone(4012);
		for (let i = 0; i < 10; i++) {
			await vi.advanceTimersByTimeAsync(500);
			last().gone(1006);
		}
		expect(FakeWS.all).toHaveLength(11);
		expect(told.disconnects).toEqual([]);
		expect(s.isConnected()).toBe(true);
	});

	test('past the window (28 s, inside the keeper’s 30) JsSIP is told; hang-ups still wait and go out on its next socket', async () => {
		const s = up();
		last().gone(4012);
		s.send(request('BYE', 'b-bye'));
		s.send(request('INVITE', 'b-reinvite'));
		expect(s.waitingHangups).toBe(1);
		await vi.advanceTimersByTimeAsync(27_500);
		expect(told.disconnects).toEqual([]);
		await vi.advanceTimersByTimeAsync(500);
		expect(told.disconnects).toEqual([1006]);
		expect(s.isConnected()).toBe(false);
		expect(s.waitingHangups).toBe(1);
		// Nothing is tried until JsSIP connects again (its own pause)
		const sockets = FakeWS.all.length;
		await vi.advanceTimersByTimeAsync(5000);
		expect(FakeWS.all).toHaveLength(sockets);
		// The adapter's reconnect goes through JsSIP's Transport: disconnect, then connect
		s.disconnect();
		expect(s.waitingHangups).toBe(1);
		s.connect();
		last().open();
		expect(told.connects).toBe(2);
		expect(last().sent).toEqual([]);
		s.release();
		expect(last().sent).toEqual([request('BYE', 'b-bye')]);
	});
});

describe('a renewal the web caller asks for', () => {
	test('says 4014 when the page leaves', () => {
		up().leave();
		expect(last().closedWith).toBe(4014);
	});

	test('closes with 4010 and opens a new socket at once, without telling JsSIP', () => {
		const s = up();
		const first = last();
		s.send(request('BYE', 'b-bye'));
		expect(s.renew()).toBe(true);
		expect(first.closedWith).toBe(4010);
		expect(events).toEqual(['hidden 4010']);
		const second = last();
		expect(second).not.toBe(first);
		second.open();
		s.release();
		// The BYE had no answer on the old socket: it goes out again
		expect(second.sent).toEqual([request('BYE', 'b-bye')]);
		expect(told.disconnects).toEqual([]);
		expect(told.connects).toBe(1);
	});

	test('on a socket that closes already sends what had no answer again and tries until one opens', () => {
		const s = up();
		s.send(request('BYE', 'b-bye'));
		// The close frame came, its event did not yet
		last().readyState = 2;
		expect(s.renew()).toBe(true);
		const tries = FakeWS.all.length;
		last().gone(1006);
		vi.advanceTimersByTime(5000);
		expect(FakeWS.all.length).toBeGreaterThan(tries);
		last().open();
		s.release();
		expect(last().sent).toEqual([request('BYE', 'b-bye')]);
		expect(told.disconnects).toEqual([]);
	});

	test('is refused while JsSIP knows the socket gone', () => {
		const s = up();
		last().gone(1006);
		expect(s.renew()).toBe(false);
	});
});

describe('every other close', () => {
	test('a socket that breaks without 4012 is a disconnect for JsSIP at once', () => {
		const s = up();
		s.send(request('INVITE', 'b-reinvite'));
		last().gone(1006);
		expect(told.disconnects).toEqual([1006]);
		expect(s.isConnected()).toBe(false);
		expect(s.send(request('INFO', 'b-info'))).toBe(false);
		// JsSIP connects again after its own pause; nothing reconnects by itself
		expect(FakeWS.all).toHaveLength(1);
	});

	test('a fatal close is passed on with its code, and nothing reconnects', async () => {
		up();
		last().gone(4401);
		expect(told.disconnects).toEqual([4401]);
		await vi.advanceTimersByTimeAsync(60_000);
		expect(FakeWS.all).toHaveLength(1);
	});

	test('a first attempt that fails is a disconnect for JsSIP, as with its own socket', () => {
		const s = socket();
		s.connect();
		last().gone(1006);
		expect(told.disconnects).toEqual([1006]);
		expect(told.connects).toBe(0);
	});

	test('counts the tries that did not open, until one does', () => {
		const s = socket();
		s.connect();
		last().gone(1006);
		s.connect();
		s.disconnect(); // dropped while it was connecting
		expect(s.failedTries).toBe(2);
		s.connect();
		last().open();
		expect(s.failedTries).toBe(0);
	});
});

describe('what waits', () => {
	test('a request answered on the new socket before it went out again stays answered (review 104)', async () => {
		for (const method of ['INVITE', 'BYE']) {
			FakeWS.all = [];
			const s = up();
			const first = last();
			s.send(request(method, 'b-' + method));
			first.gone(4012);
			await vi.advanceTimersByTimeAsync(500);
			const second = last();
			second.open();
			// The keeper hands over what Asterisk sent while the browser was away
			if (method === 'INVITE') second.receive(response(100, 'b-INVITE', 'INVITE'));
			second.receive(response(200, 'b-' + method, method));
			expect(s.waitingHangups).toBe(0);
			s.release();
			expect(second.sent, method).toEqual([]);
		}
	});

	test('a REGISTER sent after the new socket opened goes out before what waits', async () => {
		const s = up();
		last().gone(4012);
		s.send(request('BYE', 'b-bye'));
		await vi.advanceTimersByTimeAsync(500);
		const second = last();
		second.open();
		// What the adapter does on reopened: JsSIP had no REGISTER open
		s.send(request('REGISTER', 'b-reg'));
		expect(second.sent).toEqual([request('REGISTER', 'b-reg')]);
		s.release();
		expect(second.sent).toEqual([request('REGISTER', 'b-reg'), request('BYE', 'b-bye')]);
	});

	test('a refusal written as the socket closes goes out again until its ACK comes', async () => {
		const s = up();
		const first = last();
		s.send(response(603, 'b-ring', 'INVITE'));
		s.send(response(486, 'b-acked', 'INVITE'));
		first.receive(request('ACK', 'b-acked'));
		first.gone(4012);
		await vi.advanceTimersByTimeAsync(500);
		last().open();
		s.release();
		expect(last().sent).toEqual([response(603, 'b-ring', 'INVITE')]);
	});
});

describe('a CANCEL and its INVITE share the Via branch', () => {
	test('a 200 to the INVITE while its CANCEL waits ends both: the CANCEL does not go out', async () => {
		const s = up();
		const first = last();
		s.send(request('INVITE', 'b-call'));
		first.receive(response(180, 'b-call', 'INVITE'));
		first.gone(4012);
		// The person hangs up while the server is away
		s.send(request('CANCEL', 'b-call', 'CANCEL'));
		await vi.advanceTimersByTimeAsync(500);
		const second = last();
		second.open();
		// The callee answered meanwhile: the keeper hands the 200 over
		second.receive(response(200, 'b-call', 'INVITE'));
		expect(told.data.at(-1)).toBe(response(200, 'b-call', 'INVITE'));
		expect(s.waitingHangups).toBe(0);
		s.release();
		expect(second.sent).toEqual([]);
	});

	test('a 200 to the CANCEL while its INVITE waits ends both: the INVITE does not go out again', async () => {
		const s = up();
		const first = last();
		s.send(request('INVITE', 'b-call'));
		first.gone(4012);
		s.send(request('CANCEL', 'b-call', 'CANCEL'));
		await vi.advanceTimersByTimeAsync(500);
		const second = last();
		second.open();
		// Asterisk had the INVITE: it answers the CANCEL, then the INVITE with 487
		second.receive(response(200, 'b-call', 'CANCEL'));
		expect(s.waitingHangups).toBe(0);
		s.release();
		expect(second.sent).toEqual([]);
	});
});

describe('a move to another SIP keeper (4013)', () => {
	test('stays hidden from JsSIP, and the new socket opens at once and registers first', async () => {
		const s = up();
		const first = last();
		first.gone(4013);
		expect(told.disconnects).toEqual([]);
		expect(s.isConnected()).toBe(true);
		expect(events).toEqual(['hidden 4013']);
		s.send(request('REGISTER', 'b-reg'));
		s.send(request('OPTIONS', 'b-opt'));
		await vi.advanceTimersByTimeAsync(0);
		const second = last();
		expect(second).not.toBe(first);
		second.open();
		expect(events).toEqual(['hidden 4013', 'reopened']);
		expect(second.sent).toEqual([request('REGISTER', 'b-reg')]);
		s.release();
		expect(lines(second)).toEqual([
			'REGISTER sip:202@pbx.example.com SIP/2.0',
			'OPTIONS sip:202@pbx.example.com SIP/2.0'
		]);
	});

	test('a move with no socket in the window is a disconnect for JsSIP', async () => {
		const s = up();
		last().gone(4013);
		for (let t = 0; t < 28_000; t += 500) {
			if (last().readyState === 0) last().gone(1006);
			await vi.advanceTimersByTimeAsync(500);
		}
		expect(told.disconnects).toEqual([1006]);
		expect(s.isConnected()).toBe(false);
	});
});

describe('a stopped UA', () => {
	test('opens no new socket: a hidden change after the stop is a disconnect, and nothing retries', async () => {
		const s = up();
		last().gone(4012);
		s.halt();
		await vi.advanceTimersByTimeAsync(60_000);
		expect(FakeWS.all).toHaveLength(1);
		s.connect();
		expect(FakeWS.all).toHaveLength(1);
	});

	test('an open socket stays for JsSIP’s last messages; its close is no longer hidden', () => {
		const s = up();
		s.halt();
		s.send(request('BYE', 'b-bye'));
		expect(last().sent).toEqual([request('BYE', 'b-bye')]);
		last().gone(4012);
		expect(told.disconnects).toEqual([4012]);
		expect(FakeWS.all).toHaveLength(1);
	});
});

describe('an answer that comes after JsSIP dropped its INVITE (#2381)', () => {
	const invite = [
		'INVITE sip:203@pbx.example.com SIP/2.0',
		'Via: SIP/2.0/WSS x.invalid;branch=z9hG4bKcall1',
		'Max-Forwards: 69',
		'To: <sip:203@pbx.example.com>',
		'From: "Ada Lang" <sip:dev-web1@pbx.example.com>;tag=ours1',
		'Call-ID: call-1',
		'CSeq: 7 INVITE',
		'Content-Length: 0',
		'',
		''
	].join('\r\n');
	const answer = (status: number) =>
		[
			`SIP/2.0 ${status} Something`,
			'Via: SIP/2.0/WSS x.invalid;branch=z9hG4bKcall1',
			'Record-Route: <sip:10.0.0.1;lr>',
			'To: <sip:203@pbx.example.com>;tag=far1',
			'From: "Ada Lang" <sip:dev-web1@pbx.example.com>;tag=ours1',
			'Call-ID: call-1',
			'CSeq: 7 INVITE',
			'Contact: <sip:asterisk@10.0.0.1:5060>',
			'Content-Length: 0',
			'',
			''
		].join('\r\n');

	/** The INVITE rang out on a socket that went with a restart longer than the window; JsSIP connected again. */
	async function droppedOnRestart(): Promise<KeptSocket> {
		const s = up();
		s.send(invite);
		last().receive(response(180, 'z9hG4bKcall1', 'INVITE'));
		last().gone(4012);
		await vi.advanceTimersByTimeAsync(28_000);
		expect(told.disconnects).toEqual([1006]);
		s.disconnect();
		s.connect();
		last().open();
		s.release();
		told.data = [];
		return s;
	}

	test('a 200 gets its ACK and a BYE from the socket, once each, and JsSIP does not see it', async () => {
		await droppedOnRestart();
		const ws = last();
		ws.receive(answer(200));
		expect(lines(ws)).toEqual([
			'ACK sip:asterisk@10.0.0.1:5060 SIP/2.0',
			'BYE sip:asterisk@10.0.0.1:5060 SIP/2.0'
		]);
		const [ack, bye] = ws.sent;
		for (const m of [ack!, bye!]) {
			expect(m).toContain('To: <sip:203@pbx.example.com>;tag=far1');
			expect(m).toContain('From: "Ada Lang" <sip:dev-web1@pbx.example.com>;tag=ours1');
			expect(m).toContain('Call-ID: call-1');
			expect(m).toContain('Route: <sip:10.0.0.1;lr>');
			expect(m).not.toContain('branch=z9hG4bKcall1');
		}
		expect(ack).toContain('CSeq: 7 ACK');
		expect(bye).toContain('CSeq: 8 BYE');
		// The 200 again, before the ACK arrived: an ACK only
		ws.receive(answer(200));
		expect(lines(ws).slice(2)).toEqual(['ACK sip:asterisk@10.0.0.1:5060 SIP/2.0']);
		// The BYE's answer is the socket's own too
		const byeBranch = /branch=([^;\r\n]+)/.exec(bye!)![1]!;
		ws.receive(response(200, byeBranch, 'BYE'));
		expect(told.data).toEqual([]);
	});

	test('a refusal (the CANCEL came first) gets its ACK on the INVITE’s branch, no BYE', async () => {
		await droppedOnRestart();
		const ws = last();
		ws.receive(answer(487));
		expect(lines(ws)).toEqual(['ACK sip:203@pbx.example.com SIP/2.0']);
		expect(ws.sent[0]).toContain('branch=z9hG4bKcall1');
		expect(ws.sent[0]).toContain('CSeq: 7 ACK');
	});

	test('an INVITE JsSIP still holds (a restart inside the window) is left to JsSIP', async () => {
		const s = up();
		s.send(invite);
		last().gone(4012);
		await vi.advanceTimersByTimeAsync(500);
		last().open();
		s.release();
		const ws = last();
		const sent = ws.sent.length;
		ws.receive(answer(200));
		expect(ws.sent.length).toBe(sent);
		expect(told.data.at(-1)).toBe(answer(200));
	});
});
