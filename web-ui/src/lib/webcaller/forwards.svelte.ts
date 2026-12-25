/**
 * One's own call forwards (docs/forwarding.md): read when the caller starts
 * and whenever the server says they changed, from the console, another
 * device or a dial code.
 */

import { ApiError } from '#lib/api/client.ts';
import { FORWARD_CASES, setCallForward, type ForwardCase, type Forwarding } from '#lib/api/forwarding.ts';
import type { ConsoleEvent } from '#lib/shell/live-events.svelte.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';

/** Whether an event says that the extension's call forwards may have changed */
export function forwardingChanged(ev: ConsoleEvent, extensionId: string): boolean {
	if (ev.type === 'resync') return true;
	const f = ev.forwarding as { extension_id?: unknown } | undefined;
	return ev.type === 'extension.forwarding' && f?.extension_id === extensionId;
}

class MyForwards {
	current = $state.raw<Pick<Forwarding, 'extension_id' | 'forwards'> | null>(null);
	busy = $state(false);

	/** The forwards that are on */
	get active(): { case: ForwardCase; number: string }[] {
		const f = this.current?.forwards;
		return f ? FORWARD_CASES.filter((c) => f[c].enabled).map((c) => ({ case: c, number: f[c].number })) : [];
	}

	/** Switches one off; answers the sentence that says what happened */
	async turnOff(c: ForwardCase): Promise<string> {
		const id = this.current?.extension_id;
		if (!id || this.busy) return '';
		this.busy = true;
		try {
			this.current = await setCallForward(id, c, { enabled: false });
			return t('forwarding.turned_off');
		} catch (err) {
			return err instanceof ApiError && err.message ? err.message : t('forwarding.action_failed');
		} finally {
			this.busy = false;
		}
	}
}

export const myForwards = new MyForwards();
