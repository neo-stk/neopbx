/**
 * What keeps this tab from loading its page again by itself: a call that
 * is up here (the softphone) and a page with changes that are not saved.
 * A reload would end the call or lose the changes, so a page whose own
 * code did not arrive says that the connection dropped instead
 * (hooks.client.ts), and its Try again moves inside the app.
 *
 *   $effect(() => { if (dirty) return keepPage(); });
 */

const holders = new Set<object>();

/** Keeps the page until the returned function is called. */
export function keepPage(): () => void {
	const holder = {};
	holders.add(holder);
	return () => {
		holders.delete(holder);
	};
}

/** Whether anything keeps the page now. */
export function pageKept(): boolean {
	return holders.size > 0;
}

const emergencies = new Set<object>();
const leaving: (() => void)[] = [];

/**
 * Keeps the page through the end of its session as well: an emergency call
 * is up here, and leaving for the sign-in page would end it (#2840).
 */
export function keepForEmergency(): () => void {
	const holder = {};
	emergencies.add(holder);
	return () => {
		emergencies.delete(holder);
		if (emergencies.size > 0) return;
		for (const go of leaving.splice(0)) go();
	};
}

/** Whether an emergency call is up in this tab. */
export function emergencyHere(): boolean {
	return emergencies.size > 0;
}

/** Runs go now, or once no emergency call is up here any more. */
export function whenPageMayLeave(go: () => void): void {
	if (emergencies.size === 0) go();
	else leaving.push(go);
}
