import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';
import { EmergencyLists, fetchEmergencyList } from '../../src/emergency-lists.ts';
import { decideLinkAction } from '../../src/links.ts';
import { isEmergencyNumber, parseEmergencyList, PLAN_FILES, type EmergencyList } from '../../src/numbers.ts';
import type { PhoneSystem } from '../../src/systems.ts';

const plansDir = path.resolve(
	path.dirname(fileURLToPath(import.meta.url)),
	'../../../../neopbx-server/numbering/countries'
);

// What a German server answers on GET /api/emergency/numbers (a part of
// its forms)
const german: EmergencyList = {
	country: 'DE',
	numbers: ['110', '112'],
	forms: { '110': '110', '112': '112', '0112': '112', '+49112': '112', '0049112': '112' }
};

const s1: PhoneSystem = { id: 's1', name: 'Fernhill IT', origin: 'https://one.example.com', partition: 'p1' };

describe('emergency numbers in the desktop app (#1258, P90)', () => {
	it('builds in every number plan of the server', () => {
		const files = fs.readdirSync(plansDir).filter((f) => f.endsWith('.json'));
		expect(PLAN_FILES.map((p) => p.country).sort()).toEqual(
			files
				.map(
					(f) => (JSON.parse(fs.readFileSync(path.join(plansDir, f), 'utf8')) as { country: string }).country
				)
				.sort()
		);
	});

	it('without a list every country a server can be in counts', () => {
		for (const p of PLAN_FILES)
			for (const n of p.emergency.numbers) expect(isEmergencyNumber(n), n).toBe(true);
		// One system without its list is enough
		expect(isEmergencyNumber('17', [german, null])).toBe(true);
	});

	it("with the server's list its forms decide: 15, 17 and 18 are extensions on a German server", () => {
		for (const n of ['15', '17', '18', '144', '911']) expect(isEmergencyNumber(n, [german]), n).toBe(false);
		for (const n of ['112', '0112', '+49 112', '0049 112'])
			expect(isEmergencyNumber(n, [german]), n).toBe(true);
	});

	it('a link to 17 asks as an emergency number only without the list', () => {
		const ctx = { systems: [s1], activeSystemId: 's1', defaultLinkSystemId: '', confirmLinks: false };
		expect(decideLinkAction('tel:17', ctx)).toMatchObject({ kind: 'confirm', emergency: true });
		expect(decideLinkAction('tel:17', { ...ctx, emergencyList: () => german })).toMatchObject({
			kind: 'prefill'
		});
		expect(decideLinkAction('tel:112', { ...ctx, emergencyList: () => german })).toMatchObject({
			kind: 'confirm',
			emergency: true
		});
	});

	it("keeps each system's list for when the server cannot be reached", () => {
		const file = path.join(
			fs.mkdtempSync(path.join(os.tmpdir(), 'neopbx-emergency-')),
			'emergency-numbers.json'
		);
		new EmergencyLists(file).set('s1', german);
		const again = new EmergencyLists(file);
		expect(again.get('s1')).toEqual(german);
		expect(again.get('s2')).toBeNull();
		again.remove('s1');
		expect(new EmergencyLists(file).get('s1')).toBeNull();
	});

	it('reads the list from the server and refuses anything else', async () => {
		const answer = (status: number, body: unknown) => async () =>
			new Response(JSON.stringify(body), { status, headers: { 'content-type': 'application/json' } });
		expect(
			await fetchEmergencyList('https://one.example.com', answer(200, { success: true, data: german }))
		).toEqual(german);
		expect(await fetchEmergencyList('https://one.example.com', answer(401, { success: false }))).toBeNull();
		expect(parseEmergencyList({ country: 'DE', numbers: ['112'], forms: { '112': 1 } })).toBeNull();
		expect(parseEmergencyList({ country: 'DE', numbers: '112', forms: {} })).toBeNull();
		// An empty list is none: every country's numbers count, and a link
		// to 112 still asks
		expect(parseEmergencyList({ country: 'DE', numbers: [], forms: {} })).toBeNull();
		expect(parseEmergencyList({ country: 'DE', numbers: ['112'], forms: {} })).toBeNull();
		expect(
			await fetchEmergencyList(
				'https://one.example.com',
				answer(200, { success: true, data: { country: 'DE', numbers: [], forms: {} } })
			)
		).toBeNull();
	});

	it('a list over the limits counts as none (#1363)', () => {
		const forms = (n: number) => Object.fromEntries(Array.from({ length: n }, (_, i) => [`0${i}`, '112']));
		const list = (numbers: string[], f: Record<string, string>) => ({ country: 'DE', numbers, forms: f });
		expect(parseEmergencyList(list(['110', '112'], forms(5000)))).not.toBeNull();
		expect(parseEmergencyList(list(['110', '112'], forms(5001)))).toBeNull();
		expect(
			parseEmergencyList(
				list(
					Array.from({ length: 65 }, (_, i) => `1${i}`),
					forms(2)
				)
			)
		).toBeNull();
		expect(parseEmergencyList(list(['112'], { ['1'.repeat(41)]: '112' }))).toBeNull();
		expect(parseEmergencyList(list(['112'], { '0112': '1'.repeat(41) }))).toBeNull();
		// Without a list, every country's numbers count
		expect(isEmergencyNumber('17', [parseEmergencyList(list(['110', '112'], forms(5001)))])).toBe(true);
	});

	it('gives up on a server that does not answer within the time a link waits (#1362)', async () => {
		const silent = (_url: string, init: RequestInit) =>
			new Promise<Response>((_, reject) =>
				init.signal?.addEventListener('abort', () => reject(new Error('aborted')))
			);
		const started = Date.now();
		expect(await fetchEmergencyList('https://one.example.com', silent, 50)).toBeNull();
		expect(Date.now() - started).toBeLessThan(1_000);
	});
});
