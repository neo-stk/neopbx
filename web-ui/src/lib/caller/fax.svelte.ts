/**
 * The Fax tab's faxes: the shared fax store (lib/fax) on the boxes the
 * person reads themselves (mine=true). Their own box is "Personal", names
 * come from the caller's phonebook, and a fax that arrived is told in the
 * page and, while the tab is hidden, by the browser.
 */

import { getMyFaxMail, renewMyFaxMailSecret, type Fax, type FaxBox, type FaxMailMe } from '#lib/api/fax.ts';
import { tn, t } from '#lib/i18n/i18n.svelte.ts';
import { goto } from '$app/navigation';
import { link } from '#lib/nav.ts';
import { FaxPrintouts } from '#lib/fax/printouts.svelte.ts';
import { FaxStore } from '#lib/fax/store.svelte.ts';
import { formatTime } from '#lib/i18n/format.ts';
import { caller } from '#lib/webcaller/caller.svelte.ts';
import { notificationsAllowed } from '#lib/webcaller/notify.ts';
import { ui } from './ui.svelte.ts';

export { isFailed, isLive, isUnread, stateText, type FaxProgress } from '#lib/fax/faxes.ts';
export type { FaxDraft } from '#lib/fax/store.svelte.ts';

export const callerFax: FaxStore = new FaxStore({
	mine: true,
	ownExtension: () => caller.profile?.extension?.id,
	nameOf: (n) => caller.nameOf(n, ''),
	onArrived: tellArrived
});

/**
 * The person's own fax number and their address for faxes by mail
 * (GET /api/fax/mail-to-fax/me), for the Fax part of Settings and the
 * sender's line about it. The address holds a secret: a new one
 * (POST /api/fax/mail-to-fax/me/secret) ends the old.
 */
class FaxByMail {
	me = $state.raw<FaxMailMe | null>(null);
	private asked: Promise<void> | null = null;

	/** Mail to fax is on and the person may send that way */
	get usable(): boolean {
		return !!this.me?.enabled && !!this.me.can_send && !!this.me.personal_address;
	}

	load(): Promise<void> {
		this.asked ??= getMyFaxMail()
			.then((m) => void (this.me = m))
			.catch(() => {
				this.asked = null;
			});
		return this.asked;
	}

	async renew(): Promise<void> {
		this.me = await renewMyFaxMailSecret();
	}
}

export const faxByMail = new FaxByMail();

/** The number faxes to the person's own box arrive on and their faxes go out with, '' when there is none */
export function ownFaxNumber(): string {
	const own = caller.profile?.extension?.id;
	const box = callerFax.boxes.find((b) => b.kind === 'user' && !!own && b.extension_id === own);
	return box?.fax_number || faxByMail.me?.fax_number || '';
}

/**
 * Printouts of the desktop app's fax printer: one made now opens the sender
 * on the Fax tab, whatever tab shows; ones that waited are told once and
 * offered on the Fax tab.
 */
export const callerPrintouts = new FaxPrintouts(
	(files) => {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link('/phone/fax'));
		// A fax being written keeps what was typed: the pages join it
		if (callerFax.draft) callerPrintouts.pending = [...callerPrintouts.pending, ...files];
		else callerFax.compose({ files });
	},
	(count, since) => ui.say(waitingText(count, since))
);

/** "2 printouts waiting since 08:15" */
export function waitingText(count: number, since: string): string {
	return tn('caller.fax.printouts_waiting_one', 'caller.fax.printouts_waiting_other', count, {
		time: since ? formatTime(since) : ''
	});
}

/** The box a fax goes out from by default: the person's own, else the first */
export function defaultBox(boxes: FaxBox[]): FaxBox | null {
	return callerFax.defaultBox(boxes);
}

/** A box's name as the person reads it: their own box is "Personal" */
export function boxName(b: { kind: string; extension_id: string | null; name: string }): string {
	return callerFax.boxName(b);
}

/** Who is on the other side: the name the fax carries, the phonebook's, or the number */
export function nameOf(f: Fax): string {
	return callerFax.nameOf(f);
}

/** Tells about a fax that arrived: a line in the page, and the browser's notification while the tab is hidden */
function tellArrived(f: Fax): void {
	const text = tn('caller.fax.arrived_one', 'caller.fax.arrived_other', f.pages, { name: nameOf(f) });
	ui.say(text);
	if (typeof document === 'undefined' || !document.hidden || !notificationsAllowed()) return;
	try {
		const n = new Notification(t('caller.fax.arrived_title'), {
			body: text,
			tag: 'neopbx-fax-' + f.id,
			icon: link('/img/brand/favicon.svg')
		});
		n.onclick = () => {
			window.focus();
			ui.selected = null;
			callerFax.open(f);
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			void goto(link('/phone/fax'));
			n.close();
		};
	} catch {
		// Some browsers allow notifications only from a service worker; the line in the page still tells
	}
}
