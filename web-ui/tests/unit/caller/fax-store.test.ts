/**
 * The shared fax store's word on what can be done with a fax: the box's
 * `allowed` from the server together with the fax's state, the state alone
 * for a box without it, and the scope's answer where it gives one.
 */
import { beforeEach, describe, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { Fax } from '../../../src/lib/api/fax.ts';
import { kbit, progressOf, timeLeft, stateText } from '../../../src/lib/fax/faxes.ts';
import { faxShare } from '../../../src/lib/fax/pace.ts';
import de from '../../../../neopbx-server/console/static/files/lang/de.json';
import { formatPrefs } from '#lib/i18n/prefs.svelte.ts';
import { FaxStore } from '../../../src/lib/fax/store.svelte.ts';
import { faxCallView } from '../../../src/lib/caller/views.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => setStrings('en', 'ltr', en as unknown as Strings));

function fax(over: Partial<Fax>): Fax {
	return {
		id: '1',
		box_id: '2',
		box_name: 'Ben Schulz',
		department_id: '1',
		direction: 'in',
		status: 'received',
		remote_number: '+493023125993',
		remote_name: '',
		remote_station_id: '',
		subject: '',
		pages: 2,
		rate_bps: 14400,
		ecm: true,
		t38: true,
		error: '',
		detail: '',
		call_id: '',
		file_bytes: 1000,
		has_document: true,
		cover: false,
		attempts: 0,
		max_attempts: 3,
		next_attempt_at: null,
		sent_by: '5',
		read_at: null,
		created_at: '2026-12-11T10:00:00.000Z',
		started_at: null,
		finished_at: null,
		...over
	};
}

describe('what the fax store offers', () => {
	test('follows the state of a fax', () => {
		const store = new FaxStore({ mine: true });
		const queued = fax({ direction: 'out', status: 'queued' });
		const failed = fax({ direction: 'out', status: 'failed', error: 'busy' });
		const received = fax({ read_at: '2026-12-11T10:05:00.000Z' });
		expect(store.allows(queued, 'cancel')).toBe(true);
		expect(store.allows(queued, 'retry')).toBe(false);
		expect(store.allows(queued, 'delete')).toBe(false);
		expect(store.allows(failed, 'retry')).toBe(true);
		expect(store.allows(failed, 'cancel')).toBe(false);
		expect(store.allows(received, 'answer')).toBe(true);
		expect(store.allows(received, 'unread')).toBe(true);
		expect(store.allows(received, 'forward')).toBe(true);
		store.forward = 'off';
		expect(store.allows(received, 'forward')).toBe(false);
		// Without an extension a person reads their box but answers nothing by fax
		store.canSend = false;
		expect(store.allows(received, 'answer')).toBe(false);
		expect(store.allows(fax({ direction: 'out', status: 'sent' }), 'new_to')).toBe(false);
		// nor sends a failed fax again: the server would queue it and fail it for want of an extension
		expect(store.allows(fax({ direction: 'out', status: 'failed', error: 'busy' }), 'retry')).toBe(false);
		// A fax whose sender is gone is not offered again: the server refuses it up front (#1530)
		store.canSend = true;
		expect(
			store.allows(fax({ direction: 'out', status: 'failed', error: 'busy', sent_by: null }), 'retry')
		).toBe(false);
		expect(store.allows(fax({ direction: 'out', status: 'cancelled', sent_by: null }), 'retry')).toBe(false);
	});

	test("asks the box's allowed together with the state, and the state alone without it", () => {
		const store = new FaxStore({ mine: false });
		const allowed = {
			read: true,
			send: false,
			retry: true,
			cancel: true,
			delete: false,
			unread: true,
			forward: false,
			edit: true
		};
		// fax.edit on a colleague's own box: retry and cancel, no delete, no forward
		store.boxes = [{ id: '2', allowed } as unknown as FaxStore['boxes'][number]];
		const failed = fax({ direction: 'out', status: 'failed', error: 'busy' });
		const received = fax({ read_at: '2026-12-11T10:05:00.000Z' });
		expect(store.allows(failed, 'retry')).toBe(true);
		expect(store.allows(failed, 'delete')).toBe(false);
		expect(store.allows(received, 'forward')).toBe(false);
		expect(store.allows(received, 'unread')).toBe(true);
		// The state still has its say: a fax that went is not sent again
		expect(store.allows(fax({ direction: 'out', status: 'sent' }), 'retry')).toBe(false);
		// A box from a server without the member: the state alone
		store.boxes = [{ id: '2' } as unknown as FaxStore['boxes'][number]];
		expect(store.allows(received, 'forward')).toBe(true);
		expect(store.allows(failed, 'delete')).toBe(true);
	});

	test("offers Send again as the fax's retryable says, with the reason still deciding (#1576)", () => {
		const store = new FaxStore({ mine: false });
		const allowed = {
			read: true,
			send: false,
			retry: true,
			cancel: true,
			delete: true,
			unread: true,
			forward: true,
			edit: true
		};
		store.boxes = [{ id: '2', allowed } as unknown as FaxStore['boxes'][number]];
		// A colleague's sender lost their extension: the box allows retry, the server says no for this fax
		expect(
			store.allows(fax({ direction: 'out', status: 'failed', error: 'busy', retryable: false }), 'retry')
		).toBe(false);
		// An admin with fax.edit and no extension of their own: the server says yes
		store.canSend = false;
		expect(
			store.allows(fax({ direction: 'out', status: 'failed', error: 'busy', retryable: true }), 'retry')
		).toBe(true);
		// A refused number is not tried again, whatever the member says
		expect(
			store.allows(
				fax({ direction: 'out', status: 'failed', error: 'number_not_allowed', retryable: true }),
				'retry'
			)
		).toBe(false);
		// Without the member (an older server): who may send, as before
		expect(store.allows(fax({ direction: 'out', status: 'failed', error: 'busy' }), 'retry')).toBe(false);
	});

	test("takes the scope's answer over the state", () => {
		const store = new FaxStore({
			mine: false,
			allows: (f, action) => (f.box_id === '9' && action === 'answer' ? false : undefined)
		});
		expect(store.allows(fax({ box_id: '9' }), 'answer')).toBe(false);
		expect(store.allows(fax({ box_id: '2' }), 'answer')).toBe(true);
	});

	test("names the person's own box Personal, and the default box to send from is it", () => {
		const store = new FaxStore({ mine: true, ownExtension: () => '5' });
		const own = { kind: 'user', extension_id: '5', name: 'Ben Schulz' };
		const other = { kind: 'shared', extension_id: null, name: 'Office fax' };
		expect(store.boxName(own)).toBe('Personal');
		expect(store.boxName(other)).toBe('Office fax');
		const boxes = [other, own].map((b, i) => ({ ...b, id: String(i) })) as unknown as Parameters<
			FaxStore['defaultBox']
		>[0];
		expect(store.defaultBox(boxes)?.id).toBe('1');
	});
});

describe('the progress fax.changed carries', () => {
	test('a page going out is drawn from the message alone, without loading the list', async () => {
		const store = new FaxStore({ mine: true });
		store.items = [fax({ id: '41', direction: 'out', status: 'sending', pages: 7, stage: 'dialling' })];
		await store.changed({
			id: '41',
			box_id: '2',
			event: 'progress',
			direction: 'out',
			stage: 'sending',
			page: 3,
			pages: 7,
			pages_done: 2,
			rate_bps: 14400,
			page_elapsed_ms: 10_000,
			page_estimate_ms: 40_000,
			left_ms: 190_000
		});
		expect(store.state).toBe('loading');
		const f = store.items[0]!;
		const p = store.progressFor(f)!;
		expect(stateText(f, p)).toBe('Sending page 3 of 7, 14.4 kbit/s');
		// The message counts from its arrival: a quarter of page 3, then half of it
		expect(faxShare(p.pace!, p.pages, p.pace!.at)).toBeCloseTo(2.25 / 7);
		expect(faxShare(p.pace!, p.pages, p.pace!.at + 10_000)).toBeCloseTo(2.5 / 7);
		expect(timeLeft(p, p.pace!.at)).toBe('about 3 minutes left');
	});

	test('a retry names the try and the time; a received page has no count', () => {
		const out = fax({ id: '41', direction: 'out', status: 'queued' });
		const wait = progressOf({
			direction: 'out',
			stage: 'retry_wait',
			error: 'busy',
			attempts: 1,
			max_attempts: 3,
			next_attempt_at: '2026-12-11T13:05:00.000Z'
		});
		expect(stateText(out, wait!)).toMatch(/^Busy, trying again at \d{1,2}:05( [AP]M)? \(2 of 3\)$/);
		const inbound = fax({ id: '31', direction: 'in', status: 'receiving' });
		const page = progressOf({ direction: 'in', stage: 'receiving', page: 2, pages: 1, rate_bps: 9600 });
		expect(stateText(inbound, page!)).toBe('Receiving page 2, 9.6 kbit/s');
	});

	test('a failure names its reason, and Send again only where a new try can get through', () => {
		const store = new FaxStore({ mine: true });
		const busy = fax({ direction: 'out', status: 'failed', error: 'busy', stage: 'failed' });
		const left = fax({ direction: 'out', status: 'failed', error: 'sender_left', stage: 'failed' });
		const refused = fax({ direction: 'out', status: 'failed', error: 'number_not_allowed', stage: 'failed' });
		const dropped = fax({
			direction: 'out',
			status: 'failed',
			error: 'line_dropped',
			pages_done: 2,
			stage: 'failed'
		});
		expect(stateText(busy)).toBe('Not sent. The line was busy.');
		expect(stateText(left)).toBe('Not sent. The sender may no longer send from this box.');
		expect(stateText(refused)).toMatch(/^Not sent\. Your extension may not call this number/);
		expect(stateText(dropped)).toBe('Not sent. The line dropped at page 3.');
		expect(store.allows(busy, 'retry')).toBe(true);
		expect(store.allows(dropped, 'retry')).toBe(true);
		expect(store.allows(left, 'retry')).toBe(false);
		expect(store.allows(refused, 'retry')).toBe(false);
		// A restart mid-fax: said in plain words, and it may go again
		const maybe = fax({ direction: 'out', status: 'failed', error: 'maybe_sent', stage: 'failed' });
		expect(stateText(maybe)).toBe(
			'Not sent. The server restarted during this fax, so it may have reached the recipient. Check with them before you send it again.'
		);
		expect(store.allows(maybe, 'retry')).toBe(true);
	});

	test('a fax on its way may be deleted by who may send from its box, which stops it first', () => {
		const store = new FaxStore({ mine: true });
		const going = fax({
			direction: 'out',
			status: 'sending',
			stage: 'sending',
			page: 1,
			pages: 2,
			box_id: '2'
		});
		expect(store.allows(going, 'delete')).toBe(false);
		store.sendable = [{ id: '2' }] as unknown as typeof store.sendable;
		expect(store.allows(going, 'delete')).toBe(true);
		const coming = fax({ direction: 'in', status: 'receiving', stage: 'receiving', page: 1, box_id: '2' });
		expect(store.allows(coming, 'delete')).toBe(false);
	});

	test("at rest the live line goes and the fax's status says where it stands", () => {
		expect(progressOf({ stage: 'done' })).toBeNull();
		expect(progressOf({ stage: 'failed', error: 'busy' })).toBeNull();
		expect(progressOf({ stage: 'cancelled' })).toBeNull();
		expect(progressOf({})).toBeNull();
	});
});

describe('a fax call on the call screen', () => {
	const fx = {
		box_id: '4',
		direction: 'out' as const,
		stage: 'connected' as const,
		page: 0,
		pages_done: 0,
		page_count: 7,
		rate_bps: 0,
		t38: true,
		page_elapsed_ms: 0,
		page_estimate_ms: 0,
		left_ms: 0
	};
	const box = (id: string) => (id === '4' ? 'Office fax' : '');

	test('is drawn from kind fax with its box, direction and pages; a voice call is not', () => {
		expect(faxCallView({ kind: 'voice', fax: null }, box)).toBeNull();
		expect(faxCallView({ kind: 'fax', fax: fx }, box)).toEqual({
			direction: 'out',
			box: 'Office fax',
			page: null,
			pages: 7,
			fax: fx
		});
		expect(faxCallView({ kind: 'fax', fax: { ...fx, page: 3 } }, box)).toMatchObject({ page: 3, pages: 7 });
		expect(faxCallView(null, box)).toBeNull();
	});
});

describe("a fax's speed", () => {
	test("follows the page's language: 14.4 in English, 14,4 in German, also with Formats of another region", () => {
		formatPrefs.formats = 'de-DE';
		try {
			setStrings('en', 'ltr', en as unknown as Strings);
			expect(kbit(14400)).toBe('14.4');
			setStrings('de', 'ltr', de as unknown as Strings);
			expect(kbit(14400)).toBe('14,4');
			formatPrefs.formats = 'en-GB';
			expect(kbit(9600)).toBe('9,6');
		} finally {
			formatPrefs.formats = 'auto';
		}
	});
});
