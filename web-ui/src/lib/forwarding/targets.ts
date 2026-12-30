/** Where the target pickers of a rule read the people, mailboxes and other places it may name */
import { forwardTargets } from '#lib/api/forwarding.ts';
import type { DestinationSource } from '#lib/api/trunks.ts';
import { listMyBoxes } from '#lib/api/voicemail.ts';
import { can } from '#lib/state/session.svelte.ts';
import { PLACE_KINDS } from './forwarding.ts';

/**
 * What the server offers for the extension's rules. Without voicemail.view the
 * mailboxes to pick from are the account's own and the shared ones it is a member of.
 */
export function ruleTargets(extensionId: string): DestinationSource {
	const all = forwardTargets(extensionId);
	return async (query, signal) => {
		if (String(query.kind) !== 'voicemail' || query.ref || can('voicemail.view')) return all(query, signal);
		const { limit, offset } = query;
		const word = (query.q ?? '').toLowerCase();
		const mine = (await listMyBoxes()).items.filter((b) =>
			`${b.number} ${b.name}`.toLowerCase().includes(word)
		);
		return {
			items: mine.slice(offset, offset + limit).map((b) => ({
				kind: 'voicemail',
				id: b.id,
				number: b.number,
				name: b.name,
				department_id: b.department_id
			})),
			total: mine.length,
			limit,
			offset
		};
	};
}

/** The kinds of places a source has any of, for the kinds a picker offers */
export async function placeKinds(source: DestinationSource, signal?: AbortSignal): Promise<string[]> {
	const found = await Promise.all(
		PLACE_KINDS.map((kind) =>
			source({ kind, limit: 1, offset: 0 }, signal).then(
				(page) => page.total > 0,
				() => false
			)
		)
	);
	return PLACE_KINDS.filter((_, i) => found[i]);
}
