/**
 * Printing a fax on another printer than its box's (docs/fax.md, Print by
 * hand): the printers to choose from and the choice, for the console's
 * dialog and the web caller's sheet.
 */

import { otherPrinters, type Fax, type FaxPrinterChoice } from '#lib/api/fax.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import type { FaxStore } from './store.svelte.ts';

/** Nobody knows whether the fax came out at its printer: a person looks there first */
export function mayBeOut(f: Fax): boolean {
	return f.print?.state === 'unsure' || (!!f.print?.elsewhere && f.print.state !== 'waiting');
}

const words = (err: unknown) => (err instanceof Error && err.message ? err.message : t('fax.action_failed'));

export class Elsewhere {
	/** null while they load */
	printers = $state.raw<FaxPrinterChoice[] | null>(null);
	picked = $state('');
	busy = $state(false);
	error = $state('');

	constructor(
		private readonly fax: Fax,
		private readonly store: FaxStore
	) {}

	async load(): Promise<void> {
		try {
			this.printers = await otherPrinters(this.fax.id);
			this.picked = this.printers[0]?.id ?? '';
		} catch (err) {
			this.printers = [];
			this.error = words(err);
		}
	}

	/** Whether the printer has it now; if not, error says why */
	async print(): Promise<boolean> {
		if (this.busy || !this.picked) return false;
		this.busy = true;
		this.error = '';
		try {
			await this.store.print(this.fax, this.picked);
			return true;
		} catch (err) {
			this.error = words(err);
			return false;
		} finally {
			this.busy = false;
		}
	}
}
