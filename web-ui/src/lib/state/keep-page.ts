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
