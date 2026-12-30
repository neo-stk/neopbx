/**
 * The parts of the call rule pages, rendered with the real English texts
 * and the recorded answers of a seeded server: the destination picker,
 * Try a number, the ordered outbound rules and the emergency tab's
 * warning.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import type { DestinationOption, Trunk } from '../../../src/lib/api/trunks.ts';
import DestinationPicker from '../../../src/lib/callrules/DestinationPicker.svelte';
import EmergencyTab from '../../../src/lib/callrules/EmergencyTab.svelte';
import OutboundTab from '../../../src/lib/callrules/OutboundTab.svelte';
import TryNumber from '../../../src/lib/callrules/TryNumber.svelte';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { applyBootstrap } from '../../../src/lib/state/session.svelte.ts';
import destinations from '../../fixtures/calling/destinations.json';
import dryRun from '../../fixtures/calling/dry-run.json';
import emergency from '../../fixtures/calling/emergency.json';
import outboundRules from '../../fixtures/calling/outbound-rules.json';
import trunksFixture from '../../fixtures/calling/trunks.json';
import { bootstrap } from '../helpers/boot.ts';

type Strings = Parameters<typeof setStrings>[2];

const json = (body: unknown, status = 200) =>
	new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

type Route = (url: URL, init: RequestInit | undefined) => Response | undefined;

/** Answers fetch from a list of routes; records every request */
function serve(...routes: Route[]) {
	const calls: { method: string; path: string; body: unknown }[] = [];
	vi.stubGlobal(
		'fetch',
		vi.fn(async (input: string, init?: RequestInit) => {
			const url = new URL(input, 'http://localhost');
			calls.push({
				method: init?.method ?? 'GET',
				path: url.pathname + url.search,
				body: init?.body ? JSON.parse(String(init.body)) : undefined
			});
			for (const r of routes) {
				const res = r(url, init);
				if (res) return res;
			}
			return json({ success: false, error: 'not here', code: 'not_found' }, 404);
		})
	);
	return calls;
}

const at =
	(method: string, path: string, body: (url: URL) => unknown, status = 200): Route =>
	(url, init) =>
		(init?.method ?? 'GET') === method && url.pathname === path ? json(body(url), status) : undefined;

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	setCsrfToken('t0k');
	applyBootstrap(bootstrap({ is_owner: true }));
});

afterEach(() => vi.unstubAllGlobals());

const trunks = trunksFixture.data.items as unknown as Trunk[];

