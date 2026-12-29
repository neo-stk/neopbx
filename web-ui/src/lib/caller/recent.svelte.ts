/**
 * One's own recent calls from the call journal (GET /api/calls?own=true;
 * the extension goes along for a server that does not know own yet), those
 * of an extension one had included, newest first: the Recent tab, the dial
 * pad's redial row and its matches, and the search read them. Loaded when
 * the caller starts and again after each call, together with the calls of
 * the extension that have a recording (recorded=true), newest first: the
 * Recorded filter of the Recent tab, whose detail plays the recording.
 */

import { ApiError } from '#lib/api/client.ts';
import { listCalls, type Call } from '#lib/api/calls.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { historyRow, type HistoryRow } from '#lib/webcaller/history.ts';

export const RECENT_PAGE = 50;

/**
 * How long after a call the server says who its number belongs to
 * (GET /api/phonebook/lookup, 24 hours), less some minutes for a clock
 * that is behind the server's
 */
const LOOKUP_WINDOW = (24 * 60 - 10) * 60_000;

class Recent {
	calls = $state.raw<Call[]>([]);
	/** The extension's recorded calls; a failed load leaves the last ones */
	recorded = $state.raw<Call[]>([]);
	total = $state(0);
	state = $state<'loading' | 'ready' | 'error'>('loading');
	error = $state('');
	private extension = '';
	private gen = 0;

	/** Loads the first page for an extension */
	async load(extensionId: string): Promise<void> {
		this.extension = extensionId;
		const my = ++this.gen;
		if (!this.calls.length) this.state = 'loading';
		void listCalls({
			own: 'true',
			extension_id: extensionId,
			recorded: 'true',
			limit: RECENT_PAGE,
			offset: 0
		})
			.then((page) => {
				if (my === this.gen) this.recorded = page.items;
			})
			.catch(() => undefined);
		try {
			const page = await listCalls({ own: 'true', extension_id: extensionId, limit: RECENT_PAGE, offset: 0 });
			if (my !== this.gen) return;
			this.calls = page.items;
			this.total = page.total;
			this.state = 'ready';
		} catch (err) {
			if (my !== this.gen) return;
			this.error = err instanceof ApiError && err.message ? err.message : t('webcaller.history.load_failed');
			this.state = 'error';
		}
	}

	reload(): Promise<void> {
		return this.extension ? this.load(this.extension) : Promise.resolve();
	}

	/** The rows as seen from the extension; numbers of colleagues the journal names by id come from `extNumber` */
	rows(extNumber: (id: string) => string = () => ''): HistoryRow[] {
		return this.calls.map((c) => historyRow(c, this.extension, extNumber, t('calls.help_line')));
	}

	/** Whether GET /api/phonebook/lookup answers for a number: a call of today's extension with it ended lately */
	answersLookup(number: string): boolean {
		const since = Date.now() - LOOKUP_WINDOW;
		return this.calls.some(
			(c) =>
				!!c.ended_at &&
				Date.parse(c.ended_at) > since &&
				(!c.own_extension_id || c.own_extension_id === this.extension) &&
				historyRow(c, this.extension).callback === number
		);
	}

	/** The recorded calls' rows, as `rows` */
	recordedRows(extNumber: (id: string) => string = () => ''): HistoryRow[] {
		return this.recorded.map((c) => historyRow(c, this.extension, extNumber, t('calls.help_line')));
	}
}

export const recent = new Recent();
