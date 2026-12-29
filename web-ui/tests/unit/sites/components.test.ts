/**
 * The site sheet, the devices sheet and the pairing code dialog, rendered
 * with the real English strings against mocked API calls.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { Site, SiteCode, SiteLineStatus } from '../../../src/lib/api/sites.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '../../../src/lib/state/session.svelte.ts';
import SiteSheet from '../../../src/routes/(console)/admin/lines/sites/SiteSheet.svelte';
import CodeDialog from '../../../src/routes/(console)/admin/lines/sites/[id]/CodeDialog.svelte';
import LineSection from '../../../src/routes/(console)/admin/lines/sites/[id]/LineSection.svelte';
import DevicesSheet from '../../../src/routes/(console)/admin/lines/sites/[id]/DevicesSheet.svelte';

const api = vi.hoisted(() => ({
	createSite: vi.fn(),
	setSiteLine: vi.fn(),
	testSiteLine: vi.fn(),
	updateSite: vi.fn(),
	setSiteDevices: vi.fn(),
	allDevices: vi.fn(),
	allExtensions: vi.fn(),
	allDepartments: vi.fn(),
	siteCountries: vi.fn(),
	listSites: vi.fn()
}));
const dialogs = vi.hoisted(() => ({ confirm: vi.fn(async (_o: unknown) => true) }));
vi.mock('#lib/ui/dialogs.svelte.ts', () => dialogs);
vi.mock('../../../src/lib/api/sites.ts', async (orig) => ({
	...(await orig<typeof import('../../../src/lib/api/sites.ts')>()),
	createSite: api.createSite,
	setSiteLine: api.setSiteLine,
	testSiteLine: api.testSiteLine,
	updateSite: api.updateSite,
	setSiteDevices: api.setSiteDevices,
	allDevices: api.allDevices,
	siteCountries: api.siteCountries,
	listSites: api.listSites
}));
vi.mock('../../../src/lib/api/extensions.ts', async (orig) => ({
	...(await orig<typeof import('../../../src/lib/api/extensions.ts')>()),
	allExtensions: api.allExtensions
}));
vi.mock('../../../src/lib/api/departments.ts', async (orig) => ({
	...(await orig<typeof import('../../../src/lib/api/departments.ts')>()),
	allDepartments: api.allDepartments
}));

type Strings = Parameters<typeof setStrings>[2];
const stamp = '2026-12-06T10:00:00.000Z';

const site: Site = {
	id: '3',
	name: 'Potsdam',
	department_id: null,
	country: '',
	emergency_caller_id: '',
	enabled: true,
	settings: {
		sip_port: 5060,
		media_ports: '20000-20999',
		provisioning_port: 3377,
		provisioning_http_port: 0,
		pnp: false,
		log_level: 'info'
	},
	paired: false,
	gateway_host: '',
	gateway_lan_address: '',
	gateway_version: '',
	gateway_arch: '',
	paired_at: null,
	last_seen_at: null,
	last_address: '',
	code_expires_at: null,
	device_count: 0,
	phone_count: 0,
	state: 'not_paired',
	transport: '',
	connected_since: null,
	created_at: stamp,
	updated_at: stamp,
	emergency_line: null
};

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	api.allDepartments.mockResolvedValue([]);
	api.listSites.mockResolvedValue([]);
	api.siteCountries.mockResolvedValue({
		server_country: 'DE',
		server_emergency_numbers: ['110', '112'],
		items: [
			{ country: 'AT', emergency_numbers: ['112', '122', '133', '144'] },
			{ country: 'DE', emergency_numbers: ['110', '112'] }
		]
	});
});

afterEach(() => {
	vi.clearAllMocks();
	session.isOwner = false;
	session.permissions = [];
});

describe('SiteSheet', () => {
	test('adds a site with the default gateway settings', async () => {
		api.createSite.mockResolvedValue(site);
		const onsaved = vi.fn();
		render(SiteSheet, { site: null, onclose: () => {}, onsaved });
		await fireEvent.input(screen.getByRole('textbox', { name: /^Name/ }), {
			target: { value: '  Potsdam ' }
		});
		await fireEvent.click(screen.getByRole('button', { name: en.sites.add }));
		await waitFor(() => expect(onsaved).toHaveBeenCalledWith(site));
		expect(api.createSite).toHaveBeenCalledWith({
			name: 'Potsdam',
			department_id: '',
			country: '',
			emergency_caller_id: '',
			enabled: true,
			settings: {
				sip_port: 5060,
				media_ports: '20000-20999',
				provisioning_port: 3377,
				provisioning_http_port: 0,
				pnp: false,
				log_level: 'info'
			}
		});
	});

	test("offers the server's country first and sends the one picked", async () => {
		api.updateSite.mockResolvedValue({ ...site, country: 'AT' });
		render(SiteSheet, { site, onclose: () => {}, onsaved: () => {} });
		const select = await screen.findByRole('combobox', { name: /^Country/ });
		const labels = [...select.querySelectorAll('option')].map((o) => o.textContent);
		expect(labels).toEqual(["The server's (Germany)", 'Austria']);
		await fireEvent.change(select, { target: { value: 'AT' } });
		await fireEvent.click(screen.getByRole('button', { name: en.sites.save }));
		await waitFor(() => expect(api.updateSite).toHaveBeenCalled());
		expect(api.updateSite.mock.calls[0]![1]).toMatchObject({ country: 'AT' });
		// The sheet named what changes before the save (P156c)
		expect(dialogs.confirm).toHaveBeenCalledWith(
			expect.objectContaining({
				title: 'Change the country to Austria?',
				message: 'This changes the country of Potsdam.',
				items: [
					'Phones there no longer reach an emergency service with 110.',
					'Phones there now also reach an emergency service with 122, 133, and 144.'
				],
				danger: true
			})
		);
	});

	test('names every site of the department and the numbers lost before a country change, and saves nothing when cancelled', async () => {
		session.isOwner = true;
		const vienna = { ...site, department_id: '7', country: 'AT' };
		api.allDepartments.mockResolvedValue([{ id: '7', name: 'Vienna' }]);
		api.listSites.mockResolvedValue([
			vienna,
			{ ...site, id: '9', name: 'Graz office', department_id: '7', country: 'AT' }
		]);
		dialogs.confirm.mockResolvedValueOnce(false);
		render(SiteSheet, { site: vienna, onclose: () => {}, onsaved: () => {} });
		await waitFor(() => expect(api.listSites).toHaveBeenCalled());
		const select = await screen.findByRole('combobox', { name: /^Country/ });
		await fireEvent.change(select, { target: { value: '' } });
		await fireEvent.click(screen.getByRole('button', { name: en.sites.save }));
		await waitFor(() => expect(dialogs.confirm).toHaveBeenCalled());
		expect(dialogs.confirm.mock.calls[0]![0]).toMatchObject({
			title: 'Change the country to Germany?',
			message: 'This changes the country of every site of the department: Potsdam and Graz office.',
			items: [
				'Phones there no longer reach an emergency service with 122, 133, and 144.',
				'Phones there now also reach an emergency service with 110.'
			]
		});
		expect(api.updateSite).not.toHaveBeenCalled();
	});

	test('a save that changes no country asks nothing', async () => {
		api.updateSite.mockResolvedValue(site);
		render(SiteSheet, { site, onclose: () => {}, onsaved: () => {} });
		await screen.findByRole('combobox', { name: /^Country/ });
		await fireEvent.input(screen.getByRole('textbox', { name: /^Name/ }), { target: { value: 'Potsdam 2' } });
		await fireEvent.click(screen.getByRole('button', { name: en.sites.save }));
		await waitFor(() => expect(api.updateSite).toHaveBeenCalled());
		expect(dialogs.confirm).not.toHaveBeenCalled();
	});

	test("takes the country of the department's sites and says what it applies to", async () => {
		session.isOwner = true;
		api.allDepartments.mockResolvedValue([{ id: '7', name: 'Vienna' }]);
		api.listSites.mockResolvedValue([
			site,
			{ ...site, id: '9', name: 'Graz office', department_id: '7', country: 'AT' }
		]);
		api.updateSite.mockResolvedValue(site);
		render(SiteSheet, { site, onclose: () => {}, onsaved: () => {} });
		const dept = await screen.findByRole('combobox', { name: /^Department/ });
		await waitFor(() => expect(api.listSites).toHaveBeenCalled());
		await fireEvent.change(dept, { target: { value: '7' } });
		const country = screen.getByRole('combobox', { name: /^Country/ }) as HTMLSelectElement;
		await waitFor(() => expect(country.value).toBe('AT'));
		expect(
			screen.getByText(/Applies to every site of this department: Potsdam and Graz office\./)
		).toBeInTheDocument();
		expect(
			screen.getByText(
				/If that line is down, only 112 still reaches an emergency service over the other lines \(Germany\)\./
			)
		).toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: en.sites.save }));
		await waitFor(() => expect(api.updateSite).toHaveBeenCalled());
		expect(api.updateSite.mock.calls[0]![1]).toMatchObject({ department_id: '7', country: 'AT' });
		// The move named the country the site takes and what changes (P156b)
		expect(dialogs.confirm).toHaveBeenCalledWith(
			expect.objectContaining({
				title: 'Move Potsdam to Vienna?',
				message: "Potsdam takes the country of the department's sites: Austria.",
				items: [
					'Phones there no longer reach an emergency service with 110.',
					'Phones there now also reach an emergency service with 122, 133, and 144.'
				]
			})
		);
	});

	test('says what is wrong and sends nothing', async () => {
		render(SiteSheet, { site, onclose: () => {}, onsaved: () => {} });
		await fireEvent.input(screen.getByRole('textbox', { name: /^Name/ }), { target: { value: ' ' } });
		await fireEvent.input(screen.getByRole('textbox', { name: /^Provisioning port/ }), {
			target: { value: '5060' }
		});
		await fireEvent.input(screen.getByRole('textbox', { name: /^Audio ports/ }), {
			target: { value: '20000' }
		});
		await fireEvent.click(screen.getByRole('button', { name: en.sites.save }));
		expect(await screen.findByText(en.sites.name_required)).toBeInTheDocument();
		expect(screen.getByText(en.sites.range_invalid)).toBeInTheDocument();
		await fireEvent.input(screen.getByRole('textbox', { name: /^Audio ports/ }), {
			target: { value: '20000-20999' }
		});
		await fireEvent.click(screen.getByRole('button', { name: en.sites.save }));
		expect(await screen.findByText(en.sites.ports_clash)).toBeInTheDocument();
		expect(api.updateSite).not.toHaveBeenCalled();
	});

	test('an edit sends the changed settings to the site', async () => {
		api.updateSite.mockResolvedValue(site);
		render(SiteSheet, { site, onclose: () => {}, onsaved: () => {} });
		await fireEvent.input(screen.getByRole('textbox', { name: /^SIP port/ }), { target: { value: '5062' } });
		await fireEvent.click(screen.getByRole('button', { name: en.sites.save }));
		await waitFor(() => expect(api.updateSite).toHaveBeenCalled());
		const [id, fields] = api.updateSite.mock.calls[0]!;
		expect(id).toBe('3');
		expect(fields.settings.sip_port).toBe(5062);
	});
});

describe('DevicesSheet', () => {
	const device = (id: string, kind: string, department: string, ext: string) => ({
		id,
		extension_id: ext,
		department_id: department,
		name: kind === 'web' ? 'Web caller' : 'Desk phone',
		kind,
		transport: 'udp',
		sip_username: `dev-${id}`,
		emergency_caller_id: '',
		enabled: true,
		credential_expires_at: null,
		client_kind: '',
		last_seen_at: null,
		created_at: stamp,
		updated_at: stamp
	});

	test('offers only devices the site may take and saves the ticked ones', async () => {
		api.allDevices.mockResolvedValue([
			device('40', 'desk_phone', '1', '7'),
			device('41', 'web', '1', '7'),
			device('42', 'desk_phone', '1', '8')
		]);
		api.allExtensions.mockResolvedValue([
			{ id: '7', number: '203', name: 'Lena Meyer' },
			{ id: '8', number: '204', name: 'Jonas Kraft' }
		]);
		api.setSiteDevices.mockResolvedValue([]);
		const onsaved = vi.fn();
		render(DevicesSheet, {
			site,
			current: [
				{
					device_id: '40',
					name: 'Desk phone',
					kind: 'desk_phone',
					extension_id: '7',
					extension_number: '203',
					extension_name: 'Lena Meyer',
					department_id: '1',
					enabled: true
				}
			],
			onclose: () => {},
			onsaved
		});
		const lena = await screen.findByRole('checkbox', { name: /203 Lena Meyer/ });
		expect(lena).toBeChecked();
		expect(screen.queryByRole('checkbox', { name: /Web caller/ })).toBeNull();
		await fireEvent.click(screen.getByRole('checkbox', { name: /204 Jonas Kraft/ }));
		await fireEvent.click(screen.getByRole('button', { name: en.sites.choose_save }));
		await waitFor(() => expect(onsaved).toHaveBeenCalled());
		expect(api.setSiteDevices).toHaveBeenCalledWith('3', ['40', '42']);
	});

	test('says why the save failed and keeps the sheet', async () => {
		api.allDevices.mockResolvedValue([device('40', 'desk_phone', '1', '7')]);
		api.allExtensions.mockResolvedValue([{ id: '7', number: '203', name: 'Lena Meyer' }]);
		api.setSiteDevices.mockRejectedValue(new Error('This device belongs to another site.'));
		const onsaved = vi.fn();
		render(DevicesSheet, { site, current: [], onclose: () => {}, onsaved });
		await fireEvent.click(await screen.findByRole('checkbox', { name: /203 Lena Meyer/ }));
		await fireEvent.click(screen.getByRole('button', { name: en.sites.choose_save }));
		expect(await screen.findByText('This device belongs to another site.')).toBeInTheDocument();
		expect(onsaved).not.toHaveBeenCalled();
	});
});

describe('LineSection', () => {
	const line = { address: '192.168.1.30', port: 5060, user: 'gateway', has_password: true, calls: 1 };
	const show = (over: Partial<Site>, status: SiteLineStatus | null = null, onsaved = vi.fn()) => {
		render(LineSection, {
			site: { ...site, ...over },
			status,
			canEdit: true,
			busy: '',
			act: async (_name: string, run: () => Promise<string>) => void (await run()),
			onsaved,
			ontested: () => {}
		});
		return onsaved;
	};
	const type = (name: RegExp, value: string) =>
		fireEvent.input(screen.getByRole('textbox', { name }), { target: { value } });
	const password = () => screen.getByLabelText(/^Password/);

	test('says what emergency calls need without a line, and adds one that asks for no password', async () => {
		api.setSiteLine.mockResolvedValue({ ...site, emergency_line: line });
		const onsaved = show({});
		expect(screen.getByText(en.sites.line_none)).toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: en.sites.line_add }));
		expect(screen.queryByRole('textbox', { name: /^User name/ })).toBeNull();
		expect(screen.queryByText(/emergency numbers of the site's country/)).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: en.sites.save }));
		expect(await screen.findByText(en.sites.line_address_invalid)).toBeInTheDocument();
		await type(/^Address of the device/, ' 192.168.1.30 ');
		await fireEvent.click(screen.getByRole('button', { name: en.sites.save }));
		await waitFor(() => expect(onsaved).toHaveBeenCalled());
		expect(api.setSiteLine).toHaveBeenCalledWith('3', {
			address: '192.168.1.30',
			port: 5060,
			user: '',
			password: '',
			calls: 1
		});
	});

	test('says which numbers use the line at a site with a country of its own', async () => {
		show({ country: 'AT' });
		await fireEvent.click(screen.getByRole('button', { name: en.sites.line_add }));
		expect(
			screen.getByText(/Only the emergency numbers of the site's country \(Austria\) go out over this line/)
		).toBeInTheDocument();
	});

	test('keeps the saved password for the same device only', async () => {
		api.setSiteLine.mockResolvedValue({ ...site, emergency_line: line });
		const onsaved = show({ emergency_line: line });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
		expect(screen.getByText(en.lines.password_kept)).toBeInTheDocument();
		await type(/^Address of the device/, '192.168.1.31');
		await fireEvent.click(screen.getByRole('button', { name: en.sites.save }));
		expect(await screen.findByText(en.sites.line_password_required)).toBeInTheDocument();
		expect(api.setSiteLine).not.toHaveBeenCalled();
		await type(/^Address of the device/, '192.168.1.30');
		await fireEvent.click(screen.getByRole('button', { name: en.sites.save }));
		await waitFor(() => expect(onsaved).toHaveBeenCalled());
		expect(api.setSiteLine.mock.calls[0]![1]).not.toHaveProperty('password');
		await fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
		await fireEvent.input(password(), { target: { value: 'test-only-line-password' } });
		await fireEvent.click(screen.getByRole('button', { name: en.sites.save }));
		await waitFor(() => expect(api.setSiteLine).toHaveBeenCalledTimes(2));
		expect(api.setSiteLine.mock.calls[1]![1]).toMatchObject({ password: 'test-only-line-password' });
	});

	test("shows the line's state and the last test call while the gateway is there", async () => {
		const test = { number: '+493023125000', at: stamp, outcome: 'failed' as const, reason: '', status: 486 };
		const status: SiteLineStatus = { state: 'silent', status: 0, checked_at: stamp, test };
		show({ emergency_line: line, state: 'connected' }, status);
		expect(screen.getByText(en.sites.line_silent)).toBeInTheDocument();
		expect(screen.getByText(/The line refused the call \(486\)/)).toBeInTheDocument();
		api.testSiteLine.mockResolvedValue(status);
		await fireEvent.click(screen.getByRole('button', { name: en.sites.line_test }));
		await type(/^Number to call/, '+49 30 23125000');
		await fireEvent.click(screen.getByRole('button', { name: 'Call' }));
		await waitFor(() => expect(api.testSiteLine).toHaveBeenCalledWith('3', '+49 30 23125000'));
	});

	test('a gateway that is away has no state of the line and makes no test call', () => {
		show(
			{ emergency_line: line, state: 'disconnected' },
			{ state: 'unknown', status: 0, checked_at: null, test: null }
		);
		expect(screen.queryByText(en.sites.line_unknown)).toBeNull();
		expect(screen.getByRole('button', { name: en.sites.line_test })).toBeDisabled();
	});
});

test('the code dialog shows the code and both command lines', () => {
	const code: SiteCode = {
		site_id: '3',
		code: 'KQ7M-2XJD-8RTW-4PLN-6HCV',
		expires_at: '2026-12-07T10:00:00.000Z',
		server: 'https://pbx.fernhill.example',
		pin: 'sha256:00',
		pair_command: 'neopbx-sbc pair --server https://pbx.fernhill.example --code KQ7M-2XJD-8RTW-4PLN-6HCV',
		install_command:
			'curl -fsSL https://pbx.fernhill.example/sbc/install.sh | sudo sh -s -- --code KQ7M-2XJD-8RTW-4PLN-6HCV'
	};
	render(CodeDialog, { code, name: 'Potsdam', onclose: () => {} });
	expect(screen.getByText('Pair the gateway of Potsdam')).toBeInTheDocument();
	expect(screen.getByText(code.code)).toBeInTheDocument();
	expect(screen.getByText(code.install_command)).toBeInTheDocument();
	expect(screen.getByText(code.pair_command)).toBeInTheDocument();
	expect(screen.getByText(en.sites.code_secret)).toBeInTheDocument();
});