describe('DestinationPicker', () => {
	const field = () => screen.getByRole<HTMLInputElement>('combobox');
	const names = () => screen.queryAllByRole('option').map((o) => o.textContent.trim());
	const first = destinations.data.items[0]!;
	/** Answers as the server does: one page of what fits q, or the one that ref names */
	const list = (items: readonly DestinationOption[]) =>
		at('GET', '/api/destinations', (url: URL) => {
			const [q, ref, offset, limit] = ['q', 'ref', 'offset', 'limit'].map(
				(k) => url.searchParams.get(k) ?? ''
			);
			const fit = items.filter(
				(x) => (!ref || ref === `${x.kind}:${x.id}`) && `${x.number} ${x.name}`.toLowerCase().includes(q!)
			);
			const from = Number(offset);
			return {
				success: true,
				data: { items: fit.slice(from, from + Number(limit)), total: fit.length, limit: 50, offset: from }
			};
		});

	test('asks for a list only once it opens, and picks a destination as {kind, id}', async () => {
		const calls = serve(list(destinations.data.items));
		const onchange = vi.fn();
		render(DestinationPicker, { value: null, none: 'Nowhere', id: 'd', onchange });
		expect(field()).toHaveValue('Nowhere');
		expect(calls).toHaveLength(0);
		await fireEvent.click(field());
		const label = `Extension ${first.number}, ${first.name}`;
		await fireEvent.click(await screen.findByRole('option', { name: label }));
		expect(onchange).toHaveBeenCalledWith({ kind: 'extension', id: first.id }, first);
		expect(field()).toHaveValue(label);
		await fireEvent.click(field());
		await fireEvent.click(await screen.findByRole('option', { name: 'Nowhere' }));
		expect(onchange).toHaveBeenLastCalledWith(null, null);
	});

	test('finds one far behind the first page, also when hundreds are there (#378)', async () => {
		const many = Array.from({ length: 700 }, (_, i) => ({
			kind: 'extension',
			id: String(i + 1),
			number: String(1000 + i),
			name: `Person ${i}`,
			department_id: '1'
		}));
		const calls = serve(list(many));
		render(DestinationPicker, { value: null });
		await fireEvent.click(field());
		await vi.waitFor(() => expect(names()).toHaveLength(50));
		await fireEvent.scroll(screen.getByRole('listbox'));
		await vi.waitFor(() => expect(names()).toHaveLength(100));
		await fireEvent.input(field(), { target: { value: 'person 650' } });
		await vi.waitFor(() => expect(names()).toEqual(['Extension 1650, Person 650']));
		expect(calls).toHaveLength(3);
	});

	test('asks for the name of its value once, also when the page hands in the source anew', async () => {
		const value = { kind: 'ivr_menu', id: '77' };
		const source = () => vi.fn(() => Promise.resolve({ ...destinations.data, items: [], total: 0 }));
		const [one, two] = [source(), source()];
		const { rerender } = render(DestinationPicker, { value, source: one });
		await vi.waitFor(() => expect(field()).toHaveValue('Menu 77'));
		await rerender({ value: { ...value }, source: two });
		await new Promise((r) => setTimeout(r, 20));
		expect(one).toHaveBeenCalledTimes(1);
		expect(two).not.toHaveBeenCalled();
	});

	test('a kind the console has no word for still shows, with its own word', async () => {
		serve(list([{ kind: 'voicemail_box', id: '9', number: '600', name: 'Hotline', department_id: '1' }]));
		render(DestinationPicker, { value: { kind: 'voicemail_box', id: '9' } });
		await vi.waitFor(() => expect(field()).toHaveValue('voicemail_box 600, Hotline'));
	});

	test('a destination the person cannot see is named by its kind in words', async () => {
		serve(list(destinations.data.items));
		render(DestinationPicker, { value: { kind: 'ivr_menu', id: '77' } });
		await vi.waitFor(() => expect(field()).toHaveValue('Menu 77'));
	});

	test('asks for what its department may use and leaves the record itself out', async () => {
		const calls = serve(
			list(
				['5', '6'].map((id) => ({
					kind: 'discord_channel',
					id,
					number: `85${id}`,
					name: `Room ${id}`,
					department_id: '1'
				}))
			)
		);
		const self = { kind: 'discord_channel', id: '5' };
		const skip = (o: { id: string }) => o.id === self.id;
		const { rerender } = render(DestinationPicker, { value: null, usedBy: '1', skip });
		await fireEvent.click(field());
		await vi.waitFor(() => expect(names()).toHaveLength(1));
		expect(names()[0]).toContain('Room 6');
		expect(calls.at(-1)?.path).toContain('for_department=1');
		await fireEvent.blur(field());
		// One that is set stays shown, so it can be changed; another department is asked for again
		await rerender({ value: self, usedBy: '2', skip });
		await vi.waitFor(() => expect(field().value).toContain('Room 5'));
		await fireEvent.click(field());
		await vi.waitFor(() => expect(names()).toHaveLength(2));
		expect(calls.at(-1)?.path).toContain('for_department=2');
	});
});

