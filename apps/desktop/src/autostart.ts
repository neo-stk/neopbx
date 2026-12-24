/**
 * Starting the app when the person signs in. Windows and macOS do it
 * through Electron's login item settings; Linux has no such call, so the
 * app writes an XDG autostart entry (~/.config/autostart/neopbx.desktop).
 */

import path from 'node:path';

/** The name of the fax printer's entry among the programs Windows starts at sign-in */
export const FAX_ENTRY = 'NeoPBX Fax';

/**
 * That entry for `program` with the arguments `start`, null to take it out.
 * Electron quotes the path and each argument itself: a folder with a space
 * in its name goes in as it is.
 */
export function faxSignInItem(program: string, start: string[] | null) {
	return { openAtLogin: start !== null, name: FAX_ENTRY, path: program, args: start ?? [] };
}

/** Where the autostart entry goes, after the XDG rules. */
export function autostartFile(env: NodeJS.ProcessEnv, home: string): string {
	const config =
		env.XDG_CONFIG_HOME && path.isAbsolute(env.XDG_CONFIG_HOME)
			? env.XDG_CONFIG_HOME
			: path.join(home, '.config');
	return path.join(config, 'autostart', 'neopbx.desktop');
}

/** Quotes a path for the Exec line of a desktop entry. */
function quote(arg: string): string {
	const clean = arg.replace(/[\r\n\0]/g, '').replace(/%/g, '%%');
	return /^[A-Za-z0-9_./-]+$/.test(clean) ? clean : `"${clean.replace(/(["`$\\])/g, '\\$1')}"`;
}

/** The autostart entry that starts the app hidden in the tray. */
export function autostartEntry(exec: string, name = 'NeoPBX'): string {
	const cleanName = name.replace(/[\r\n\0]/g, '');
	return [
		'[Desktop Entry]',
		'Type=Application',
		`Name=${cleanName}`,
		`Exec=${quote(exec)} --hidden`,
		'Icon=neopbx',
		'Terminal=false',
		'X-GNOME-Autostart-enabled=true',
		''
	].join('\n');
}
