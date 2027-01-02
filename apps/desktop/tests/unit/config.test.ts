import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterAll, describe, expect, it } from 'vitest';
import {
	callPageUrl,
	Config,
	DEFAULT_HOTKEYS,
	DEFAULTS,
	readCallPage,
	safeCallPageUrl,
	type Sealer
} from '../../src/config.ts';
import { LEGACY_PARTITION, LEGACY_SYSTEM_ID } from '../../src/systems.ts';

/** A key store that turns text around, so sealed text is not the address */
const sealer = (available = true): Sealer => ({
	isEncryptionAvailable: () => available,
	encryptString: (t) => Buffer.from([...t].reverse().join('') + '#sealed'),
	decryptString: (b) => {
		const s = b.toString();
		if (!s.endsWith('#sealed')) throw new Error('not sealed by this key');
		return [...s.slice(0, -7)].reverse().join('');
	}
});

const made: string[] = [];
const dir = () => {
	const d = fs.mkdtempSync(path.join(os.tmpdir(), 'neopbx-config-'));
	made.push(d);
	return d;
};
afterAll(() => {
	for (const d of made) fs.rmSync(d, { recursive: true, force: true });
});

describe('the settings', () => {
	it('start with the defaults', () => {
		expect(new Config(dir(), sealer()).load()).toEqual(DEFAULTS);
	});

	it('take fax printouts by default and remember opting out across restarts', () => {
		const folder = dir();
		const config = new Config(folder, sealer());
		expect(config.load().faxBackground).toBe(true);
		config.save({ ...DEFAULTS, faxBackground: false });
		expect(new Config(folder, sealer()).load().faxBackground).toBe(false);
	});

	it('remember across restarts that the fax printer was used', () => {
		const folder = dir();
		new Config(folder, sealer()).save({ ...DEFAULTS, faxUsed: true });
		expect(new Config(folder, sealer()).load().faxUsed).toBe(true);
	});

	it('keep every system address sealed by the system’s key store', () => {
		const d = dir();
		const c = new Config(d, sealer());
		c.save({
			...DEFAULTS,
			systems: [
				{
					id: 'sys_1',
					name: 'Fernhill IT',
					origin: 'https://pbx.example.com',
					partition: 'persist:neopbx-sys_1'
				},
				{
					id: 'sys_2',
					name: 'Branch',
					origin: 'https://pbx.example.org',
					partition: 'persist:neopbx-sys_2'
				}
			],
			activeSystemId: 'sys_2',
			defaultLinkSystemId: 'sys_1',
			launchAtLogin: true,
			callPageTrigger: 'answered'
		});
		const file = fs.readFileSync(path.join(d, 'settings.json'), 'utf8');
		expect(file).not.toContain('pbx.example.com');
		expect(file).not.toContain('pbx.example.org');
		expect(JSON.parse(file).version).toBe(2);
		expect(JSON.parse(file).sealed).toBe(true);

		const loaded = c.load();
		expect(loaded.systems).toEqual([
			{
				id: 'sys_1',
				name: 'Fernhill IT',
				origin: 'https://pbx.example.com',
				partition: 'persist:neopbx-sys_1'
			},
			{
				id: 'sys_2',
				name: 'Branch',
				origin: 'https://pbx.example.org',
				partition: 'persist:neopbx-sys_2'
			}
		]);
		expect(loaded.activeSystemId).toBe('sys_2');
		expect(loaded.defaultLinkSystemId).toBe('sys_1');
		expect(loaded.launchAtLogin).toBe(true);
		expect(loaded.callPageTrigger).toBe('answered');
		if (process.platform !== 'win32')
			expect(fs.statSync(path.join(d, 'settings.json')).mode & 0o777).toBe(0o600);
	});

	it('say plainly when the system has no key store, and ask again when the key changed', () => {
		const d = dir();
		new Config(d, sealer(false)).save({
			...DEFAULTS,
			systems: [
				{
					id: 'sys_1',
					name: 'Fernhill IT',
					origin: 'https://pbx.example.com',
					partition: 'persist:neopbx-sys_1'
				}
			],
			activeSystemId: 'sys_1'
		});
		expect(JSON.parse(fs.readFileSync(path.join(d, 'settings.json'), 'utf8'))).toMatchObject({
			version: 2,
			sealed: false,
			systems: [{ origin: 'https://pbx.example.com' }]
		});

		const other = dir();
		new Config(other, sealer()).save({
			...DEFAULTS,
			systems: [
				{
					id: 'sys_1',
					name: 'Fernhill IT',
					origin: 'https://pbx.example.com',
					partition: 'persist:neopbx-sys_1'
				}
			],
			activeSystemId: 'sys_1'
		});
		const broken: Sealer = {
			...sealer(),
			decryptString: () => {
				throw new Error('other key');
			}
		};
		const loaded = new Config(other, broken).load();
		expect(loaded.systems).toEqual([]);
		expect(loaded.activeSystemId).toBe('');
	});

	it('migrates a version 1 single-server settings file while keeping its partition', () => {
		const d = dir();
		const s = sealer();
		fs.writeFileSync(
			path.join(d, 'settings.json'),
			JSON.stringify({
				version: 1,
				server: s.encryptString('https://pbx.example.com').toString('base64'),
				sealed: true,
				launchAtLogin: true,
				protocols: false,
				hotkey: 'Ctrl+Alt+D',
				callPage: 'https://crm.example.com/find?q={number}',
				mini: { x: 420, y: 310 }
			})
		);
		const loaded = new Config(d, s).load();
		expect(loaded.systems).toEqual([
			{
				id: LEGACY_SYSTEM_ID,
				name: 'pbx.example.com',
				origin: 'https://pbx.example.com',
				partition: LEGACY_PARTITION
			}
		]);
		expect(loaded.activeSystemId).toBe(LEGACY_SYSTEM_ID);
		expect(loaded.launchAtLogin).toBe(true);
		expect(loaded.protocols).toBe(false);
		expect(loaded.confirmLinks).toBe(true);
		expect(loaded.hotkeys).toEqual({
			dial: 'Ctrl+Alt+D',
			answer: DEFAULT_HOTKEYS.answer,
			hangup: DEFAULT_HOTKEYS.hangup
		});
		expect(loaded.callPage).toBe('https://crm.example.com/find?q={number}');
		expect(loaded.callPageTrigger).toBe('ringing');
		expect(loaded.mini).toEqual({ x: 420, y: 310 });

		// Saving writes version 2 and keeps the migrated partition
		new Config(d, s).save(loaded);
		const raw = JSON.parse(fs.readFileSync(path.join(d, 'settings.json'), 'utf8'));
		expect(raw.version).toBe(2);
		expect(raw.systems[0].partition).toBe(LEGACY_PARTITION);
		expect(new Config(d, s).load().systems[0]?.partition).toBe(LEGACY_PARTITION);
	});

	it('migrates a version 1 file with empty server and disabled hotkey without re-enabling hotkeys', () => {
		const d = dir();
		fs.writeFileSync(
			path.join(d, 'settings.json'),
			JSON.stringify({
				version: 1,
				server: '',
				sealed: false,
				launchAtLogin: false,
				protocols: true,
				hotkey: '',
				callPage: ''
			})
		);
		const loaded = new Config(d, sealer()).load();
		expect(loaded.systems).toEqual([]);
		expect(loaded.activeSystemId).toBe('');
		expect(loaded.hotkeys).toEqual({ dial: '', answer: '', hangup: '' });

		// Canonical hotkey equivalence prevents duplicate shortcuts after v1 migration
		const d2 = dir();
		fs.writeFileSync(
			path.join(d2, 'settings.json'),
			JSON.stringify({
				version: 1,
				server: '',
				sealed: false,
				hotkey: 'CmdOrCtrl+Shift+A'
			})
		);
		expect(new Config(d2, sealer()).load().hotkeys).toEqual({
			dial: 'CmdOrCtrl+Shift+A',
			answer: '',
			hangup: DEFAULT_HOTKEYS.hangup
		});
	});
});