describe('TryNumber', () => {
	test('a phone picked sends its id, and the page says where the emergency caller ID comes from', async () => {
		const phone = {
			id: '41',
			extension_id: destinations.data.items[0]!.id,
			department_id: '1',
			name: 'Hamburg desk',
			kind: 'desk_phone',
			transport: 'udp',
			sip_username: 'dev-41',
			emergency_caller_id: '',
			enabled: true,
			credential_expires_at: null,
			client_kind: '',
			last_seen_at: null,
			created_at: '2026-12-01T08:00:00.000Z',
			updated_at: '2026-12-01T08:00:00.000Z'
		};
		const calls = serve(
			at('GET', '/api/destinations', () => destinations),
			at('GET', '/api/devices', () => ({
				success: true,
				data: { items: [phone], total: 1, limit: 500, offset: 0 }
			})),
			at('POST', '/api/emergency/dry-run', () => ({
				success: true,
				data: { ...dryRun.data, kind: 'emergency', emergency: true, number: '112', caller_id_source: 'site' }
			}))
		);
		render(TryNumber, { emergency: true, number: '112' });
		await screen.findByRole('option', { name: 'Hamburg desk' });
		await fireEvent.change(screen.getByRole('combobox', { name: en.callrules.try_device }), {
			target: { value: '41' }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Try' }));
		expect(await screen.findByText(en.callrules.try_source_site)).toBeInTheDocument();
		const sent = calls.find((c) => c.method === 'POST')?.body as Record<string, unknown>;
		expect(sent.device_id).toBe('41');
	});

	test('keeps two hidden lines in order without inventing a caller ID', async () => {
		const visible = dryRun.data.trunks[0]!;
		const hidden = { ...visible, trunk_id: '', trunk_name: '', carries_caller_id: false };
		const trunks = [hidden, visible, { ...hidden, skipped: '', last_resort: true }];
		serve(
			at('GET', '/api/destinations', () => destinations),
			at('POST', '/api/outbound-rules/dry-run', () => ({ ...dryRun, data: { ...dryRun.data, trunks } }))
		);
		render(TryNumber, { number: '03023125999' });
		await vi.waitFor(() =>
			expect(
				screen.getByRole<HTMLInputElement>('combobox', { name: en.callrules.try_extension }).value
			).toMatch(/200/)
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Try' }));
		const rows = await screen.findAllByRole('listitem');
		expect(rows).toHaveLength(3);
		expect(rows[0]).toHaveTextContent('Line you cannot see');
		expect(rows[0]).toHaveTextContent('not tried: the trunk is off');
		expect(rows[1]).toHaveTextContent(visible.trunk_name);
		expect(rows[2]).toHaveTextContent('Line you cannot see');
		expect(rows[2]).toHaveTextContent(en.callrules.try_last_resort);
		expect(rows[2]).not.toHaveTextContent(en.callrules.try_no_caller_id);
	});

	test("says when a line's second server comes, after it or first (#2359)", async () => {
		const visible = dryRun.data.trunks[0]!;
		const trunks = [
			{ ...visible, skipped: '', second_server: 'first' },
			{ ...visible, skipped: '', second_server: 'after' },
			{ ...visible, skipped: '' }
		];
		serve(
			at('GET', '/api/destinations', () => destinations),
			at('POST', '/api/outbound-rules/dry-run', () => ({ ...dryRun, data: { ...dryRun.data, trunks } }))
		);
		render(TryNumber, { number: '03023125999' });
		await vi.waitFor(() =>
			expect(
				screen.getByRole<HTMLInputElement>('combobox', { name: en.callrules.try_extension }).value
			).toMatch(/200/)
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Try' }));
		const rows = await screen.findAllByRole('listitem');
		expect(rows[0]).toHaveTextContent(en.callrules.try_second_first);
		expect(rows[1]).toHaveTextContent(en.callrules.try_second_after);
		expect(rows[2]).not.toHaveTextContent(en.callrules.try_second_after);
		expect(rows[2]).not.toHaveTextContent(en.callrules.try_second_first);
	});

	test('warns only when an emergency call goes out without its caller ID (#381)', async () => {
		let warning = true;
		serve(
			at('GET', '/api/destinations', () => destinations),
			at('POST', '/api/emergency/dry-run', () => ({
				success: true,
				data: {
					...dryRun.data,
					kind: 'emergency',
					emergency: true,
					number: '112',
					caller_id_warning: warning
				}
			}))
		);
		render(TryNumber, { emergency: true, number: '112' });
		await vi.waitFor(() =>
			expect(
				screen.getByRole<HTMLInputElement>('combobox', { name: en.callrules.try_extension }).value
			).toMatch(/200/)
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Try' }));
		expect(await screen.findByText(en.callrules.try_caller_id_warning)).toBeInTheDocument();
		warning = false;
		await fireEvent.click(screen.getByRole('button', { name: 'Try' }));
		await vi.waitFor(() =>
			expect(screen.queryByText(en.callrules.try_caller_id_warning)).not.toBeInTheDocument()
		);
	});

	test('says a line that cannot send the caller ID shows its own number (P42a)', async () => {
		const visible = dryRun.data.trunks[0]!;
		const hiding = { ...visible, skipped: '', carries_caller_id: false, caller_id: '+493023125099' };
		serve(
			at('GET', '/api/destinations', () => destinations),
			at('POST', '/api/outbound-rules/dry-run', () => ({
				...dryRun,
				data: { ...dryRun.data, trunks: [hiding] }
			}))
		);
		render(TryNumber, { number: '112' });
		await vi.waitFor(() =>
			expect(
				screen.getByRole<HTMLInputElement>('combobox', { name: en.callrules.try_extension }).value
			).toMatch(/200/)
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Try' }));
		const rows = await screen.findAllByRole('listitem');
		expect(rows[0]).toHaveTextContent(en.callrules.try_caller_id_own_line);
		expect(rows[0]).not.toHaveTextContent('+493023125099');
	});

	test('sends the number from the extension and shows each trunk, with why one is not tried', async () => {
		const calls = serve(
			at('GET', '/api/destinations', () => destinations),
			at('POST', '/api/outbound-rules/dry-run', () => dryRun)
		);
		render(TryNumber, { rules: outboundRules.data.items as never });
		await vi.waitFor(() =>
			expect(
				screen.getByRole<HTMLInputElement>('combobox', { name: en.callrules.try_extension }).value
			).toMatch(/200/)
		);
		await fireEvent.input(screen.getByLabelText('Number'), { target: { value: '030 23125999' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Try' }));
		expect(await screen.findByText('No rule or trunk takes it')).toBeInTheDocument();
		expect(screen.getByText('not tried: the trunk is off')).toBeInTheDocument();
		const sent = calls.find((c) => c.path === '/api/outbound-rules/dry-run');
		// Without the spaces: rules match the digits as a keypad sends them
		expect(sent?.body).toEqual({
			extension_id: destinations.data.items[0]!.id,
			number: '03023125999',
			anonymous: false
		});
	});

	test('names a rule the call passed and why each of its trunks was not tried', async () => {
		const passedRule = outboundRules.data.items[0]!;
		const skipped = { ...dryRun.data.trunks[0]!, skipped: 'cannot_hide' };
		serve(
			at('GET', '/api/destinations', () => destinations),
			at('POST', '/api/outbound-rules/dry-run', () => ({
				...dryRun,
				data: { ...dryRun.data, passed_rules: [{ rule_id: passedRule.id, trunks: [skipped] }] }
			}))
		);
		render(TryNumber, { rules: outboundRules.data.items as never });
		await vi.waitFor(() =>
			expect(
				screen.getByRole<HTMLInputElement>('combobox', { name: en.callrules.try_extension }).value
			).toMatch(/200/)
		);
		await fireEvent.input(screen.getByLabelText('Number'), { target: { value: '#31#030 23125999' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Try' }));
		expect(
			await screen.findByText(en.callrules.try_rule_passed.replace('{name}', passedRule.name))
		).toBeInTheDocument();
		expect(screen.getByText(en.callrules.skipped_cannot_hide)).toBeInTheDocument();
	});

	test('a number the server refuses says why near the box', async () => {
		serve(
			at('GET', '/api/destinations', () => destinations),
			at(
				'POST',
				'/api/emergency/dry-run',
				() => ({
					success: false,
					error: "This is no emergency number of the server's country.",
					code: 'not_emergency_number'
				}),
				400
			)
		);
		render(TryNumber, { emergency: true, number: '202' });
		await vi.waitFor(() =>
			expect(
				screen.getByRole<HTMLInputElement>('combobox', { name: en.callrules.try_extension }).value
			).toMatch(/200/)
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Try' }));
		expect(
			await screen.findByText("This is no emergency number of the server's country.")
		).toBeInTheDocument();
	});
});

describe('OutboundTab', () => {
	const rules = outboundRules.data.items;

	test('moving a rule down sends every rule in the new order and says where it went', async () => {
		const swapped = [rules[1], rules[0]];
		const calls = serve(
			at('GET', '/api/outbound-rules', () => outboundRules),
			at('GET', '/api/destinations', () => destinations),
			at('PUT', '/api/outbound-rules/order', () => ({
				...outboundRules,
				data: { ...outboundRules.data, items: swapped }
			}))
		);
		render(OutboundTab, { trunks, bridges: [], departments: [] });
		const list = await screen.findByRole('list', { name: 'Outgoing rules' });
		expect(within(list).getAllByRole('listitem')[0]).toHaveAccessibleName(`Rule 1: ${rules[0]!.name}`);
		await fireEvent.click(screen.getByRole('button', { name: `Move ${rules[0]!.name} down` }));
		expect(await screen.findByText(`${rules[0]!.name} moved to place 2.`)).toBeInTheDocument();
		const put = calls.find((c) => c.method === 'PUT');
		expect(put?.body).toEqual({ ids: [rules[1]!.id, rules[0]!.id] });
		expect(within(list).getAllByRole('listitem')[0]).toHaveAccessibleName(`Rule 1: ${rules[1]!.name}`);
	});

	test('a refused order puts the rules back and says why', async () => {
		serve(
			at('GET', '/api/outbound-rules', () => outboundRules),
			at('GET', '/api/destinations', () => destinations),
			at(
				'PUT',
				'/api/outbound-rules/order',
				() => ({
					success: false,
					error: 'You do not have the permission route.edit.',
					code: 'permission_denied'
				}),
				403
			)
		);
		render(OutboundTab, { trunks, bridges: [], departments: [] });
		const list = await screen.findByRole('list', { name: 'Outgoing rules' });
		await fireEvent.click(screen.getByRole('button', { name: `Move ${rules[0]!.name} down` }));
		expect(await screen.findByText('You do not have the permission route.edit.')).toBeInTheDocument();
		await waitFor(() =>
			expect(within(list).getAllByRole('listitem')[0]).toHaveAccessibleName(`Rule 1: ${rules[0]!.name}`)
		);
	});

	test('without route.edit there is nothing to move or add', async () => {
		applyBootstrap(bootstrap({ is_owner: false, permissions: ['route.view', 'trunk.view'] }));
		serve(
			at('GET', '/api/outbound-rules', () => outboundRules),
			at('GET', '/api/destinations', () => destinations)
		);
		render(OutboundTab, { trunks, bridges: [], departments: [] });
		await screen.findByRole('list', { name: 'Outgoing rules' });
		expect(screen.queryByRole('button', { name: /down$/ })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Add outbound rule' })).toBeNull();
	});
});

describe('EmergencyTab', () => {
	test('with every trunk off it warns that emergency calls cannot go out', async () => {
		serve(
			at('GET', '/api/emergency', () => emergency),
			at('GET', '/api/destinations', () => destinations)
		);
		render(EmergencyTab, { trunks: trunks.map((x) => ({ ...x, enabled: false })), departments: [] });
		expect(await screen.findByText('Emergency calls cannot go out')).toBeInTheDocument();
		expect(screen.getByText('110 and 112')).toBeInTheDocument();
		expect(screen.queryByText(/goes out over/)).toBeNull();
	});

	test('with the emergency trunk on there is no warning and it says where a call goes', async () => {
		const on = trunks.map((x) => ({ ...x, enabled: true, outbound: true }));
		serve(
			at('GET', '/api/emergency', () => ({
				...emergency,
				data: {
					...emergency.data,
					trunk_id: on[0]!.id,
					routes: [
						{
							department_id: '',
							lines: [
								{ trunk_id: on[0]!.id, caller_id: '+493023125000', last_resort: false },
								{ trunk_id: on[1]!.id, caller_id: '+493023125000', last_resort: false }
							],
							hidden_lines: 0,
							caller_id: '+493023125000',
							gap: ''
						}
					]
				}
			})),
			at('GET', '/api/destinations', () => destinations)
		);
		render(EmergencyTab, { trunks: on, departments: [] });
		expect(
			await screen.findByText(
				`An emergency call to 110 or 112 goes out over ${on[0]!.name}, then ${on[1]!.name} and shows`,
				{ exact: false }
			)
		).toBeInTheDocument();
		expect(screen.queryByText('Emergency calls cannot go out')).toBeNull();
		expect(screen.queryByText(/No line is chosen/)).toBeNull();
	});

	test('an internal number that calls the emergency services is named', async () => {
		serve(
			at('GET', '/api/emergency', () => ({
				...emergency,
				data: {
					...emergency.data,
					number_clashes: [
						{ number: '9112', kind: 'extension', department_id: '1', emergency: '112' },
						{ number: '9110', kind: 'queue', department_id: '1', emergency: '110' }
					]
				}
			})),
			at('GET', '/api/destinations', () => destinations)
		);
		render(EmergencyTab, { trunks, departments: [] });
		expect(
			await screen.findByText(
				'Dialling these internal numbers calls the emergency services, so nobody reaches what has them: 9112 (112) and 9110 (110). Give them other numbers.'
			)
		).toBeInTheDocument();
	});

	test('a site with its own country says what its numbers go out over and which still get through without that line', async () => {
		serve(
			at('GET', '/api/emergency', () => ({
				...emergency,
				data: {
					...emergency.data,
					sites: [
						{
							site_id: '5',
							name: 'Vienna office',
							country: 'AT',
							numbers: ['112', '122', '133', '144'],
							department_id: '3',
							trunk_id: trunks[0]!.id,
							unreached: [],
							line: 'ok'
						},
						{
							site_id: '6',
							name: 'Zurich office',
							country: 'CH',
							numbers: ['117', '118', '144'],
							department_id: '3',
							trunk_id: trunks[0]!.id,
							unreached: [],
							line: 'ok'
						},
						{
							site_id: '7',
							name: 'Graz office',
							country: 'AT',
							numbers: ['112', '122', '133', '144'],
							department_id: '4',
							trunk_id: '',
							unreached: ['122', '133', '144'],
							line: 'none'
						},
						{
							site_id: '8',
							name: 'Linz office',
							country: 'AT',
							numbers: ['112', '122', '133', '144'],
							department_id: '5',
							trunk_id: trunks[0]!.id,
							unreached: ['122', '133', '144'],
							line: 'off'
						}
					]
				}
			})),
			at('GET', '/api/destinations', () => destinations)
		);
		render(EmergencyTab, { trunks, departments: [{ id: '4', name: 'Styria' } as never] });
		expect(
			await screen.findByText(
				`Emergency calls from Vienna office (Austria) to 112 or 122 or 133 or 144 go out over ${trunks[0]!.name}.`
			)
		).toBeInTheDocument();
		expect(
			screen.getByText(
				'If that line is down, only 112 still reaches an emergency service over the other lines (Germany).'
			)
		).toBeInTheDocument();
		expect(
			screen.getByText(
				'If that line is down, none of them reaches an emergency service over the other lines.'
			)
		).toBeInTheDocument();
		expect(
			screen.getByText(
				'Emergency calls from Graz office (Austria) go out over the other lines: Styria has no emergency line of its own. Until it has one in that country, dialling 122, 133, and 144 reaches nobody.'
			)
		).toBeInTheDocument();
		expect(
			screen.getByText(
				`Emergency calls from Linz office (Austria) go out over the other lines: their line ${trunks[0]!.name} is off. Until it is on, dialling 122, 133, and 144 reaches nobody.`
			)
		).toBeInTheDocument();
	});

	test('a saved dial code that calls the emergency services is named', async () => {
		serve(
			at('GET', '/api/emergency', () => ({
				...emergency,
				data: { ...emergency.data, dial_code_clashes: [{ feature: 'status.away', code: '*31#5' }] }
			})),
			at('GET', '/api/destinations', () => destinations)
		);
		render(EmergencyTab, { trunks, departments: [] });
		expect(
			await screen.findByText(
				'The dial code *31#5 (Away) calls the emergency services, so its feature never runs.',
				{ exact: false }
			)
		).toBeInTheDocument();
		expect(screen.getByRole('link', { name: 'Change the dial codes' })).toHaveAttribute(
			'href',
			'/admin/lines/dial-codes'
		);
		expect(screen.queryByText(/neopbx dial-codes set/)).toBeNull();
	});

	test("two dial codes are named, with the console's word for a feature that has one", async () => {
		serve(
			at('GET', '/api/emergency', () => ({
				...emergency,
				data: {
					...emergency.data,
					dial_code_clashes: [
						{ feature: 'status.away', code: '*31#5' },
						{ feature: 'voicemail.leave', code: '*4' }
					]
				}
			})),
			at('GET', '/api/destinations', () => destinations)
		);
		render(EmergencyTab, { trunks, departments: [] });
		expect(
			await screen.findByText(
				'These dial codes call the emergency services, so their features never run: *31#5 (Away) and *4 (Leave a message).',
				{ exact: false }
			)
		).toBeInTheDocument();
	});
	test('without a chosen line it says the calls go out on whichever line is on', async () => {
		const on = trunks.map((x) => ({ ...x, enabled: true, outbound: true }));
		serve(
			at('GET', '/api/emergency', () => ({
				...emergency,
				data: {
					...emergency.data,
					trunk_id: '',
					routes: [
						{
							department_id: '',
							lines: [
								{ trunk_id: on[1]!.id, caller_id: '+493023125000', last_resort: false },
								{ trunk_id: '', caller_id: '+493023125000', last_resort: false }
							],
							hidden_lines: 1,
							caller_id: '+493023125000',
							gap: 'no_trunk_set'
						}
					]
				}
			})),
			at('GET', '/api/destinations', () => destinations)
		);
		render(EmergencyTab, { trunks: on, departments: [] });
		expect(await screen.findByText(/No line is chosen for emergency calls/)).toBeInTheDocument();
		expect(screen.getByText(`then 1 line you cannot see`, { exact: false })).toBeInTheDocument();
	});

	test("in multi-company mode it says when the last resort is another company's line", async () => {
		const on = trunks.map((x) => ({ ...x, enabled: true, outbound: true }));
		serve(
			at('GET', '/api/emergency', () => ({
				...emergency,
				data: {
					...emergency.data,
					trunk_id: '',
					routes: [
						{
							department_id: '',
							lines: [
								{ trunk_id: on[0]!.id, caller_id: '', last_resort: false },
								{ trunk_id: '', caller_id: '', last_resort: true }
							],
							hidden_lines: 1,
							caller_id: '',
							gap: 'no_trunk_set'
						}
					]
				}
			})),
			at('GET', '/api/destinations', () => destinations)
		);
		render(EmergencyTab, { trunks: on, departments: [] });
		expect(
			await screen.findByText(
				"As a last resort the call takes 1 line you cannot see, a line of another company. The emergency service may then see that line's number."
			)
		).toBeInTheDocument();
	});
});
