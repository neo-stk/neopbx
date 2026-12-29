/**
 * The Fax tab's logic: who is on the other side, the search, unread and
 * live faxes, the line that says where a fax stands (from the server's
 * status and from live progress), the meter, the tab's address.
 */
import fs from 'node:fs';
import path from 'node:path';
import { beforeEach, describe, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { Fax } from '../../../src/lib/api/fax.ts';
import {
	isFailed,
	isLive,
	isUnread,
	matches,
	nameOf,
	numberKey,
	rowText,
	startShare,
	stateText,
	type FaxProgress
} from '../../../src/lib/fax/faxes.ts';
import { ERROR_KEY } from '../../../src/lib/fax/fax.ts';
import { placeOf } from '../../../src/lib/caller/places.ts';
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
		sent_by: null,
		read_at: null,
		created_at: '2026-12-11T10:00:00.000Z',
		started_at: null,
		finished_at: null,
		...over
	};
}

function progress(over: Partial<FaxProgress> & Pick<FaxProgress, 'phase'>): FaxProgress {
	return {
		page: 0,
		pages: 0,
		rateBps: 14400,
		retryAt: null,
		attempt: 1,
		attempts: 3,
		reason: '',
		pagesDone: 0,
		pace: null,
		...over
	};
}

describe('the fax tab', () => {
	test('is at /phone/fax', () => {
		expect(placeOf('/phone/fax', 'wide')).toBe('fax');
		expect(placeOf('/console/phone/fax/', 'phone')).toBe('fax');
	});

	test('names the other side by the fax, a known name, or the number', () => {
		expect(nameOf(fax({ remote_name: 'Kanzlei Berger' }))).toBe('Kanzlei Berger');
		expect(nameOf(fax({}), (n) => (n === '+493023125993' ? 'Nordlicht Logistik' : ''))).toBe(
			'Nordlicht Logistik'
		);
		expect(nameOf(fax({}))).toBe('+49 30 23125 993');
		expect(nameOf(fax({ remote_number: '' }))).toBe(en.fax.unknown_number);
	});

	test('finds a fax by name, subject, box, or three digits of its number in any form', () => {
		const f = fax({ subject: 'Order 2026-4471' });
		expect(matches(f, 'Nordlicht Logistik', 'Support fax', 'nordlicht')).toBe(true);
		expect(matches(f, 'Nordlicht Logistik', 'Support fax', 'order 2026')).toBe(true);
		expect(matches(f, 'Nordlicht Logistik', 'Support fax', 'support')).toBe(true);
		expect(matches(f, 'Nordlicht Logistik', 'Support fax', '030 23125 993')).toBe(true);
		expect(matches(f, 'Nordlicht Logistik', 'Support fax', '993')).toBe(true);
		expect(matches(f, 'Nordlicht Logistik', 'Support fax', '99')).toBe(false);
		expect(matches(f, 'Nordlicht Logistik', 'Support fax', 'hotel')).toBe(false);
		expect(matches(f, 'Nordlicht Logistik', 'Support fax', '  ')).toBe(true);
		// A number of another country in its national form, and with 00
		const salzburg = fax({ remote_number: '+436620123456' });
		for (const q of ['0662 0123456', '0043 662 0123', '+43 662', '662 0123'])
			expect(matches(salzburg, 'Nordlicht', 'Support fax', q), q).toBe(true);
		expect(matches(salzburg, 'Nordlicht', 'Support fax', '0772 0123')).toBe(false);
		expect(numberKey('+49 30 23125993')).toBe(numberKey('030 23125 993'));
	});

	test('marks a received fax nobody opened as unread, and only that', () => {
		expect(isUnread(fax({}))).toBe(true);
		expect(isUnread(fax({ read_at: '2026-12-11T11:00:00.000Z' }))).toBe(false);
		expect(isUnread(fax({ direction: 'out', status: 'sent' }))).toBe(false);
		expect(isUnread(fax({ status: 'receiving' }))).toBe(false);
	});

	test('says where a fax stands from the server status', () => {
		expect(stateText(fax({}))).toBe('');
		expect(stateText(fax({ direction: 'out', status: 'queued' }))).toBe('Waiting to be sent');
		expect(
			stateText(
				fax({
					direction: 'out',
					status: 'queued',
					attempts: 1,
					error: 'busy',
					next_attempt_at: '2026-12-11T13:05:00.000Z'
				})
			)
		).toMatch(/^Busy, trying again at .+ \(2 of 3\)$/);
		expect(stateText(fax({ direction: 'out', status: 'failed', error: 'no_answer' }))).toBe(
			`Not sent. ${en.fax.error.no_answer}`
		);
		expect(stateText(fax({ status: 'failed', error: 'no_pages' }))).toBe(
			`Not received. ${en.fax.error.no_pages}`
		);
		expect(stateText(fax({ error: 'incomplete' }))).toBe(en.fax.error.incomplete);
		expect(isLive(fax({ direction: 'out', status: 'sending' }))).toBe(true);
		expect(isFailed(fax({ direction: 'out', status: 'failed' }))).toBe(true);
	});

	test('says where a fax stands from live progress, with the meter', () => {
		const out = fax({ direction: 'out', status: 'sending', pages: 7 });
		expect(stateText(out, progress({ phase: 'waiting' }))).toBe('Waiting to be sent');
		expect(stateText(out, progress({ phase: 'dialling' }))).toBe('Dialling');
		expect(stateText(out, progress({ phase: 'connected' }))).toBe('Connected');
		expect(stateText(out, progress({ phase: 'pages', page: 3, pages: 7, rateBps: 14400 }))).toBe(
			'Sending page 3 of 7, 14.4 kbit/s'
		);
		expect(
			stateText(fax({ status: 'receiving' }), progress({ phase: 'pages', page: 2, rateBps: 9600 }))
		).toBe('Receiving page 2, 9.6 kbit/s');
		expect(
			stateText(
				out,
				progress({ phase: 'retry', reason: 'busy', retryAt: '2026-12-11T13:05:00.000Z', attempt: 2 })
			)
		).toMatch(/^Busy, trying again at .+ \(2 of 3\)$/);
		expect(stateText(out, progress({ phase: 'retry', reason: 'something_new', attempt: 2 }))).toMatch(
			/^Failed, trying again at/
		);
		expect(stateText(out, progress({ phase: 'failed', reason: 'busy' }))).toBe(
			`Not sent. ${en.fax.error.busy}`
		);
		expect(stateText(out, progress({ phase: 'done' }))).toBe('');
		expect(startShare(out, progress({ phase: 'pages', page: 3, pages: 7 }))).toBe(0);
		expect(startShare(out, progress({ phase: 'dialling' }))).toBe(0);
		expect(startShare(out, progress({ phase: 'retry' }))).toBeNull();
		expect(startShare(out, progress({ phase: 'done' }))).toBeNull();
		expect(startShare(out)).toBeNull();
		// The list names the time left in place of the speed, once it is known
		const pace = { page: 3, pagesDone: 2, elapsedMs: 0, estimateMs: 40_000, leftMs: 200_000, at: 0 };
		const going = progress({ phase: 'pages', page: 3, pages: 7, rateBps: 14400, pace });
		expect(rowText(out, going, 0)).toBe('Sending page 3 of 7, about 3 minutes left');
		expect(rowText(out, { ...going, pace: { ...pace, leftMs: 0 } }, 0)).toBe(
			'Sending page 3 of 7, 14.4 kbit/s'
		);
		expect(isLive(out, progress({ phase: 'done' }))).toBe(false);
	});
});

