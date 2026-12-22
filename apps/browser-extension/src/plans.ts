/** The number plans built into the extension. */

import countries from 'neopbx:countries';
import { homeOf, type Plan } from './detect.ts';

export const PLANS: readonly Plan[] = countries;

/** The plan whose national form counts (homeOf). */
export function homePlan(languages: readonly string[], server: string | null = null): Plan {
	return homeOf(languages, server, PLANS);
}
