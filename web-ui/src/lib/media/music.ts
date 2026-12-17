/**
 * The music on hold class a queue or a parking slot plays, picked from the
 * classes that exist (GET /api/music/classes) instead of typed (#447).
 */

import type { MusicClass } from '#lib/api/media.ts';

/**
 * The choices: "" (the default class) first, then the classes that have
 * music to play, and the current value when it is none of them, so opening
 * a sheet never changes what it plays.
 */
export function musicClassOptions(
	classes: readonly MusicClass[],
	current: string,
	defaultLabel: string
): { value: string; label: string }[] {
	const playable = classes.filter((c) => c.files > 0).map((c) => ({ value: c.name, label: c.name }));
	const out = [{ value: '', label: defaultLabel }, ...playable];
	if (current && !out.some((o) => o.value === current)) out.push({ value: current, label: current });
	return out;
}
