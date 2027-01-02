/**
 * Builds native incoming call notification payloads and maps notification
 * action button clicks to call actions.
 */

import type { RingingCall } from './bridge.ts';
import { shouldSilenceSound } from './dnd.ts';
import { formatDisplayNumber } from './numbers.ts';
import type { IncomingAlertItem } from './pages/app-api.ts';

/** The ringing calls of all phone systems in the order they began, the newest last. */
export class RingingOrder {
	private readonly calls = new Map<string, IncomingAlertItem>();

	update(items: IncomingAlertItem[]): IncomingAlertItem[] {
		const live = new Set<string>();
		for (const item of items) {
			const key = `${item.system_id}:${item.call_id}`;
			live.add(key);
			// A new name or picture leaves a call its place
			this.calls.set(key, item);
		}
		for (const key of this.calls.keys()) if (!live.has(key)) this.calls.delete(key);
		return [...this.calls.values()];
	}
}

export interface NotificationTexts {
	incomingTitle: string;
	incomingOn: (system: string) => string;
	unknownCaller: string;
	answer: string;
	decline: string;
}

export interface IncomingNotificationPayload {
	id: string;
	title: string;
	body: string;
	silent: boolean;
	urgency: 'critical';
	timeoutType: 'never';
	closeButtonText: string;
	actions: Array<{ type: 'button'; text: string }>;
}

/** Builds a native OS notification for an incoming call on one phone system. */
export function buildIncomingNotification(input: {
	systemId: string;
	systemName: string;
	multiSystem: boolean;
	call: RingingCall;
	dndActive: boolean;
	texts: NotificationTexts;
}): IncomingNotificationPayload {
	const title = input.multiSystem ? input.texts.incomingOn(input.systemName) : input.texts.incomingTitle;
	const formattedNumber = input.call.number ? formatDisplayNumber(input.call.number) : '';
	const body =
		input.call.name && formattedNumber
			? `${input.call.name}, ${formattedNumber}`
			: input.call.name || formattedNumber || input.texts.unknownCaller;
	return {
		id: `call-${input.systemId}-${input.call.call_id}`,
		title,
		body,
		silent: shouldSilenceSound(input.dndActive),
		urgency: 'critical',
		timeoutType: 'never',
		closeButtonText: input.texts.decline,
		actions: [
			{ type: 'button', text: input.texts.answer },
			{ type: 'button', text: input.texts.decline }
		]
	};
}

/** Maps a notification action index back to Answer (0) or Decline (1). */
export function actionFromNotificationIndex(index: number): 'answer' | 'decline' | null {
	if (index === 0) return 'answer';
	if (index === 1) return 'decline';
	return null;
}
