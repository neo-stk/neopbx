/**
 * The counts the menu shows, and the desktop app's badges: unread chat
 * messages and new voicemail messages. Missed calls and faxes have their
 * own stores (missed, queuemissed, fax). Read when the caller starts, on
 * the console's chat and voicemail events, and once a minute as a
 * fallback. The boxes also say whether there is any voicemail to show.
 */

import { getUnread } from '#lib/api/chat.ts';
import { listMyBoxes } from '#lib/api/voicemail.ts';
import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
import { poll } from '#lib/state/live.ts';
import { session } from '#lib/state/session.svelte.ts';

const POLL_MS = 60_000;
/** Events come in bursts: one read for them */
const SOON_MS = 400;

class Counts {
	chats = $state(0);
	voicemails = $state(0);
	/** The person reads a voicemail box */
	hasVoicemail = $state(false);

	async load(): Promise<void> {
		// An admin who is signed in as the person has neither place in the menu
		if (session.impersonation) return this.reset();
		await Promise.all([
			getUnread()
				.then((u) => (this.chats = u.messages))
				.catch(() => undefined),
			listMyBoxes()
				.then((p) => {
					this.voicemails = p.items.reduce((sum, b) => sum + (b.new_messages ?? 0), 0);
					this.hasVoicemail = p.items.length > 0;
				})
				.catch(() => undefined)
		]);
	}

	/** Follows the counts until the returned function is called */
	follow(): () => void {
		let soon: ReturnType<typeof setTimeout> | null = null;
		const stopPoll = poll(() => this.load(), { every: POLL_MS });
		const stopEvents = onConsoleEvents((ev) => {
			if (!ev.type.startsWith('chat.') && !ev.type.startsWith('voicemail.') && ev.type !== 'resync') return;
			if (soon) clearTimeout(soon);
			soon = setTimeout(() => void this.load(), SOON_MS);
		});
		return () => {
			stopPoll();
			stopEvents();
			if (soon) clearTimeout(soon);
		};
	}

	reset(): void {
		this.chats = 0;
		this.voicemails = 0;
	}
}

export const counts = new Counts();
