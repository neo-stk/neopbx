/**
 * Decides what happens when a tel:, callto: or sip: link arrives from the
 * operating system. Links can come from any web page, so a link never places
 * a call without the person confirming. Emergency numbers always ask for
 * explicit confirmation, and when more than one phone system is configured
 * without a default, the person picks which system to use.
 */

import {
	isEmergencyNumber,
	numberOfLink,
	schemeOfLink,
	type EmergencyList,
	type LinkScheme
} from './numbers.ts';
import type { PhoneSystem } from './systems.ts';

export interface LinkContext {
	systems: readonly PhoneSystem[];
	activeSystemId: string;
	defaultLinkSystemId: string;
	confirmLinks: boolean;
	/** A phone system's emergency numbers, null before the app knows them (#1258) */
	emergencyList?: (systemId: string) => EmergencyList | null;
	/** A phone system's server read the number as an emergency call for the person (#1916) */
	serverSaysEmergency?: boolean;
}

export type LinkDecision =
	| { kind: 'ignore' }
	| { kind: 'no-system'; number: string; scheme: LinkScheme; emergency: boolean }
	| {
			kind: 'confirm';
			number: string;
			scheme: LinkScheme;
			emergency: boolean;
			targetSystemId: string;
			needsSystemChoice: boolean;
	  }
	| {
			kind: 'prefill';
			number: string;
			scheme: LinkScheme;
			targetSystemId: string;
	  };

/** Decides how to handle an incoming OS phone link. */
export function decideLinkAction(link: string, ctx: LinkContext): LinkDecision {
	const scheme = schemeOfLink(link);
	const number = numberOfLink(link);
	if (!scheme || !number) return { kind: 'ignore' };
	// The server's own reading counts too: it knows the outside lines and
	// the site's country, which the lists do not (#1916)
	const emergency =
		isEmergencyNumber(
			number,
			ctx.systems.map((s) => ctx.emergencyList?.(s.id) ?? null)
		) || ctx.serverSaysEmergency === true;
	if (ctx.systems.length === 0) return { kind: 'no-system', number, scheme, emergency };

	const validDefault =
		ctx.defaultLinkSystemId && ctx.systems.some((s) => s.id === ctx.defaultLinkSystemId)
			? ctx.defaultLinkSystemId
			: '';
	const validActive =
		ctx.activeSystemId && ctx.systems.some((s) => s.id === ctx.activeSystemId)
			? ctx.activeSystemId
			: ctx.systems[0]!.id;

	const needsSystemChoice = ctx.systems.length > 1 && !validDefault;
	const targetSystemId = ctx.systems.length === 1 ? ctx.systems[0]!.id : validDefault || validActive;

	if (emergency || needsSystemChoice || ctx.confirmLinks) {
		return {
			kind: 'confirm',
			number,
			scheme,
			emergency,
			targetSystemId,
			needsSystemChoice
		};
	}

	// Even with confirmation turned off, links only prefill the dial field and never dial directly
	return {
		kind: 'prefill',
		number,
		scheme,
		targetSystemId
	};
}

/**
 * Decides links in the order they arrived, each once its own checks are in:
 * a link that waits longer for its server's answer never lets the one after
 * it go first (#1444). The checks of all of them run at once. Checks that
 * fail still decide the link, with [failed]: a link is never left undecided.
 */
export function inArrivalOrder<T>(failed: T): (ready: Promise<T>, decide: (value: T) => void) => void {
	let last: Promise<unknown> = Promise.resolve();
	return (ready, decide) => {
		last = last
			.then(() => ready)
			.then(decide, () => decide(failed))
			.catch(() => undefined);
	};
}
