import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';
import { autostartEntry, autostartFile, faxSignInItem } from '../../src/autostart.ts';
import { readHotkey } from '../../src/hotkey.ts';
import { trayStatus } from '../../src/tray-model.ts';
import { strings } from '../../sources.ts';

const here = path.dirname(fileURLToPath(import.meta.url));
const srcDir = path.resolve(here, '../../src');

describe('the shortcut', () => {
	it('needs a modifier and one key', () => {
		expect(readHotkey('CommandOrControl+Shift+D')).toBe('CommandOrControl+Shift+D');
		expect(readHotkey('ctrl+shift+d')).toBeNull();
		expect(readHotkey('Ctrl+Alt+d')).toBe('Ctrl+Alt+D');
		expect(readHotkey('Alt+F9')).toBe('Alt+F9');
		expect(readHotkey('D')).toBeNull();
		expect(readHotkey('Shift+D')).toBeNull();
		expect(readHotkey('Ctrl+Ctrl+D')).toBeNull();
		expect(readHotkey('Ctrl+Hyper+D')).toBeNull();
	});
});

describe('starting at sign-in on Linux', () => {
	it('writes an XDG autostart entry that starts the app in the tray', () => {
		expect(autostartFile({}, '/home/ben')).toBe(
			path.join('/home/ben', '.config', 'autostart', 'neopbx.desktop')
		);
		expect(autostartFile({ XDG_CONFIG_HOME: '/srv/cfg' }, '/home/ben')).toBe(
			path.join('/srv/cfg', 'autostart', 'neopbx.desktop')
		);
		expect(autostartFile({ XDG_CONFIG_HOME: 'relative' }, '/home/ben')).toBe(
			path.join('/home/ben', '.config', 'autostart', 'neopbx.desktop')
		);
		const entry = autostartEntry('/home/ben/Apps/NeoPBX 1.AppImage');
		expect(entry).toContain('Exec="/home/ben/Apps/NeoPBX 1.AppImage" --hidden\n');
		expect(entry.startsWith('[Desktop Entry]\nType=Application\n')).toBe(true);
		const pctEntry = autostartEntry('/home/ben/Apps/NeoPBX%201.AppImage\nInjected=bad');
		expect(pctEntry).toContain('Exec="/home/ben/Apps/NeoPBX%%201.AppImageInjected=bad" --hidden\n');
		expect(pctEntry).not.toContain('\nInjected=');
	});
});

describe('starting the fax printer at sign-in on Windows', () => {
	it('hands over a folder with a space in its name unquoted, as Electron quotes it itself', () => {
		const dir = 'C:\\Users\\Clara Fernhill\\AppData\\Roaming\\NeoPBX\\fax-printer';
		const args = ['run', '--background', '--dir', dir];
		expect(faxSignInItem('C:\\p.exe', args)).toMatchObject({ openAtLogin: true, name: 'NeoPBX Fax', args });
		expect(faxSignInItem('C:\\p.exe', null)).toMatchObject({ openAtLogin: false, args: [] });
	});
});

describe('the tray', () => {
	it('says what the phone does', () => {
		expect(trayStatus(null)).toBe('offline');
		expect(trayStatus({ registration: 'registered', in_call: false, ringing: [] })).toBe('ready');
		expect(trayStatus({ registration: 'reconnecting', in_call: false, ringing: [] })).toBe('connecting');
		expect(trayStatus({ registration: 'registered', in_call: true, ringing: [] })).toBe('in_call');
		expect(
			trayStatus({
				registration: 'registered',
				in_call: true,
				ringing: [{ call_id: 'a', number: '1', name: '' }]
			})
		).toBe('ringing');
		expect(trayStatus({ registration: 'failed', in_call: false, ringing: [] })).toBe('offline');
	});
});

describe('the texts', () => {
	it('come from all 26 language files, every key in every language, in the product voice', () => {
		const all = strings();
		expect(Object.keys(all)).toHaveLength(26);
		const en = all.en!;
		const keys = Object.keys(en).sort();
		expect(keys).toContain('desktop.incoming_answer');
		expect(keys).toContain('desktop.settings_systems_title');
		expect(keys).toContain('desktop.link_emergency');
		expect(keys).toContain('desktop.screen_share');
		expect(keys).toContain('apps.err_not_neopbx');

		const placeholders = (text: string) => [...text.matchAll(/\{[a-z0-9_]+\}/gi)].map((m) => m[0]).sort();
		const formalGerman = /(?:^|[^\p{L}])(Sie|Ihr|Ihre|Ihren|Ihrem|Ihrer|Ihres|Ihnen)(?:[^\p{L}]|$)/u;

		for (const [lang, texts] of Object.entries(all)) {
			expect(Object.keys(texts).sort(), lang).toEqual(keys);
			for (const [key, value] of Object.entries(texts)) {
				expect(value.trim(), `${lang}:${key}`).not.toBe('');
				expect(value, `${lang}:${key} exclamation`).not.toContain('!');
				expect(value, `${lang}:${key} middot`).not.toContain('·');
				expect(value, `${lang}:${key} em dash`).not.toContain('—');
				expect(placeholders(value), `${lang}:${key} placeholders`).toEqual(placeholders(en[key]!));
				if (lang === 'de') expect(value, `${lang}:${key} formal German`).not.toMatch(formalGerman);
			}
		}

		// Every tr('...') call and data-t="..." attribute in src/ must resolve in the merged 26-language table
		const walk = (dir: string): string[] => {
			const out: string[] = [];
			for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
				const full = path.join(dir, entry.name);
				if (entry.isDirectory()) out.push(...walk(full));
				else if (/\.(ts|html)$/.test(entry.name)) out.push(full);
			}
			return out;
		};
		const missing: string[] = [];
		const allCodeChunks: string[] = [];
		for (const file of walk(srcDir)) {
			const code = fs.readFileSync(file, 'utf8');
			allCodeChunks.push(code);
			for (const m of code.matchAll(/\btr\(\s*['"]([a-z][\w-]*(?:\.[\w-]+)+)['"]/g)) {
				if (!(m[1]! in en)) missing.push(`${m[1]} (${path.basename(file)})`);
			}
			for (const m of code.matchAll(/data-t="([a-z][\w-]*(?:\.[\w-]+)+)"/g)) {
				if (!(m[1]! in en)) missing.push(`${m[1]} (${path.basename(file)})`);
			}
		}
		expect(missing).toEqual([]);

		// Every key in apps/desktop/locales/en.json must be used by the desktop app
		const localEn = JSON.parse(
			fs.readFileSync(path.resolve(here, '../../locales/en.json'), 'utf8')
		) as Record<string, string>;
		const combinedCode = allCodeChunks.join('\n');
		const unusedLocal = Object.keys(localEn).filter(
			(k) =>
				!combinedCode.includes(k) &&
				!(k.startsWith('desktop.tray_status_') && combinedCode.includes('desktop.tray_status_'))
		);
		expect(unusedLocal).toEqual([]);
	});
});
