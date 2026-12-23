/**
 * The lookup providers in the web caller (docs/lookup.md): which ones the
 * server offers this person to search and to add contacts at, and a search
 * of them as people type. Nothing is asked for somebody without the
 * permission lookup.search.
 */

import { ApiError } from '#lib/api/client.ts';
import {
	listLookupSearchProviders,
	searchLookupContacts,
	type LookupContact,
	type LookupContactPage,
	type LookupSearchProvider
} from '#lib/api/lookup.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { can } from '#lib/state/session.svelte.ts';

/** A provider's search goes to another system: it waits for a pause in the typing. */
const PAUSE = 350;

class Offered {
	list = $state.raw<LookupSearchProvider[]>([]);
	#asked = false;

	/** Asks the server once which providers there are for this person */
	load(): void {
		if (this.#asked || !can('lookup.search')) return;
		this.#asked = true;
		listLookupSearchProviders().then(
			(list) => (this.list = list),
			// The next page that needs them asks again
			() => (this.#asked = false)
		);
	}

	get searchable(): LookupSearchProvider[] {
		return this.list.filter((p) => p.can_search);
	}

	get writable(): LookupSearchProvider[] {
		return this.list.filter((p) => p.can_add_contact);
	}
}

export const lookupProviders = new Offered();

/** A provider with what it found for the last query, or that it did not answer */
export interface ProviderResult {
	provider: LookupSearchProvider;
	contacts: LookupContact[];
	failed: boolean;
}

/** The results by provider, in the server's order, without those that found nothing. */
export function byProvider(
	providers: readonly LookupSearchProvider[],
	contacts: readonly LookupContact[],
	failed: readonly string[]
): ProviderResult[] {
	return providers
		.map((provider) => ({
			provider,
			contacts: contacts.filter((c) => c.provider_id === provider.id),
			failed: failed.includes(provider.id)
		}))
		.filter((r) => r.failed || r.contacts.length);
}

/** What to say about the providers a search left out for the limit per person. */
export function limitNotices(
	providers: readonly LookupSearchProvider[],
	limited: LookupContactPage['limited_providers']
): string[] {
	return limited.flatMap((l) => {
		const p = providers.find((x) => x.id === l.id);
		const minutes = Math.max(1, Math.ceil(l.retry_after_seconds / 60));
		return p ? [t('webcaller.contacts.provider_limited', { provider: p.name, minutes })] : [];
	});
}

/** Letters and digits are what a search needs two of */
const searchable = (q: string) => (q.match(/[\p{L}\p{Nd}]/gu)?.length ?? 0) >= 2;

/** One search field's search of the providers. Call set() with every change and stop() at the end. */
export class LookupSearch {
	results = $state.raw<ProviderResult[]>([]);
	/** Why providers were not asked: the person searched them too often */
	notices = $state.raw<string[]>([]);
	/** Results may still come for what is typed */
	busy = $state(false);
	#ctrl: AbortController | null = null;
	#timer: ReturnType<typeof setTimeout> | undefined;

	set(query: string): void {
		const q = query.trim();
		this.stop();
		const providers = lookupProviders.searchable;
		if (!searchable(q) || q.length > 100 || !providers.length) {
			this.results = [];
			this.notices = [];
			return;
		}
		this.busy = true;
		const ctrl = (this.#ctrl = new AbortController());
		this.#timer = setTimeout(() => {
			searchLookupContacts(q, ctrl.signal)
				.then(
					(p) => ({
						results: byProvider(providers, p.items, p.failed_provider_ids),
						notices: limitNotices(providers, p.limited_providers)
					}),
					(err: unknown) =>
						// No provider failed: the person asked too often
						err instanceof ApiError && err.status === 429
							? { results: [], notices: [err.message] }
							: {
									results: byProvider(
										providers,
										[],
										providers.map((x) => x.id)
									),
									notices: []
								}
				)
				.then((r) => {
					if (ctrl.signal.aborted) return;
					this.results = r.results;
					this.notices = r.notices;
					this.busy = false;
				});
		}, PAUSE);
	}

	stop(): void {
		clearTimeout(this.#timer);
		this.#ctrl?.abort();
		this.busy = false;
	}
}