describe('the page for incoming calls', () => {
	it('is a web address that holds {number} once', () => {
		expect(readCallPage('https://crm.example.com/search?phone={number}')).toBe(
			'https://crm.example.com/search?phone={number}'
		);
		expect(readCallPage('http://[::1]:8080/search?phone={number}')).toBe(
			'http://[::1]:8080/search?phone={number}'
		);
		expect(readCallPage('http://127.0.0.1.example.com/?q={number}')).toBeNull();
		expect(readCallPage('  ')).toBe('');
		expect(readCallPage('https://crm.example.com/search')).toBeNull();
		expect(readCallPage('https://crm.example.com/{number}/{number}')).toBeNull();
		expect(readCallPage('http://crm.example.com/?q={number}')).toBeNull();
		expect(readCallPage('javascript:alert({number})')).toBeNull();
		expect(readCallPage('file:///tmp/{number}')).toBeNull();
	});

	it('gets the caller’s number, encoded, and refuses origin drift', () => {
		expect(callPageUrl('https://crm.example.com/search?phone={number}', '+493023125000')).toBe(
			'https://crm.example.com/search?phone=%2B493023125000'
		);
		expect(safeCallPageUrl('https://crm.example.com/search?phone={number}', '+493023125000')).toBe(
			'https://crm.example.com/search?phone=%2B493023125000'
		);
		expect(safeCallPageUrl('https://crm.example.com/{number}', '123\n456')).toBeNull();
		expect(safeCallPageUrl('https://{number}.example.com/', 'evil.org#')).toBeNull();
	});
});

describe('the mini window’s place', () => {
	it('is kept across starts, and a broken one is forgotten', () => {
		const d = dir();
		const c = new Config(d, sealer());
		c.save({ ...DEFAULTS, mini: { x: 1200, y: 640 } });
		expect(c.load().mini).toEqual({ x: 1200, y: 640 });
		const file = path.join(d, 'settings.json');
		const raw = JSON.parse(fs.readFileSync(file, 'utf8'));
		fs.writeFileSync(file, JSON.stringify({ ...raw, mini: { x: 'left', y: 3 } }));
		expect(c.load().mini).toBeNull();
	});
});
