/**
 * Detects whether the operating system's do not disturb or focus state is
 * active. Used only to silence notification sounds and inform the web caller;
 * incoming calls are always shown regardless of do not disturb.
 */

import { execFile } from 'node:child_process';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { promisify } from 'node:util';

const execFileAsync = promisify(execFile);

export interface DndProbeDeps {
	platform: NodeJS.Platform;
	homeDir: string;
	readFile: (filePath: string) => Promise<string>;
	exec: (cmd: string, args: readonly string[]) => Promise<string>;
	/** The fax printer program the app ships (Windows): it reads the registry through Windows' API. */
	faxPrinter?: string;
}

const defaultDeps = (): DndProbeDeps => ({
	platform: process.platform,
	homeDir: os.homedir(),
	faxPrinter: process.resourcesPath ? path.join(process.resourcesPath, 'fax-printer', 'neopbx-fax-printer.exe') : undefined,
	readFile: (p) => fs.readFile(p, 'utf8'),
	exec: async (cmd, args) => {
		const { stdout } = await execFileAsync(cmd, [...args], { timeout: 1_500, windowsHide: true });
		return stdout;
	}
});

/** Parses macOS ~/Library/DoNotDisturb/DB/Assertions.json for active Focus assertions. */
export function parseMacFocusAssertions(raw: string): boolean {
	try {
		const parsed = JSON.parse(raw) as { data?: Array<{ storeAssertionRecords?: unknown[] }> };
		return Array.isArray(parsed.data) && parsed.data.some((d) => (d.storeAssertionRecords?.length ?? 0) > 0);
	} catch {
		return false;
	}
}

/**
 * Windows' notifications or their sounds off (Focus assist): the fax printer program reads the
 * registry through Windows' API (`neopbx-fax-printer dnd`), as Node has none, and reg.exe would be
 * found by a search path. No program or no answer is off.
 */
async function probeWindows(deps: DndProbeDeps): Promise<boolean> {
	if (!deps.faxPrinter) return false;
	try {
		return (await deps.exec(deps.faxPrinter, ['dnd'])).trim() === 'on';
	} catch {
		return false;
	}
}

/** Checks macOS Focus / Do Not Disturb state (best effort under TCC). */
async function probeMac(deps: DndProbeDeps): Promise<boolean> {
	const assertions = path.join(deps.homeDir, 'Library', 'DoNotDisturb', 'DB', 'Assertions.json');
	try {
		const raw = await deps.readFile(assertions);
		if (parseMacFocusAssertions(raw)) return true;
	} catch {
		/* file absent or blocked by macOS privacy permissions */
	}
	try {
		const out = await deps.exec('defaults', [
			'-currentHost',
			'read',
			'com.apple.notificationcenterui',
			'doNotDisturb'
		]);
		if (out.trim() === '1') return true;
	} catch {
		/* key absent on modern macOS */
	}
	return false;
}

/** Checks Linux GNOME or KDE Plasma do not disturb state. */
async function probeLinux(deps: DndProbeDeps): Promise<boolean> {
	try {
		const out = await deps.exec('gsettings', ['get', 'org.gnome.desktop.notifications', 'show-banners']);
		if (out.trim() === 'false') return true;
	} catch {
		/* not GNOME */
	}
	for (const cmd of ['kreadconfig6', 'kreadconfig5']) {
		try {
			const out = await deps.exec(cmd, ['--file', 'plasmanotifyrc', '--group', 'DoNotDisturb', '--key', 'Until']);
			const trimmed = out.trim();
			if (trimmed) {
				const until = Date.parse(trimmed);
				if (Number.isFinite(until) && until > Date.now()) return true;
			}
			break;
		} catch {
			/* not KDE */
		}
	}
	return false;
}

/** Probes whether OS do not disturb / focus mode is active; fails open to false. */
export async function detectSystemDoNotDisturb(deps: DndProbeDeps = defaultDeps()): Promise<boolean> {
	if (deps.platform === 'win32') return probeWindows(deps);
	if (deps.platform === 'darwin') return probeMac(deps);
	if (deps.platform === 'linux') return probeLinux(deps);
	return false;
}

/** DND silences notification sounds, never prevents showing an incoming call. */
export function shouldSilenceSound(dndActive: boolean): boolean {
	return dndActive;
}

/** Incoming call alerts and windows always appear even when DND is on. */
export function shouldShowIncomingCall(_dndActive: boolean): boolean {
	return true;
}
