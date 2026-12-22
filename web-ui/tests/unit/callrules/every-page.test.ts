/**
 * The call rule pages and the destination picker read every page of their
 * lists: a server with more than 500 rules or destinations shows all of
 * them, and the outbound rule order sends every rule (#378). So do the
 * lists behind the office hours, trunk and queue pickers (#2560).
 */
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import destinations from '../../fixtures/calling/destinations.json';
import dids from '../../fixtures/calling/dids.json';
import inbound from '../../fixtures/calling/inbound-rules.json';
import lineStates from '../../fixtures/calling/line-states.json';
import trunks from '../../fixtures/calling/trunks.json';
import outbound from '../../fixtures/calling/outbound-rules.json';
import { listOutboundRules } from '../../../src/lib/api/callrules.ts';
import { listInboundRules } from '../../../src/lib/api/schedules.ts';
import { allDIDs, listDestinations, listLineStates, listTrunks } from '../../../src/lib/api/trunks.ts';

const TOTAL = 1_234;
let asked: URL[];

function serve(item: (n: number) => unknown) {
	vi.stubGlobal('fetch', (url: string) => {
		const u = new URL(url, 'http://localhost');
		asked.push(u);
		const limit = Number(u.searchParams.get('limit'));
		const offset = Number(u.searchParams.get('offset') ?? 0);
		const items = Array.from({ length: Math.max(0, Math.min(limit, TOTAL - offset)) }, (_, i) =>
			item(offset + i)
		);
		return Promise.resolve(
			new Response(JSON.stringify({ success: true, data: { items, total: TOTAL, limit, offset } }), {
				headers: { 'content-type': 'application/json' }
			})
		);
	});
}

beforeEach(() => {
	asked = [];
});
afterEach(() => vi.unstubAllGlobals());

test('the outbound rules come in full, page after page', async () => {
	serve((n) => ({ ...outbound.data.items[0], id: String(n + 1), position: n + 1 }));
	const rules = await listOutboundRules().catch((e: unknown) => e);
	expect(Array.isArray(rules), String(rules)).toBe(true);
	expect((rules as unknown[]).length).toBe(TOTAL);
	expect(asked.map((u) => u.searchParams.get('offset'))).toEqual(['0', '500', '1000']);
});

test('the destination picker gets every destination; a query with a limit stays one page', async () => {
	serve((n) => ({ ...destinations.data.items[0], id: String(n + 1), number: String(1000 + n) }));
	expect((await listDestinations({})).length).toBe(TOTAL);
	asked = [];
	expect((await listDestinations({ q: 'Person', limit: 20 })).length).toBe(20);
	expect(asked).toHaveLength(1);
});

test.each<[string, { data: { items: object[] } }, () => Promise<unknown[]>]>([
	['trunks', trunks, () => listTrunks()],
	['line states', lineStates, () => listLineStates()],
	['numbers', dids, () => allDIDs()],
	['inbound rules', inbound, () => listInboundRules()]
])('the %s behind the pickers come in full', async (_name, fixture, list) => {
	serve((n) => ({ ...fixture.data.items[0], id: String(n + 1) }));
	expect((await list()).length).toBe(TOTAL);
});
