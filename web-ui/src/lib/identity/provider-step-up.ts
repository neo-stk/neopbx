/**
 * A step-up through the sign-in provider, in a window of its own: the page
 * that asked stays as it is, with what the person typed, and sends its
 * request again once the provider confirmed (StepUpHost).
 *
 * The window goes to GET /api/auth/oidc/step-up, which sends it on to the
 * provider; the callback brings it back to /step-up?attempt=<id>&step_up=
 * <answer> (routes/(public)/step-up). That page tells the page that opened
 * the window on a BroadcastChannel of this origin and closes itself. The
 * answer only says whether to send the request again: the server checks
 * the step-up itself, so a forged "done" gets the same refusal as before.
 *
 * Where no window can be opened (a blocked pop-up, a desktop app without
 * the step-up window) the page itself goes to the provider and comes back
 * with ?step_up=<answer>; the change then has to be made again.
 */

import { stepUpHref } from './identity.ts';

/** The channel the /step-up page answers on */
export const STEP_UP_CHANNEL = 'neopbx-step-up';
/** The window's name: a second step-up uses the same window */
export const STEP_UP_WINDOW = 'neopbx-step-up';

/** The answers of the callback (STEP_UP_* in console/routes/identity) */
export const STEP_UP_ANSWERS = [
	'done',
	'not_signed_in_again',
	'other_person',
	'too_late',
	'refused',
	'unavailable',
	'no_sign_in_time',
	'signed_out'
] as const;
export type StepUpAnswer = (typeof STEP_UP_ANSWERS)[number];

/** The sentence of each failed answer (identity.step_up_*; {name} is the provider) */
export const STEP_UP_FAILURE: Readonly<Record<Exclude<StepUpAnswer, 'done'>, string>> = {
	not_signed_in_again: 'identity.step_up_not_again',
	other_person: 'identity.step_up_other_person',
	too_late: 'identity.step_up_too_late',
	refused: 'identity.step_up_refused',
	unavailable: 'identity.step_up_unavailable',
	no_sign_in_time: 'identity.step_up_no_sign_in_time',
	signed_out: 'identity.step_up_signed_out'
};

/** The answer in ?step_up=, null when there is none; one this page does not know counts as refused */
export function readAnswer(value: string | null | undefined): StepUpAnswer | null {
	if (!value) return null;
	return (STEP_UP_ANSWERS as readonly string[]).includes(value) ? (value as StepUpAnswer) : 'refused';
}

/** A new attempt's id: what ties the window's answer to this dialog */
export function newAttempt(): string {
	const bytes = new Uint8Array(12);
	crypto.getRandomValues(bytes);
	return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

/** Where the window goes */
export function windowHref(attempt: string): string {
	return stepUpHref(`/step-up?${new URLSearchParams({ attempt }).toString()}`);
}

interface DesktopBridge {
	stepUpWindow?: boolean;
}

/** Whether this page can open the step-up window: not in a desktop app that would hand it to the browser */
export function windowsWork(): boolean {
	const desktop = (window as unknown as { neopbxDesktop?: DesktopBridge }).neopbxDesktop;
	return !desktop || desktop.stepUpWindow === true;
}

/**
 * Opens the step-up window for the attempt; null when it did not open.
 * The window gets no way back to this page (opener): the provider's pages
 * run in it.
 */
export function openWindow(attempt: string): Window | null {
	if (!windowsWork()) return null;
	const width = 520;
	const height = 720;
	const left = Math.max(0, Math.round(window.screenX + (window.outerWidth - width) / 2));
	const top = Math.max(0, Math.round(window.screenY + (window.outerHeight - height) / 3));
	const w = window.open(
		windowHref(attempt),
		STEP_UP_WINDOW,
		`popup,width=${width},height=${height},left=${left},top=${top}`
	);
	if (!w) return null;
	try {
		w.opener = null;
	} catch {
		/* a window that is no longer this origin's: it has none to take */
	}
	return w;
}

/** Waits for the answer of the attempt; returns the end of the wait */
export function listen(attempt: string, onanswer: (answer: StepUpAnswer) => void): () => void {
	if (typeof BroadcastChannel === 'undefined') return () => {};
	const channel = new BroadcastChannel(STEP_UP_CHANNEL);
	channel.onmessage = (e: MessageEvent) => {
		const d = e.data as { attempt?: unknown; answer?: unknown } | null;
		if (!d || d.attempt !== attempt || typeof d.answer !== 'string') return;
		const answer = readAnswer(d.answer);
		if (answer) onanswer(answer);
	};
	return () => channel.close();
}

/** The /step-up page: hands the answer to the page that opened the window. Returns whether it could */
export function tell(attempt: string, answer: StepUpAnswer): boolean {
	if (!attempt || typeof BroadcastChannel === 'undefined') return false;
	const channel = new BroadcastChannel(STEP_UP_CHANNEL);
	channel.postMessage({ attempt, answer });
	channel.close();
	return true;
}
