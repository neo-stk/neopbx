/**
 * The layers that float over the Admin pages stay flat inside
 * (design/console/README.md, "Flat"): a dialog, a sheet or a menu keeps one
 * quiet surface, and nothing in it is a card, a box with a bar at its edge
 * or an outlined button. flat.spec.ts walks the pages; this opens their
 * layers, one by one, at 1440 px in light and at 390 px in dark, and checks
 * only what is inside the open layer.
 */
import type { Page } from '@playwright/test';
import { test, expect } from '../fixtures.ts';
import { UI } from '../roles.ts';
import { ALLOW, findFlatViolations } from './flat-rules.ts';

/** What floats: dialogs and sheets (role dialog), menus and listboxes */
const LAYER = '[role="dialog"], [role="alertdialog"], [role="menu"], dialog[open]';

type Layer = {
	/** Where it opens from */
	page: string;
	/** What a person does to open it, from the page as it loaded */
	open: (page: Page) => Promise<void>;
};

const button = (name: string | RegExp) => async (page: Page) => {
	await page
		.locator('main')
		.getByRole('button', { name, exact: typeof name === 'string' })
		.first()
		.click();
};

/** Opens the first row (a link, or a table row's button) under main whose text matches, then does `then` */
const viaRow =
	(row: string | RegExp, then: (page: Page) => Promise<void>) =>
	async (page: Page): Promise<void> => {
		const main = page.locator('main');
		await main
			.getByRole('link', { name: row })
			.or(main.getByRole('button', { name: row }))
			.first()
			.click();
		await expect(page.locator('main h1')).toBeVisible();
		await settle(page);
		await then(page);
	};

