/**
 * Smart paste on the dial pad. A number on the clipboard is offered by
 * itself only where the browser already lets the page read the clipboard
 * without asking (Chromium after the person allowed it once, the desktop
 * app); elsewhere the dial pad offers a Paste word that reads it on a
 * click, which also works on a phone without a keyboard. Ctrl+V works
 * everywhere (the layout's paste handler).
 *
 * As in the phone app, Settings turns the offer off (Smart paste, on by
 * default, kept in this browser), and a number that was called, pasted or
 * typed over is not offered again while the page is open.
 */

import { readPref, writePref } from '#lib/util/storage.ts';
import { pastedNumber, smartPasteNumber } from './smartpaste.ts';

/** 'off' when the person turned Smart paste off in this browser */
export const SMART_PASTE_PREF = 'neopbx_smart_paste';

export function smartPasteOn(): boolean {
	return readPref(SMART_PASTE_PREF) !== 'off';
}

export function setSmartPaste(on: boolean): void {
	writePref(SMART_PASTE_PREF, on ? null : 'off');
}

/** Numbers the person already called, pasted or dismissed: not offered again */
const handled = new Set<string>();

export function markHandled(number: string): void {
	if (number) handled.add(number);
}

export function wasHandled(number: string): boolean {
	return handled.has(number);
}

/** Forgets the handled numbers (tests) */
export function forgetHandled(): void {
	handled.clear();
}

/** The parts of `navigator` smart paste uses */
export interface ClipboardHost {
	clipboard?: { readText?: () => Promise<string> };
	permissions?: { query: (d: PermissionDescriptor) => Promise<{ state: string }> };
}

function reader(nav: ClipboardHost | undefined): (() => Promise<string>) | null {
	const read = nav?.clipboard?.readText;
	return typeof read === 'function' ? () => read.call(nav?.clipboard) : null;
}

/**
 * Whether a click on Paste can do something: the page can read the
 * clipboard at all, the person did not forbid it, and where it may look
 * without asking there is a number on it.
 */
export async function canPaste(nav: ClipboardHost | undefined): Promise<boolean> {
	const read = reader(nav);
	if (!read) return false;
	try {
		const p = await nav?.permissions?.query({ name: 'clipboard-read' as PermissionName });
		if (p?.state === 'denied') return false;
		return p?.state === 'granted' ? pastedNumber(await read()) !== null : true;
	} catch {
		// A browser that knows no such permission asks on the click
		return true;
	}
}

/**
 * What the dial pad offers by itself, and what a click on Paste takes: the
 * phone app's rules (smartpaste.ts), so a sign-in code, a date or a short
 * number is never offered.
 */
function offerable(text: string): string {
	return smartPasteNumber(text) ?? '';
}

/**
 * The number on the clipboard when the page may read it without asking,
 * '' otherwise: no permission yet, no clipboard, or text that is no number.
 * Never asks the person.
 */
export async function offeredNumber(nav: ClipboardHost | undefined): Promise<string> {
	const read = reader(nav);
	if (!read || !nav?.permissions || !smartPasteOn()) return '';
	try {
		const p = await nav.permissions.query({ name: 'clipboard-read' as PermissionName });
		if (p.state !== 'granted') return '';
		const n = offerable(await read());
		return wasHandled(n) ? '' : n;
	} catch {
		// Firefox and Safari do not know the permission name
		return '';
	}
}

/** Reads the clipboard after a click: the number in it, or null when it holds none */
export async function readNumber(nav: ClipboardHost | undefined): Promise<string | null> {
	const read = reader(nav);
	if (!read) return null;
	try {
		return pastedNumber(await read());
	} catch {
		return null;
	}
}
