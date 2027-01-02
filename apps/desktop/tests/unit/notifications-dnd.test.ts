import { describe, expect, it } from 'vitest';
import {
	detectSystemDoNotDisturb,
	parseMacFocusAssertions,
	shouldShowIncomingCall,
	shouldSilenceSound,
	type DndProbeDeps
} from '../../src/dnd.ts';
import {
	actionFromNotificationIndex,
	buildIncomingNotification,
	RingingOrder
} from '../../src/notifications.ts';

const texts = {
	incomingTitle: 'Incoming call',
	incomingOn: (system: string) => `Incoming call on ${system}`,
	unknownCaller: 'Unknown caller',
	answer: 'Answer',
	decline: 'Decline'
};

describe('incoming call notifications and system do not disturb', () => {
	it('keeps the newest ring last across phone systems, also when a picture arrives late', () => {
		const order = new RingingOrder();
		const a = {
			system_id: 'a',
			system_name: 'Fernhill IT',
			call_id: '1',
			name: 'Lea Brandt',
			number: '202',
			multi_system: true,
			other_call_active: false
		};
		const b = { ...a, system_id: 'b', system_name: 'Branch Office', name: 'Jonas Weber' };
		order.update([b]);
		expect(order.update([a, b])).toEqual([b, a]);
		const pictured = { ...b, picture: 'data:image/png;base64,abc' };
		expect(order.update([a, pictured])).toEqual([pictured, a]);
		// Ended and rung again, it is the newest
		order.update([a]);
		expect(order.update([a, b])).toEqual([a, b]);
	});

	it('builds notifications with Answer and Decline actions and names the system when several exist', () => {
		const single = buildIncomingNotification({
			systemId: 's1',
			systemName: 'Fernhill IT',
			multiSystem: false,
			call: { call_id: 'c1', number: '+493023125417', name: 'Nordlicht' },
			dndActive: false,
			texts
		});
		expect(single.title).toBe('Incoming call');
		expect(single.body).toBe('Nordlicht, +49 30 23125 417');
		expect(single.body).not.toContain('·');
		expect(single.silent).toBe(false);
		expect(single.actions).toEqual([
			{ type: 'button', text: 'Answer' },
			{ type: 'button', text: 'Decline' }
		]);

		const multi = buildIncomingNotification({
			systemId: 's2',
			systemName: 'Branch',
			multiSystem: true,
			call: { call_id: 'c2', number: '', name: '' },
			dndActive: true,
			texts
		});
		expect(multi.title).toBe('Incoming call on Branch');
		expect(multi.body).toBe('Unknown caller');
		expect(multi.silent).toBe(true);

		expect(actionFromNotificationIndex(0)).toBe('answer');
		expect(actionFromNotificationIndex(1)).toBe('decline');
		expect(actionFromNotificationIndex(2)).toBeNull();
	});

	it('respects OS DND for sounds only and never suppresses incoming calls', () => {
		expect(shouldSilenceSound(true)).toBe(true);
		expect(shouldSilenceSound(false)).toBe(false);
		expect(shouldShowIncomingCall(true)).toBe(true);
		expect(shouldShowIncomingCall(false)).toBe(true);
	});

	it('detects DND on Windows, macOS and Linux and fails open on error', async () => {
		expect(parseMacFocusAssertions('{"data":[{"storeAssertionRecords":[{"id":"1"}]}]}')).toBe(true);
		expect(parseMacFocusAssertions('{"data":[{"storeAssertionRecords":[]}]}')).toBe(false);

		const ran: string[] = [];
		const program = 'C:\\Program Files\\NeoPBX\\resources\\fax-printer\\neopbx-fax-printer.exe';
		const windows = (answer: string): DndProbeDeps => ({
			platform: 'win32',
			homeDir: 'C:\\Users\\test',
			readFile: async () => '',
			exec: async (cmd, args) => {
				ran.push([cmd, ...args].join(' '));
				return answer;
			},
			faxPrinter: program
		});
		expect(await detectSystemDoNotDisturb(windows('on\r\n'))).toBe(true);
		expect(await detectSystemDoNotDisturb(windows('off\r\n'))).toBe(false);
		// The registry through the app's own program by its full path, never reg.exe
		expect(ran).toEqual([`${program} dnd`, `${program} dnd`]);
		expect(await detectSystemDoNotDisturb({ ...windows('on'), faxPrinter: undefined })).toBe(false);
		expect(
			await detectSystemDoNotDisturb({
				...windows('on'),
				exec: async () => {
					throw new Error('gone');
				}
			})
		).toBe(false);

		const macFocus: DndProbeDeps = {
			platform: 'darwin',
			homeDir: '/Users/test',
			readFile: async () => '{"data":[{"storeAssertionRecords":[{"assertionDetails":{}}]}]}',
			exec: async () => '0'
		};
		expect(await detectSystemDoNotDisturb(macFocus)).toBe(true);

		const gnomeDnd: DndProbeDeps = {
			platform: 'linux',
			homeDir: '/home/test',
			readFile: async () => '',
			exec: async (cmd) => (cmd === 'gsettings' ? 'false\n' : '')
		};
		expect(await detectSystemDoNotDisturb(gnomeDnd)).toBe(true);

		const failing: DndProbeDeps = {
			platform: 'linux',
			homeDir: '/home/test',
			readFile: async () => {
				throw new Error('blocked');
			},
			exec: async () => {
				throw new Error('missing');
			}
		};
		expect(await detectSystemDoNotDisturb(failing)).toBe(false);
	});
});
