/**
 * The web caller's favourites are the account's own
 * (GET and PUT /api/me/favourites): they belong to the person, follow
 * them to every browser and phone app, and stay when a browser's device
 * is removed. The server keeps the web devices' BLF keys in step.
 */

import type { Favourite, FavouriteInput } from '#lib/api/presence.ts';

/** The extensions the favourites show, in order. */
export function favouriteIds(items: readonly Favourite[]): string[] {
	return items.map((f) => f.extension_id);
}

/**
 * The favourites after adding or removing one: the others keep their
 * order and labels, a new one goes last, and at most max are kept.
 */
export function toggleFavourite(
	items: readonly Favourite[],
	extensionId: string,
	label: string,
	max: number
): FavouriteInput[] {
	const has = items.some((f) => f.extension_id === extensionId);
	const out = items
		.filter((f) => f.extension_id !== extensionId)
		.map((f) => ({ extension_id: f.extension_id, label: f.label }));
	if (!has && out.length < max) out.push({ extension_id: extensionId, label });
	return out;
}
