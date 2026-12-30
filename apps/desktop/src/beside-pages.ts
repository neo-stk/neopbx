/**
 * The question of EmergencyQuestion on its way to the page with the emergency
 * call and back. The page comes to the front once it says that it has the
 * question: one that shows nothing must not cover what the person looks at.
 */

import type { BesideQuestion } from './bridge.ts';
import type { AskBeside } from './emergency-question.ts';

export interface BesidePagesDeps {
	/** Tells the page the question to show, null for none; false when there is no such page. */
	tell: (systemId: string, question: BesideQuestion | null) => boolean;
	bringForward: (systemId: string) => void;
}

interface Asked {
	systemId: string;
	question: BesideQuestion;
	inFront: boolean;
	shown: (inSight: boolean) => void;
	answer: (take: boolean) => void;
}

export class BesidePages {
	private asked: Asked | null = null;
	private count = 0;

	constructor(private readonly deps: BesidePagesDeps) {}

	readonly ask: AskBeside = (systemId, shown, over) =>
		new Promise((answer, fail) => {
			const asked: Asked = { systemId, question: { id: ++this.count }, inFront: false, shown, answer };
			this.asked = asked;
			over.addEventListener('abort', () => {
				if (this.asked === asked) this.asked = null;
				this.deps.tell(systemId, null);
				answer(false);
			});
			if (!this.deps.tell(systemId, asked.question)) fail(new Error('no page to ask on'));
		});

	/** The question `systemId`'s page is to show, also for one that loaded anew meanwhile. */
	question(systemId: string): BesideQuestion | null {
		return this.asked?.systemId === systemId ? this.asked.question : null;
	}

	/** The page has the question; `inSight`: the person can see the page. */
	shown(systemId: string, id: unknown, inSight: unknown): void {
		const asked = this.of(systemId, id);
		if (!asked) return;
		asked.shown(inSight === true);
		if (asked.inFront) return;
		asked.inFront = true;
		this.deps.bringForward(systemId);
	}

	answer(systemId: string, id: unknown, take: unknown): void {
		this.of(systemId, id)?.answer(take === true);
	}

	private of(systemId: string, id: unknown): Asked | null {
		return this.asked?.systemId === systemId && this.asked.question.id === id ? this.asked : null;
	}
}
