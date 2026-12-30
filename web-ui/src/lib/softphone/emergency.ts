/**
 * Whether a dialled string is an emergency number, read as the server
 * reads it (Go numbering.EmergencyKey and EmergencyReading), so the web
 * caller places an emergency call even without a microphone (P84, #1883).
 * The server decides what the call is; this only decides whether the
 * call may go out without a microphone.
 */
import * as v from 'valibot';
import { api, wrapped } from '#lib/api/client.ts';
import { EMERGENCY, setHomeHelpNumbers } from '#lib/caller/smartpaste.ts';

/** What GET /api/emergency/numbers says: the server's country, numbers and forms. */
export const EmergencyList = v.object({
	country: v.string(),
	numbers: v.array(v.string()),
	forms: v.record(v.string(), v.string())
});
export type EmergencyList = v.InferOutput<typeof EmergencyList>;

export function emergencyList(signal?: AbortSignal): Promise<EmergencyList> {
	return api(wrapped(EmergencyList), '/api/emergency/numbers', { signal });
}

/** What POST /api/emergency/check says about a dialled string. */
const EmergencyCheck = v.object({
	emergency: v.boolean(),
	number: v.nullable(v.string()),
	/** For the phone app: the string is an extension the person calls with it */
	extension: v.optional(v.boolean())
});

/**
 * Asks the server whether it places a dialled string as an emergency call
 * when the person dials it from the device (POST /api/emergency/check):
 * the server reads it as for the call itself, with the outside lines of
 * the person's department and the country of the device's site (P84a).
 */
export async function checkEmergency(
	number: string,
	deviceId: string | null,
	signal?: AbortSignal
): Promise<boolean> {
	const body: Record<string, string> = { number };
	if (deviceId) body.device_id = deviceId;
	const out = await api(wrapped(EmergencyCheck), '/api/emergency/check', {
		method: 'POST',
		body,
		signal,
		activity: false
	});
	return out.emergency;
}

/**
 * Reads the server's list and hands it to the softphone and to what reads
 * pasted texts; a server that
 * does not answer leaves the list the softphone has (P90).
 */
export async function followEmergencyList(
	phone: { setEmergencyList(list: EmergencyList | null): void },
	read: () => Promise<EmergencyList> = emergencyList
): Promise<void> {
	try {
		const list = await read();
		phone.setEmergencyList(list);
		setHomeHelpNumbers(list.numbers);
	} catch {
		// Not reachable: the list the softphone has, or every country's numbers
	}
}

/** Where a dialled number ends for the server (Go numbering.NumberEnd). */
function numberEnd(s: string): number {
	const m = /[;,:xXpPwW]|ext/i.exec(s);
	return m ? m.index : -1;
}

const DIGITS = '0123456789*#+';
// The server's separators and the dashes and spaces text carries
// (numbering.TypographicSeparators, #1916)
const SEPARATORS =
	' \t\n\v\f\r-./()\u00a0\u00ad\u2010\u2011\u2012\u2013\u2014\u2015\u2212' +
	'\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u202f\u205f\u3000';

/**
 * The dialled string as the server compares it with its forms, or null
 * when the server refuses it: it ends at the first ; , : x p w or "ext",
 * separators go, anything else refuses it, and a run of # after the last
 * digit is a phone's send key.
 */
export function emergencyKey(dialled: string): string | null {
	const end = numberEnd(dialled);
	const s = end >= 0 ? dialled.slice(0, end) : dialled;
	let key = '';
	for (const ch of s) {
		if (DIGITS.includes(ch)) key += ch;
		else if (!SEPARATORS.includes(ch)) return null;
	}
	const rest = key.replace(/#+$/, '');
	return rest !== key && /[0-9]$/.test(rest) ? rest : key;
}

/**
 * Codes that hide or show the number for one call, before the number:
 * any number of them may come before an emergency number (P158). France's
 * 3651, the British 141 and Spain's 067 count only where the server's
 * country has them, or with no list,
 * when every country counts (P84a).
 */
function codesFor(list: EmergencyList | null): string[] {
	// *67 on every server, as the server reads it (#1916)
	const own = [HIDE_CODES, EMERGENCY_CODES].flatMap((codes) =>
		list ? (codes[list.country] ?? []) : Object.values(codes).flat()
	);
	return ['#31#', '*31#', '*67', ...own];
}

/** Codes that count before an emergency number only (the plans' emergency codes, #2687) */
const EMERGENCY_CODES: Record<string, readonly string[]> = { NL: ['*31*'] };

/** The anonymous prefixes of the server's number plans, by country */
const HIDE_CODES: Record<string, readonly string[]> = {
	FR: ['3651'],
	GB: ['141'],
	IE: ['141'],
	ES: ['067']
};

/**
 * The emergency number a dialled string is, or null. With the server's
 * list its forms decide; without it (not read yet, refused) the numbers of
 * every country a server can be in count, so an emergency call is never
 * held back because the caller was unsure (P90).
 */
export function emergencyNumber(dialled: string, list: EmergencyList | null): string | null {
	let key = emergencyKey(dialled);
	if (key === null) return null;
	const codes = codesFor(list);
	for (;;) {
		if (list) {
			const n = list.forms[key];
			if (n) return n;
		} else {
			const n = bareNumber(key);
			if (n) return n;
		}
		const k: string = key;
		const code = codes.find((c) => k.length > c.length && k.startsWith(c));
		if (!code) return null;
		key = k.slice(code.length);
	}
}

/**
 * Calling codes of the countries a server can be in
 * (emergency.test.ts compares them with the number plans)
 */
export const CALLING_CODES: readonly string[] = [
	'49',
	'43',
	'41',
	'33',
	'39',
	'352',
	'32',
	'420',
	'45',
	'34',
	'44',
	'353',
	'423',
	'31',
	'48',
	'1'
];

/**
 * North America's 911 and 988 after an outside-line 9 or 0, the national 1,
 * 011 and the country code 1 ("9911", "1911", "01111911")
 */
const NORTH_AMERICAN = /^(?:\+1{0,2}|[09]?(?:1|0111{0,2})?)(911|988)$/;

/**
 * The emergency number a key is without the server's list: the number
 * itself, after an outside-line 0, after + or 00 alone, or after one of
 * CALLING_CODES with or without the national 0 ("+41 144", "0049 0 112").
 */
function bareNumber(key: string): string | null {
	const tries = [key];
	if (key.startsWith('0')) tries.push(key.slice(1));
	for (const k of [...tries]) {
		const intl = k.startsWith('+') ? k.slice(1) : k.startsWith('00') ? k.slice(2) : null;
		if (intl === null) continue;
		tries.push(intl);
		for (const cc of CALLING_CODES) {
			if (intl.startsWith(cc)) tries.push(intl.slice(cc.length), intl.slice(cc.length).replace(/^0/, ''));
		}
	}
	return tries.find((t) => EMERGENCY.has(t)) ?? NORTH_AMERICAN.exec(key)?.[1] ?? null;
}