const LAYERS: Record<string, Layer> = {
	'People: add a person': { page: '/admin/people', open: button('Add a person') },
	"A person's more menu": { page: '/admin/people', open: viaRow(/Ben Schulz/, button('More')) },
	"A person's new device": { page: '/admin/people', open: viaRow(/Ben Schulz/, button('Add device')) },
	"A person's device menu": {
		page: '/admin/people',
		open: viaRow(/Ben Schulz/, button(/^Actions for /))
	},
	"A person's departments": {
		page: '/admin/people',
		open: viaRow(/Ben Schulz/, button('Add to department'))
	},
	'Departments: add a department': { page: '/admin/people/departments', open: button('Add department') },
	'A department: add a member': {
		page: '/admin/people/departments',
		open: viaRow(/^Support/, button('Add member'))
	},
	'Roles: new role': { page: '/admin/people/roles', open: button('New role') },
	'Numbers: add numbers': { page: '/admin/incoming-calls', open: button('Add numbers') },
	"A number's settings": {
		page: '/admin/incoming-calls',
		open: viaRow(/^\+49 30 23125 000/, button('Number settings'))
	},
	'Office hours: add office hours': {
		page: '/admin/incoming-calls/office-hours',
		open: button('Add office hours')
	},
	'Office hours: add a holiday': {
		page: '/admin/incoming-calls/office-hours',
		open: viaRow(/^Fernhill IT office hours/, button('Add holiday'))
	},
	'Menus: add a menu': { page: '/admin/incoming-calls/menus', open: button('Add menu') },
	'Ring groups: add a ring group': {
		page: '/admin/incoming-calls/ring-groups',
		open: button('Add ring group')
	},
	'Queues: add a queue': { page: '/admin/incoming-calls/queues', open: button('Add queue') },
	'Announcements: add a class': { page: '/admin/incoming-calls/announcements', open: button('Add class') },
	'Shared voicemail: add a mailbox': {
		page: '/admin/incoming-calls/voicemail',
		open: button('Add shared mailbox')
	},
	'Fax boxes: add a box': { page: '/supervisor/calls/faxes?tab=boxes', open: button('Add a box') },
	'Faxes: send a fax': { page: '/supervisor/calls/faxes', open: button('Send a fax') },
	'Lines: add a provider': { page: '/admin/lines', open: button('Add provider') },
	'Outgoing rules: add an outbound rule': {
		page: '/admin/lines/outgoing-rules',
		open: button('Add outbound rule')
	},
	'Outgoing rules: add an inbound rule': {
		page: '/admin/lines/outgoing-rules',
		open: button('Add inbound rule')
	},
	'Outgoing rules: block a number': { page: '/admin/lines/outgoing-rules', open: button('Block a number') },
	'Outgoing rules: refuse a range': { page: '/admin/lines/outgoing-rules', open: button('Refuse a range') },
	"Emergency calls: a department's route": { page: '/admin/lines/emergency', open: button(/^Edit/) },
	'Sites: add a site': { page: '/admin/lines/sites', open: button('Add site') },
	'Links: pair with a code': { page: '/admin/lines/sites', open: button('Pair with a code…') },
	'Links: add a bridge': { page: '/admin/lines/sites', open: button('Add bridge') },
	'Desk phones: add a phone': { page: '/admin/devices', open: button('Add phone') },
	'Rooms and doors: add an extension': { page: '/admin/devices/rooms', open: button('Add extension') },
	'Rooms and doors: more': { page: '/admin/devices/rooms', open: button('More') },
	'Conference rooms: add a room': { page: '/admin/devices/conferences', open: button('Add room') },
	'Live chat: add a widget': { page: '/admin/messaging/live-chat', open: button('Add widget') },
	'SMS: add a number': { page: '/admin/messaging/sms', open: button('Add a number') },
	'Discord: add a channel': { page: '/admin/messaging/discord', open: button('Add a channel') },
	'Backup: add a target': { page: '/admin/settings/backup', open: button('Add target') },
	'Backup: upload a backup': { page: '/admin/settings/backup', open: button('Upload backup…') },
	'Recording: add a rule': { page: '/admin/settings/recording', open: button('Add rule') },
	'Integrations: add a lookup provider': {
		page: '/admin/settings/integrations',
		open: button('Add provider')
	},
	'Integrations: new token': { page: '/admin/settings/integrations', open: button('New token') },
	'Integrations: add a webhook': { page: '/admin/settings/integrations', open: button('Add webhook') },
	'Integrations: connect a Discord bot': {
		page: '/admin/settings/integrations',
		open: button('Connect a bot')
	},
	'Integrations: add a route point': {
		page: '/admin/settings/integrations',
		open: button('Add route point')
	},
	'Call flows: add a call flow': { page: '/admin/incoming-calls/call-flows', open: button('Add call flow') },
	'A call flow: add a step': {
		page: '/admin/incoming-calls/call-flows',
		open: inFlow(button(/^Add step after/))
	},
	'A call flow: try it': { page: '/admin/incoming-calls/call-flows', open: inFlow(button('Try it')) },
	'A call flow: publish': { page: '/admin/incoming-calls/call-flows', open: inFlow(button('Publish…')) },
	'A call flow: more': { page: '/admin/incoming-calls/call-flows', open: inFlow(button('More')) }
};

/** Opens the seeded flow "Order line" from the call flows' list (its rows are table rows), then does `then` */
function inFlow(then: (page: Page) => Promise<void>) {
	return async (page: Page): Promise<void> => {
		await page
			.locator('main')
			.getByRole('row', { name: /Order line/ })
			.click();
		await expect(page.locator('main h1')).toHaveText('Order line');
		await settle(page);
		await then(page);
	};
}

async function settle(page: Page): Promise<void> {
	await expect(page.locator('main').getByRole('heading').first()).toBeVisible({ timeout: 15_000 });
	await page
		.waitForFunction(() => !document.querySelector('[aria-busy="true"]'), undefined, { timeout: 5_000 })
		.catch(() => undefined);
}

