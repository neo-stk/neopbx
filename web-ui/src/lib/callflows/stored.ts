/** What a person set up in the editor, kept in this browser only: the view and the panels' widths */
const KEY = 'neopbx.callflows.';

export function readStored(name: string): string {
	try {
		return localStorage.getItem(KEY + name) ?? '';
	} catch {
		return '';
	}
}

export function writeStored(name: string, value: string): void {
	try {
		localStorage.setItem(KEY + name, value);
	} catch {
		// It holds for this visit
	}
}
