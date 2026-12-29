/**
 * The contacts of People: the personal and the company phonebook in one
 * list, or one of the two, loaded page by page. bookVersion counts the
 * changes made here, so every place that shows a contact reads it again.
 */

import { ApiError } from '#lib/api/client.ts';
import { listPhonebook, type PhonebookEntry, type PhonebookScope } from '#lib/api/phonebook.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { recent } from './recent.svelte.ts';

export const bookVersion = $state({ at: 0 });

/** A contact was saved or deleted here: the call list takes its names from the phonebooks too */
export function bookChanged(): void {
	bookVersion.at++;
	void recent.reload();
}

const PAGE = 200;

class Contacts {
	entries = $state.raw<PhonebookEntry[]>([]);
	total = $state(0);
	state = $state<'loading' | 'ready' | 'error'>('loading');
	error = $state('');
	private gen = 0;
	private scope: PhonebookScope | '' = '';

	/** Loads a book ('' for both); the entries it had stay until the new ones are there */
	async load(scope: PhonebookScope | ''): Promise<void> {
		const my = ++this.gen;
		if (scope !== this.scope) this.entries = [];
		this.scope = scope;
		if (!this.entries.length) this.state = 'loading';
		await this.read(my, Math.max(PAGE, this.entries.length), 0);
	}

	async more(): Promise<void> {
		await this.read(this.gen, PAGE, this.entries.length);
	}

	private async read(my: number, limit: number, offset: number): Promise<void> {
		try {
			const page = await listPhonebook({
				...(this.scope ? { scope: this.scope } : {}),
				limit: Math.min(500, limit),
				offset
			});
			if (my !== this.gen) return;
			this.entries = offset ? [...this.entries, ...page.items] : page.items;
			this.total = page.total;
			this.state = 'ready';
		} catch (err) {
			if (my !== this.gen) return;
			this.error = err instanceof ApiError && err.message ? err.message : t('webcaller.contacts.load_failed');
			this.state = 'error';
		}
	}
}

export const contacts = new Contacts();
