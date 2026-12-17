/**
 * The parts of own devices with the real English strings
 * (docs/own-devices.md): the strip for a call on another device with Take it
 * here (DeskCallStrip), the call screen's Move this call (CallPanel +
 * MoveCallSheet), and Your devices (OwnDevices).
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { OwnDevice } from '../../../src/lib/api/owndevices.ts';
import CallPanel from '../../../src/lib/caller/CallPanel.svelte';
import DeskCallStrip from '../../../src/lib/caller/DeskCallStrip.svelte';
import MoveCallSheet from '../../../src/lib/caller/MoveCallSheet.svelte';
import type { CallFeatures, CallView } from '../../../src/lib/caller/types.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { deviceDetail, kindKey } from '../../../src/lib/webcaller/owndevices.ts';

const api = vi.hoisted(() => ({
	list: vi.fn(),
	rename: vi.fn(),
	remove: vi.fn()
}));
vi.mock('../../../src/lib/api/owndevices.ts', async (orig) => ({
	...(await orig<object>()),
	listMyDevices: api.list,
	renameMyDevice: api.rename,
	removeMyDevice: api.remove
}));
const dialogs = vi.hoisted(() => ({ confirm: vi.fn(), prompt: vi.fn() }));
vi.mock('#lib/ui/dialogs.svelte.ts', async (orig) => ({
	...(await orig<object>()),
	confirm: dialogs.confirm,
	prompt: dialogs.prompt
}));

const { default: OwnDevices } = await import('../../../src/lib/webcaller/OwnDevices.svelte');

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	api.list.mockReset();
	api.rename.mockReset();
	api.remove.mockReset();
	dialogs.confirm.mockReset();
	dialogs.prompt.mockReset();
});

afterEach(() => {
	vi.useRealTimers();
});

describe('DeskCallStrip', () => {
	test('says where the call is and takes it here', async () => {
		const ontake = vi.fn();
		render(DeskCallStrip, { device: 'Desk phone', name: 'Ben Kohl', ontake });
		expect(screen.getByRole('group', { name: 'In a call on your Desk phone' })).toHaveTextContent('Ben Kohl');
		await fireEvent.click(screen.getByRole('button', { name: 'Take it here' }));
		expect(ontake).toHaveBeenCalledOnce();
	});

	test('says that it takes the call while ringing, and why not when it failed', async () => {
		const { rerender } = render(DeskCallStrip, {
			device: 'Desk phone',
			name: 'Ben Kohl',
			busy: true,
			status: 'Taking the call…',
			ontake: () => undefined
		});
		expect(screen.getByRole('status')).toHaveTextContent('Taking the call…');
		expect(screen.getByRole('button', { name: 'Take it here' })).toBeDisabled();
		await rerender({
			device: 'Desk phone',
			name: 'Ben Kohl',
			busy: false,
			status: 'The call could not be taken. It stays on Desk phone.',
			error: true,
			ontake: () => undefined
		});
		expect(screen.getByRole('status')).toHaveTextContent(
			'The call could not be taken. It stays on Desk phone.'
		);
		expect(screen.getByRole('button', { name: 'Take it here' })).toBeEnabled();
	});

	test('cannot take while this device is not registered', () => {
		render(DeskCallStrip, {
			device: 'Desk phone',
			name: 'Ben Kohl',
			disabled: true,
			ontake: () => undefined
		});
		expect(screen.getByRole('button', { name: 'Take it here' })).toBeDisabled();
	});
});

const baseCall: CallView = {
	id: 'c1',
	name: 'Ben Kohl',
	meta: 'You called 202',
	seconds: 12,
	stateWord: '',
	held: false,
	heldSeconds: null,
	muted: false,
	reconnectingSeconds: null,
	quality: 'good',
	weakText: '',
	recordingSeconds: null,
	talking: true,
	movedTo: null
};

const baseFeatures: CallFeatures = {
	record: false,
	join: false,
	noise: null,
	move: true,
	mini: false,
	tips: false,
	keypad: true
};

function callHandlers() {
	return {
		mute: vi.fn(),
		hold: vi.fn(),
		keypad: vi.fn(),
		audio: vi.fn(),
		transfer: vi.fn(),
		add: vi.fn(),
		record: vi.fn(),
		hangup: vi.fn(),
		swap: vi.fn(),
		join: vi.fn(),
		completeTransfer: vi.fn(),
		answerWaiting: vi.fn(),
		declineWaiting: vi.fn(),
		noise: vi.fn(),
		move: vi.fn(),
		moveBack: vi.fn(),
		mini: vi.fn()
	};
}

test('a call that may carry video has the camera next to Mute, the far picture large and the own small (#396)', async () => {
	const on = { ...callHandlers(), camera: vi.fn() };
	const own = {} as MediaStream;
	const far = {} as MediaStream;
	const { rerender, unmount } = render(CallPanel, {
		call: baseCall,
		features: baseFeatures,
		video: { on: false, busy: false, own: null, far: null },
		on
	});
	const controls = screen.getByRole('group', { name: 'Call controls' });
	const names = within(controls)
		.getAllByRole('button')
		.map((b) => b.getAttribute('aria-label') ?? b.textContent?.trim());
	expect(names.indexOf('Camera')).toBe(names.indexOf('Mute') + 1);
	expect(screen.getByRole('button', { name: 'Camera' })).toHaveAttribute('aria-pressed', 'false');
	expect(document.querySelectorAll('video')).toHaveLength(0);
	await fireEvent.click(screen.getByRole('button', { name: 'Camera' }));
	expect(on.camera).toHaveBeenCalledOnce();
	await rerender({ call: baseCall, features: baseFeatures, video: { on: true, busy: false, own, far }, on });
	expect(screen.getByRole('button', { name: 'Camera' })).toHaveAttribute('aria-pressed', 'true');
	expect(document.querySelector('video.far')).toHaveAttribute('aria-label', 'Ben Kohl');
	expect(document.querySelector('video.own')).toHaveAttribute('aria-label', 'Your camera');
	unmount();
	// An audio call: no camera, no pictures
	render(CallPanel, { call: baseCall, features: baseFeatures, on });
	expect(screen.queryByRole('button', { name: 'Camera' })).toBeNull();
	expect(document.querySelectorAll('video')).toHaveLength(0);
});

test('the call screen says which number an outside call really shows (#402)', () => {
	const { unmount } = render(CallPanel, {
		call: { ...baseCall, shown: '+493023125002' },
		features: baseFeatures,
		on: callHandlers()
	});
	expect(screen.getByText('Shown: +49 30 23125 002')).toBeInTheDocument();
	unmount();
	render(CallPanel, { call: baseCall, features: baseFeatures, on: callHandlers() });
	expect(screen.queryByText(/^Shown:/)).toBeNull();
});

describe('Move this call', () => {
	test('shows Move this call only when enabled, disables it while ringing and shows the status line', async () => {
		const on = callHandlers();
		const { rerender, unmount } = render(CallPanel, {
			call: baseCall,
			features: baseFeatures,
			moveBusy: false,
			moveNote: null,
			on
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Move this call' }));
		expect(on.move).toHaveBeenCalledOnce();
		await rerender({
			call: baseCall,
			features: baseFeatures,
			moveBusy: true,
			moveNote: { message: 'Ringing on Desk phone…', error: false },
			on
		});
		expect(screen.getByRole('button', { name: 'Move this call' })).toBeDisabled();
		expect(screen.getByRole('status')).toHaveTextContent('Ringing on Desk phone…');
		await rerender({
			call: baseCall,
			features: baseFeatures,
			moveBusy: false,
			moveNote: { message: 'Desk phone is busy. The call stays here.', error: true },
			on
		});
		expect(screen.getByRole('status')).toHaveTextContent('Desk phone is busy. The call stays here.');
		unmount();
		render(CallPanel, { call: baseCall, features: { ...baseFeatures, move: false }, on });
		expect(screen.queryByRole('button', { name: 'Move this call' })).toBeNull();
	});

	// P84, P84a (#1883): an emergency call the far end can't hear says so in
	// a live region that is in the page empty first, so a screen reader
	// announces it; the action is outside the region and only while the
	// microphone is not on the call.
	test('an emergency call without the microphone says so in a live region and turns it on', async () => {
		const turnOn = vi.fn();
		const on = callHandlers();
		const { rerender } = render(CallPanel, {
			call: baseCall,
			features: baseFeatures,
			microphone: { off: false, missing: false, turnOn, busy: false },
			on
		});
		const region = screen.getAllByRole('status').find((e) => e.classList.contains('mic-off'))!;
		expect(region).toHaveTextContent('');
		expect(screen.queryByRole('button', { name: 'Turn on microphone' })).toBeNull();
		await rerender({
			call: baseCall,
			features: baseFeatures,
			microphone: { off: true, missing: true, turnOn, busy: false },
			on
		});
		// The same element, now filled
		expect(region).toHaveTextContent("The microphone is off: the emergency service can't hear you.");
		const button = screen.getByRole('button', { name: 'Turn on microphone' });
		expect(region.contains(button)).toBe(false);
		await fireEvent.click(button);
		expect(turnOn).toHaveBeenCalledOnce();
		// The microphone is on the call but the call is on hold: the note
		// stays, the action goes
		await rerender({
			call: baseCall,
			features: baseFeatures,
			microphone: { off: true, missing: false, turnOn, busy: false },
			on
		});
		expect(region).toHaveTextContent("can't hear you");
		expect(screen.queryByRole('button', { name: 'Turn on microphone' })).toBeNull();
	});

	test('MoveCallSheet picks another device or mobile and greys out the current device', async () => {
		const onpick = vi.fn();
		render(MoveCallSheet, {
			devices: [
				{ id: '7', name: 'Desk phone', kind: 'desk', detail: 'Desk phone', current: false },
				{ id: '__mobile__', name: 'My mobile', kind: 'mobile', detail: '', current: false },
				{ id: '12', name: 'Chrome on Linux', kind: 'web', detail: '', current: true }
			],
			picked: null,
			onpick
		});
		expect(screen.getByRole('radio', { name: /Chrome on Linux/ })).toHaveAttribute('aria-disabled', 'true');
		await fireEvent.click(screen.getByRole('radio', { name: /Desk phone/ }));
		expect(onpick).toHaveBeenCalledWith('7');
		await fireEvent.click(screen.getByRole('radio', { name: /My mobile/ }));
		expect(onpick).toHaveBeenLastCalledWith('__mobile__');
	});
});

function device(change: Partial<OwnDevice>): OwnDevice {
	return {
		id: '1',
		name: 'Desk phone',
		kind: 'desk_phone',
		client_kind: '',
		own: false,
		enabled: true,
		registered: true,
		last_seen_at: null,
		created_at: '2026-12-01T09:00:00.000Z',
		...change
	};
}

function page(items: OwnDevice[]) {
	return { items, total: items.length, limit: 500, offset: 0 };
}

describe('Your devices', () => {
	const devices = [
		device({}),
		device({
			id: '12',
			name: 'Chrome on Windows',
			kind: 'web',
			client_kind: 'web',
			own: true,
			registered: false,
			last_seen_at: new Date().toISOString()
		})
	];

	test("lists every device; only the person's own have actions", async () => {
		api.list.mockResolvedValue(page(devices));
		render(OwnDevices, { thisDevice: '12' });
		const list = await screen.findByRole('list', { name: 'Your devices' });
		const rows = within(list).getAllByRole('listitem');
		expect(rows).toHaveLength(2);
		expect(
			within(rows[0]!).getByText('Desk phone, connected. Set up by an administrator.')
		).toBeInTheDocument();
		expect(within(rows[0]!).queryByRole('button', { name: /Actions for/ })).toBeNull();
		expect(
			within(rows[1]!).getByText(/^This device\. Browser, not connected\. Last used .+\.$/)
		).toBeInTheDocument();
		expect(
			within(rows[1]!).getByRole('button', { name: 'Actions for Chrome on Windows' })
		).toBeInTheDocument();
	});

	test('renames a device and says so', async () => {
		api.list.mockResolvedValue(page(devices));
		api.rename.mockResolvedValue({ ...devices[1], name: 'Office PC' });
		dialogs.prompt.mockResolvedValue('Office PC');
		const onchange = vi.fn();
		render(OwnDevices, { thisDevice: '12', onchange });
		await fireEvent.click(await screen.findByRole('button', { name: 'Actions for Chrome on Windows' }));
		await fireEvent.click(within(await screen.findByRole('menu')).getByRole('menuitem', { name: 'Rename…' }));
		await waitFor(() => expect(api.rename).toHaveBeenCalledWith('12', 'Office PC'));
		await waitFor(() => expect(screen.getByText('The device is now called Office PC.')).toBeInTheDocument());
		expect(onchange).toHaveBeenCalled();
	});

	test('removes a device only after the question', async () => {
		api.list.mockResolvedValue(page(devices));
		api.remove.mockResolvedValue(undefined);
		dialogs.confirm.mockResolvedValueOnce(false).mockResolvedValueOnce(true);
		render(OwnDevices, {});
		const open = async () => {
			await fireEvent.click(await screen.findByRole('button', { name: 'Actions for Chrome on Windows' }));
			await fireEvent.click(
				within(await screen.findByRole('menu')).getByRole('menuitem', { name: 'Remove…' })
			);
		};
		await open();
		await waitFor(() => expect(dialogs.confirm).toHaveBeenCalledTimes(1));
		expect(api.remove).not.toHaveBeenCalled();
		await open();
		await waitFor(() => expect(api.remove).toHaveBeenCalledWith('12'));
		await waitFor(() => expect(screen.getByText('Chrome on Windows was removed.')).toBeInTheDocument());
		expect(dialogs.confirm.mock.calls[0]?.[0]).toMatchObject({
			title: 'Remove Chrome on Windows?',
			danger: true
		});
	});

	test('a refused removal says why', async () => {
		const { ApiError } = await import('../../../src/lib/api/client.ts');
		api.list.mockResolvedValue(page(devices));
		api.remove.mockRejectedValue(
			new ApiError('An administrator manages this device. Ask them to change or remove it.', 409, {
				code: 'device_not_own'
			})
		);
		dialogs.confirm.mockResolvedValue(true);
		render(OwnDevices, {});
		await fireEvent.click(await screen.findByRole('button', { name: 'Actions for Chrome on Windows' }));
		await fireEvent.click(within(await screen.findByRole('menu')).getByRole('menuitem', { name: 'Remove…' }));
		await waitFor(() => expect(screen.getByText(/An administrator manages this device/)).toBeInTheDocument());
	});

	test('loads again once this browser became a device', async () => {
		api.list.mockResolvedValueOnce(page([devices[0]!])).mockResolvedValue(page(devices));
		const { rerender } = render(OwnDevices, { thisDevice: null });
		await waitFor(() => expect(screen.getAllByRole('listitem')).toHaveLength(1));
		await rerender({ thisDevice: '12' });
		await waitFor(() => expect(screen.getAllByRole('listitem')).toHaveLength(2));
		expect(screen.getByText(/This device\./)).toBeInTheDocument();
		expect(api.list).toHaveBeenCalledTimes(2);
	});

	test('loading, empty and error states each say one sentence', async () => {
		let resolve: (v: unknown) => void = () => {};
		api.list.mockReturnValue(new Promise((r) => (resolve = r)));
		const { unmount } = render(OwnDevices, {});
		expect(screen.getByText('Loading your devices…')).toBeInTheDocument();
		resolve(page([]));
		await waitFor(() => expect(screen.getByText('No device is set up for you yet.')).toBeInTheDocument());
		unmount();
		api.list.mockRejectedValueOnce(new Error('down')).mockResolvedValueOnce(page(devices));
		render(OwnDevices, {});
		await waitFor(() => expect(screen.getByText('Your devices could not be loaded.')).toBeInTheDocument());
		await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
		await waitFor(() => expect(screen.getAllByRole('listitem')).toHaveLength(2));
	});
});

test('kindKey names a device by what made it, else by what it is', () => {
	expect(kindKey({ kind: 'web', client_kind: 'desktop' })).toBe('own_devices.kind_desktop');
	expect(kindKey({ kind: 'app', client_kind: 'mobile' })).toBe('own_devices.kind_app');
	expect(kindKey({ kind: 'web', client_kind: 'web' })).toBe('own_devices.kind_web');
	expect(kindKey({ kind: 'desk_phone', client_kind: '' })).toBe('own_devices.kind_desk_phone');
	expect(kindKey({ kind: 'adapter', client_kind: '' })).toBe('own_devices.kind_other');
});

test('deviceDetail writes one muted sentence for each device', () => {
	const tr = (key: string, params?: Record<string, string>) => {
		const map: Record<string, string> = {
			'own_devices.this_device': 'This device',
			'own_devices.kind_web': 'Browser',
			'own_devices.kind_desk_phone': 'Desk phone',
			'own_devices.detail_connected': `${params?.kind}, connected`,
			'own_devices.detail_not_connected': `${params?.kind}, not connected`,
			'own_devices.last_seen': `Last used ${params?.time}`,
			'own_devices.managed': 'Set up by an administrator'
		};
		return map[key] ?? key;
	};
	expect(
		deviceDetail(
			{
				kind: 'web',
				client_kind: 'web',
				registered: false,
				last_seen_at: '2026-12-07T12:05:00.000Z',
				own: true
			},
			true,
			tr,
			() => '07.12.2026, 12:05'
		)
	).toBe('This device. Browser, not connected. Last used 07.12.2026, 12:05.');
	expect(
		deviceDetail(
			{ kind: 'desk_phone', client_kind: '', registered: true, last_seen_at: null, own: false },
			false,
			tr,
			() => ''
		)
	).toBe('Desk phone, connected. Set up by an administrator.');
});