test.describe('layers over the Admin pages', () => {
	test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
	// The layers are looked at, not used; the stack without Asterisk refuses some requests
	test.use({ allowProblems: /./, actionTimeout: 15_000 });
	test.describe.configure({ mode: 'parallel' });

	const RUNS = [
		{ width: 1440, height: 900, scheme: 'light' as const },
		{ width: 390, height: 844, scheme: 'dark' as const }
	];
	for (const run of RUNS) {
		test(`dialogs, sheets and menus at ${run.width} px in ${run.scheme} are flat inside`, async ({
			page
		}) => {
			test.setTimeout(10 * 60_000);
			await page.setViewportSize({ width: run.width, height: run.height });
			await page.emulateMedia({ colorScheme: run.scheme, reducedMotion: 'reduce' });
			const found: string[] = [];
			for (const [name, layer] of Object.entries(LAYERS)) {
				await page.goto(`${UI}${layer.page}`);
				await settle(page);
				await layer.open(page);
				await expect(page.locator(LAYER).first(), `${name} opens`).toBeVisible();
				await page.mouse.move(1, run.height - 1);
				await page.waitForTimeout(250);
				for (const v of await page.evaluate(findFlatViolations, { allow: ALLOW, within: LAYER })) {
					found.push(`${name} ${v.kind}: ${v.path} (${v.why}) "${v.text}"`);
				}
			}
			expect(found, 'looks the Flat rules rule out').toEqual([]);
		});
	}
});

/**
 * The layers of the Supervisor and Phone pages (part 3 of the flat console),
 * checked the same way as the Admin ones above
 */
const MORE_LAYERS: Record<string, Layer> = {
	'Live: the people': { page: '/supervisor/live', open: button('People') },
	"Live: a queue's supervisors": { page: '/supervisor/live', open: button('Supervisors') },
	"Live: an agent's menu": { page: '/supervisor/live', open: button(/^Actions for /) },
	'Wallboard: add a wallboard': { page: '/supervisor/wallboard', open: button('Add wallboard') },
	"Wallboard: a board's menu": { page: '/supervisor/wallboard', open: button(/^Actions for /) },
	'Reports: schedule this report': { page: '/supervisor/reports', open: button('Schedule') },
	'Scheduled reports: schedule a report': {
		page: '/supervisor/reports?tab=scheduled',
		open: button('Schedule a report')
	},
	'Chat: new conversation': { page: '/phone/chat/manage', open: button('New conversation') },
	'Meetings: new meeting': { page: '/phone/meetings', open: button('New meeting') },
	'Voicemail: a message': { page: '/phone/voicemail/manage', open: viaRowButton(/^Lena Brandt/) },
	"Recordings: a recording's menu": { page: '/phone/recordings', open: button(/^Actions for the recording/) },
	'Status: add an exception': { page: '/phone/status', open: button('Add exception') },
	'Status: add a time': { page: '/phone/status', open: button('Add time') }
};

/** Opens a sheet by its row's name button (a voicemail message, a recording) */
function viaRowButton(row: RegExp) {
	return async (page: Page): Promise<void> => {
		await page.locator('main').getByRole('button', { name: row }).first().click();
	};
}

test.describe('layers over the Supervisor and Phone pages', () => {
	test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
	test.use({ allowProblems: /./, actionTimeout: 15_000 });
	test.describe.configure({ mode: 'parallel' });

	for (const run of [
		{ width: 1440, height: 900, scheme: 'light' as const },
		{ width: 390, height: 844, scheme: 'dark' as const }
	]) {
		test(`dialogs, sheets and menus at ${run.width} px in ${run.scheme} are flat inside`, async ({
			page
		}) => {
			test.setTimeout(10 * 60_000);
			await page.setViewportSize({ width: run.width, height: run.height });
			await page.emulateMedia({ colorScheme: run.scheme, reducedMotion: 'reduce' });
			const found: string[] = [];
			for (const [name, layer] of Object.entries(MORE_LAYERS)) {
				await page.goto(`${UI}${layer.page}`);
				await settle(page);
				await layer.open(page);
				await expect(page.locator(LAYER).first(), `${name} opens`).toBeVisible();
				await page.mouse.move(1, run.height - 1);
				await page.waitForTimeout(250);
				for (const v of await page.evaluate(findFlatViolations, { allow: ALLOW, within: LAYER })) {
					found.push(`${name} ${v.kind}: ${v.path} (${v.why}) "${v.text}"`);
				}
			}
			expect(found, 'looks the Flat rules rule out').toEqual([]);
		});
	}
});
