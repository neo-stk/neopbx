/**
 * What the field finds for the text in ui.number (find.ts), with its
 * searches on the server: the phonebooks and the lookup providers. The
 * field above the pages and the keypad of a phone each make one while they
 * are drawn. It also watches over an emergency number while no call can
 * leave (#1904).
 *
 *   const finder = new Finder(() => open);   // in a component's script
 *   finder.hits, finder.number, finder.redial
 */

import { listPhonebook, type PhonebookEntry } from '#lib/api/phonebook.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { caller } from '#lib/webcaller/caller.svelte.ts';
import { cleanNumber } from '#lib/webcaller/dial.ts';
import type { HistoryRow } from '#lib/webcaller/history.ts';
import { LookupSearch, lookupProviders } from '#lib/webcaller/lookupsearch.svelte.ts';
import { findHits, namedNumber, pastedHits, type Hit } from './find.ts';
import { recent } from './recent.svelte.ts';
import { ui } from './ui.svelte.ts';

/** One's own recent calls, with the numbers of colleagues the journal names by id */
export function recentRows(): HistoryRow[] {
	return recent.rows(extensionNumber);
}

export function extensionNumber(id: string): string {
	return caller.colleagues.find((c) => c.extension_id === id)?.number ?? '';
}

export class Finder {
	entries = $state.raw<PhonebookEntry[]>([]);
	/** The lookup providers' search: what it found, who failed, who was asked too often */
	readonly found = new LookupSearch();
	private gen = 0;

	private readonly rows = $derived(recentRows());
	/** The last number dialled, for the redial */
	readonly redial = $derived(this.rows.find((r) => r.kind === 'outgoing' && r.callback) ?? null);
	/**
	 * The number that was typed, '' for a name. An emergency number counts in
	 * a form the field would refuse too (112p4, "112 ext 5", P158a (5)).
	 */
	readonly number = $derived(
		cleanNumber(ui.number) ?? (caller.phone?.phone.emergencyNumberOf?.(ui.number.trim()) || '')
	);
	readonly hits: Hit[] = $derived(
		ui.choice.length && !ui.number
			? pastedHits(ui.choice)
			: findHits(ui.number, {
					colleagues: caller.others,
					favourites: caller.favourites,
					entries: this.entries,
					recents: this.rows.map((r) => ({
						name: r.name,
						number: r.callback,
						extensionId: r.extension_id
					})),
					contacts: this.found.results.flatMap((r) => r.contacts)
				})
	);
	/** Who the typed number belongs to */
	readonly named = $derived(this.number ? namedNumber(this.number, this.hits) : null);

	/** Calls leave now */
	readonly ready = $derived(caller.phone?.snapshot.registration === 'registered');
	/** Down: not registered after it was once, all through the reconnect, or failed; not the first sign-in */
	private readonly down = $derived(
		!this.ready && (ui.wasRegistered || caller.phone?.snapshot.registration === 'failed')
	);
	/** An emergency number is typed and no call can leave */
	readonly emergencyDown = $derived(
		this.down && !!ui.number && (caller.phone?.phone.emergencyNumberOf(ui.number) ?? null) !== null
	);

	constructor(active: () => boolean) {
		$effect(() => {
			const q = ui.number.trim();
			const my = ++this.gen;
			if (q.length < 2 || !active()) {
				this.entries = [];
				return;
			}
			const timer = setTimeout(() => {
				listPhonebook({ search: q, limit: 12 })
					.then((p) => {
						if (my === this.gen) this.entries = p.items;
					})
					.catch(() => undefined);
			}, 200);
			return () => clearTimeout(timer);
		});
		$effect(() => {
			const on = active();
			if (on) lookupProviders.load();
			this.found.set(on ? ui.number : '');
			return () => this.found.stop();
		});
		$effect(() => {
			if (this.ready) ui.wasRegistered = true;
		});
		// No call can leave: say so at once, connect again right away, and say when calls go out again
		$effect(() => {
			if (this.emergencyDown) {
				if (!ui.emergencyDownShown) caller.phone?.phone.recoverConnection();
				ui.emergencyDownShown = true;
			} else if (ui.emergencyDownShown) {
				ui.emergencyDownShown = false;
				if (this.ready) ui.say(t('caller.dial.emergency_back'));
			}
		});
	}
}
