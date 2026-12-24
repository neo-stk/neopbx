/** Lookups made once from a list, for values that are worked out anew instead of changed */

/** The items of a list by a key, each key with its items in order */
export function grouped<T>(items: readonly T[], keyOf: (x: T) => string): Map<string, T[]> {
	const out = new Map<string, T[]>();
	for (const x of items) {
		const key = keyOf(x);
		const list = out.get(key);
		if (list) list.push(x);
		else out.set(key, [x]);
	}
	return out;
}

/** The first item of each key */
export function firstOf<T>(items: readonly T[], keyOf: (x: T) => string): Map<string, T> {
	const out = new Map<string, T>();
	for (const x of items) if (!out.has(keyOf(x))) out.set(keyOf(x), x);
	return out;
}

export const setOf = (items: readonly string[]): ReadonlySet<string> => new Set(items);
