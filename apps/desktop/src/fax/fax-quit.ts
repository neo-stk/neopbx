/**
 * Quitting while the printer holds printouts: they live only in the printer
 * program, so they would be lost. The app asks once, and Go back keeps the
 * app running. Signing out of the last phone system does not lose them: the
 * printer goes out of the system and the program keeps them until they are
 * sent or discarded (fax-service.ts).
 */

import type { T } from '../strings.ts';

/** What the question needs from Electron's dialog: the index of the chosen button */
export type Ask = (o: {
	message: string;
	buttons: string[];
	defaultId: number;
	cancelId: number;
}) => Promise<number>;

/**
 * True when the app may quit: nothing waits, or the person chose to discard.
 * null is a count the printer program could not give (it did not answer, or
 * answers as another version does): asked, never taken as none.
 */
export async function quitWithPrintouts(count: number | null, tr: T, ask: Ask): Promise<boolean> {
	if (count !== null && count <= 0) return true;
	const message =
		count === null
			? tr('desktop.fax_quit_unknown')
			: count === 1
				? tr('desktop.fax_quit_waiting_one')
				: tr('desktop.fax_quit_waiting_other', { count });
	const chosen = await ask({
		message,
		buttons: [tr('desktop.fax_quit_back'), tr('desktop.fax_quit_discard')],
		defaultId: 0,
		cancelId: 0
	});
	return chosen === 1;
}

/**
 * How long the end of the computer's session lets quits through: its quit
 * comes within seconds; after a logout another program cancelled, a later
 * Quit asks again (P141).
 */
export const SESSION_END_HOLDS_MS = 30_000;

/**
 * The question at quit as the app asks it (main.ts, before-quit): one
 * question at a time however often Quit is chosen meanwhile, and after
 * Quit and discard the quit goes through. When the computer's session
 * ends nothing is asked (P141, session-end.ts).
 */
export class QuitQuestion {
	private asking = false;
	private discard = false;
	/** Until when the session counts as ending: a logout another program cancelled is taken back */
	private endingUntil = 0;

	constructor(
		private readonly tr: () => T,
		private readonly ask: Ask,
		private readonly quit: () => void,
		private readonly now: () => number = Date.now
	) {}

	/** The session ends: every quit in the next 30 seconds goes through, also one held while asking */
	sessionEnds(): void {
		this.endingUntil = this.now() + SESSION_END_HOLDS_MS;
	}

	/** Whether the session is ending now: the quit for it comes within SESSION_END_HOLDS_MS. */
	get sessionEnding(): boolean {
		return this.now() < this.endingUntil;
	}

	/** At before-quit: true lets the quit go on, false holds it while the person is asked */
	allows(printer: { confirmQuit(ask: (count: number | null) => Promise<boolean>): Promise<boolean> } | null): boolean {
		if (!printer || this.discard || this.sessionEnding) return true;
		if (this.asking) return false;
		this.asking = true;
		void printer.confirmQuit((count) => quitWithPrintouts(count, this.tr(), this.ask)).then(
			(yes) => {
				this.asking = false;
				if (!yes) return;
				this.discard = true;
				this.quit();
			},
			() => {
				this.asking = false;
			}
		);
		return false;
	}
}