describe('every reason a fax fails or waits for', () => {
	const langDir = path.resolve(import.meta.dirname, '../../../../neopbx-server/console/static/files/lang');
	const languages = fs.readdirSync(langDir).filter((f) => f.endsWith('.json'));
	// Every text of fax.error, every code the server sends, and one it may send later
	const codes = [
		...new Set([
			...Object.keys((en as { fax: { error: object } }).fax.error),
			...Object.keys(ERROR_KEY),
			'something_new'
		])
	];
	// A placeholder left as typed, or a key instead of its text
	const unfilled = /\{\w+\}|\b(?:fax|api_errors|caller)\.[a-z_]+\.[a-z_]/;

	test.each(languages)('reads as a sentence in %s', (file) => {
		setStrings(
			file.replace('.json', ''),
			'ltr',
			JSON.parse(fs.readFileSync(path.join(langDir, file), 'utf8')) as Strings
		);
		const bad: string[] = [];
		for (const code of codes) {
			const texts = [
				stateText(fax({ direction: 'out', status: 'failed', error: code, pages_done: 1 })),
				stateText(fax({ direction: 'in', status: 'failed', error: code })),
				stateText(
					fax({
						direction: 'out',
						status: 'queued',
						error: code,
						attempts: 1,
						next_attempt_at: '2026-12-11T10:05:00.000Z'
					})
				),
				stateText(
					fax({ direction: 'out', status: 'sending' }),
					progress({ phase: 'failed', reason: code, pagesDone: 1 })
				),
				stateText(
					fax({ direction: 'out', status: 'queued' }),
					progress({ phase: 'retry', reason: code, retryAt: '2026-12-11T10:05:00.000Z', attempt: 2 })
				)
			];
			for (const text of texts)
				if (!text || unfilled.test(text)) bad.push(`${code}: ${JSON.stringify(text)}`);
		}
		expect(bad).toEqual([]);
	});

	test('names the page the line dropped at', () => {
		expect(
			stateText(fax({ direction: 'out', status: 'failed', error: 'line_dropped', pages_done: 1 }))
		).toContain('page 2');
	});
});
