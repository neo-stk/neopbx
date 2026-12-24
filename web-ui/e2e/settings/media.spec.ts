/**
 * Settings › Media against a seeded server (.github/test-stack/up.sh):
 * what the seed set shows, a codec order and a STUN server that save and
 * stay after a reload, a server that is no address named at its field, a
 * trunk with settings of its own and back to the defaults, and the
 * warning for SRTP without TLS. Each test puts the server back as it
 * found it. A change from a browser session needs a step-up: the owner's
 * kept session proves its password before each test.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test media
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI } from '../roles.ts';
import { answerStepUps, bodyOf, confirm, dialog, nextRequest, rowMenu } from '../people/actions.ts';
import { expectToast } from '../ringgroups/actions.ts';
import { keepSettings, owner, ownerSteppedUp, saveChanges } from './actions.ts';
import { write } from '../stack.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

interface Profile {
	codecs: string[];
	srtp: string;
	tls: string;
	dtmf: string;
	nat: string;
}
interface Settings {
	kinds: { desk_phone: Profile } & Record<string, Profile>;
	stun_server: string;
	turn_server: string;
	turn_transports: string[];
	turn_tls_server: string;
}

async function openMedia(page: import('@playwright/test').Page): Promise<void> {
	await page.goto(`${UI}/settings?tab=media`);
	await expect(page.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible();
	await expect(
		page
			.getByRole('navigation', { name: 'Settings', exact: true })
			.getByRole('link', { name: 'Network and certificates' })
	).toHaveAttribute('aria-current', 'page');
	await expect(page.locator('#media-desk_phone')).toBeVisible();
}

test.beforeEach(async ({ page, baseURL }) => {
	await answerStepUps(page);
	await ownerSteppedUp(baseURL!);
});

test('shows the seeded desk phone settings, the STUN server and the desk phone of its own; axe finds nothing', async ({
	page
}) => {
	await openMedia(page);
	const desk = page.locator('#media-desk_phone');
	await expect(desk.getByRole('combobox', { name: 'Encrypted audio (SRTP)' })).toHaveValue('optional');
	await expect(desk.getByRole('combobox', { name: 'TLS' })).toHaveValue('optional');
	await expect(page.getByRole('textbox', { name: 'STUN server' })).toHaveValue('stun.example.net:3478');
	await expect(page.getByText(/Web callers always use HTTPS/)).toBeVisible();
	const own = page.getByRole('table', { name: 'Devices and trunks with their own settings' });
	await expect(own.getByRole('row').filter({ hasText: 'Desk phones' })).toContainText('DTMF: SIP INFO');
	await expectNoAxeViolations(page);
});

test('a codec order and a STUN server save and stay after a reload', async ({ page, baseURL }) => {
	await keepSettings(
		baseURL!,
		'/api/media/settings',
		(s: Settings) => ({ stun_server: s.stun_server, kinds: { desk_phone: s.kinds.desk_phone } }),
		async () => {
			await openMedia(page);
			const desk = page.locator('#media-desk_phone');
			await desk.getByRole('button', { name: 'Move G.722 (wideband) down' }).click();
			await page.getByRole('textbox', { name: 'STUN server' }).fill('stun server');
			await expect(page.getByText(/Use a host name or address with an optional port/)).toBeVisible();
			await page.getByRole('textbox', { name: 'STUN server' }).fill('stun2.example.net:3478');
			const sent = nextRequest(page, 'PATCH', /^\/api\/media\/settings$/);
			await saveChanges(page);
			const body = bodyOf(await sent);
			expect(body.stun_server).toBe('stun2.example.net:3478');
			expect((body.kinds as Settings['kinds']).desk_phone.codecs).toEqual(['alaw', 'g722', 'ulaw']);
			await page.reload();
			await expect(page.getByRole('textbox', { name: 'STUN server' })).toHaveValue('stun2.example.net:3478');
		}
	);
});

test.describe('a refusal', () => {
	test.use({ allowProblems: /http 400: PATCH .*\/api\/media\/settings$|status of 400/ });
	test('SRTP without TLS on desk phones is refused and named', async ({ page }) => {
		await openMedia(page);
		const desk = page.locator('#media-desk_phone');
		await desk.getByRole('combobox', { name: 'Encrypted audio (SRTP)' }).selectOption('required');
		await desk.getByRole('combobox', { name: 'TLS' }).selectOption('off');
		await page
			.getByRole('region', { name: 'Unsaved changes' })
			.getByRole('button', { name: 'Save changes' })
			.click();
		await expect(page.getByText(/SRTP needs TLS: the keys travel in the signalling/).first()).toBeVisible();
		await page.reload();
		await expect(desk.getByRole('combobox', { name: 'Encrypted audio (SRTP)' })).toHaveValue('optional');
	});
});

test('a trunk gets settings of its own and the defaults again', async ({ page }) => {
	await openMedia(page);
	await page.getByRole('button', { name: 'Add device or trunk…' }).click();
	const s = dialog(page, 'Settings of a device or trunk');
	await s.getByRole('radio', { name: /^Trunk/ }).check();
	await s.getByRole('combobox', { name: /^Trunk/ }).selectOption({ label: 'Main line' });
	await s.getByRole('combobox', { name: 'DTMF' }).selectOption('inband');
	await expectNoAxeViolations(page);
	const sent = nextRequest(page, 'PUT', /^\/api\/media\/trunks\/\d+$/);
	await s.getByRole('button', { name: 'Save' }).click();
	expect(bodyOf(await sent)).toMatchObject({ dtmf: 'inband' });
	await expectToast(page, 'Saved for Main line.');
	const own = page.getByRole('table', { name: 'Devices and trunks with their own settings' });
	await expect(own.getByRole('row', { name: /Main line/ })).toContainText('DTMF: In the audio');
	await rowMenu(page, 'Actions for Main line', 'Use the defaults…');
	await confirm(page, 'Use the defaults', 'Use the defaults');
	await expectToast(page, 'Main line uses the defaults again.');
	await expect(own.getByRole('row', { name: /Main line/ })).toHaveCount(0);
});

test.describe('as a manager', () => {
	test.use({ role: 'manager' });
	test('the media settings say no access', async ({ page }) => {
		await page.goto(`${UI}/settings?tab=media`);
		await expect(page.getByRole('heading', { level: 1, name: /permission|access/i })).toBeVisible();
	});
});

test('TURN over TLS: the ways to reach the relay and its TLS address save and stay after a reload', async ({
	page,
	baseURL
}) => {
	await keepSettings(
		baseURL!,
		'/api/media/settings',
		(s: Settings) => ({
			turn_server: s.turn_server,
			turn_transports: s.turn_transports,
			turn_tls_server: s.turn_tls_server
		}),
		async () => {
			await openMedia(page);
			const ways = page.getByRole('group', { name: 'Ways to reach the TURN server' });
			await expect(ways.getByRole('checkbox', { name: 'UDP' })).toBeChecked();
			await expect(ways.getByRole('checkbox', { name: 'TCP' })).toBeChecked();
			await expect(page.getByRole('textbox', { name: 'TLS address of the TURN server' })).toHaveCount(0);
			// None at all is not a choice
			await ways.getByRole('checkbox', { name: 'UDP' }).uncheck();
			await ways.getByRole('checkbox', { name: 'TCP' }).uncheck();
			await expect(page.getByText('Choose at least one way.')).toBeVisible();
			await ways.getByRole('checkbox', { name: 'TLS (turns:)' }).check();
			await ways.getByRole('checkbox', { name: 'UDP' }).check();
			await page.getByRole('textbox', { name: 'TURN server', exact: true }).fill('turn.example.net:3478');
			await page
				.getByRole('textbox', { name: 'TLS address of the TURN server' })
				.fill('turn.example.net:443');
			const sent = nextRequest(page, 'PATCH', /^\/api\/media\/settings$/);
			await saveChanges(page);
			const body = bodyOf(await sent);
			expect(body.turn_transports).toEqual(['udp', 'tls']);
			expect(body.turn_tls_server).toBe('turn.example.net:443');
			await page.reload();
			await expect(ways.getByRole('checkbox', { name: 'TLS (turns:)' })).toBeChecked();
			await expect(ways.getByRole('checkbox', { name: 'TCP' })).not.toBeChecked();
			await expect(page.getByRole('textbox', { name: 'TLS address of the TURN server' })).toHaveValue(
				'turn.example.net:443'
			);
			await expectNoAxeViolations(page);
		}
	);
});

test('a saved TURN shared secret can be removed, after asking (#475)', async ({ page, baseURL }) => {
	await keepSettings(
		baseURL!,
		'/api/media/settings',
		(s: Settings) => ({ turn_server: s.turn_server, turn_secret: '' }) as Partial<Settings>,
		async () => {
			const s = await owner(baseURL!);
			await write(s, 'PATCH', '/api/media/settings', {
				turn_server: 'turn.example.net:3478',
				turn_secret: 'e2e-turn-secret'
			});
			await s.ctx.dispose();
			await openMedia(page);
			const row = page.locator('#media-turn-secret');
			await expect(row.getByRole('textbox')).toHaveAttribute('placeholder', 'Saved, leave empty to keep');
			const sent = nextRequest(page, 'PATCH', /^\/api\/media\/settings$/);
			await row.getByRole('button', { name: 'Remove' }).click();
			await confirm(page, 'TURN shared secret: remove the saved value?', 'Remove');
			expect(bodyOf(await sent)).toEqual({ turn_secret: '' });
			await expectToast(page, 'TURN shared secret: removed.');
			await expect(row.getByRole('button', { name: 'Remove' })).toHaveCount(0);
			await page.reload();
			await expect(row.getByRole('textbox')).not.toHaveAttribute('placeholder', 'Saved, leave empty to keep');
		}
	);
});
