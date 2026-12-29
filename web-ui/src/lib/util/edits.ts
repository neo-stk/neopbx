/**
 * Two people on the same record. A page sends the `updated_at` of the copy
 * it was filled from, and the server refuses a save on an older one (412
 * changed_meanwhile). What the other person saved then stays, with this
 * person's changes on top of it.
 */
import { ApiError } from '#lib/api/client.ts';

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

/** A save made on an older copy than the one that holds now */
export const isChangedMeanwhile = (err: unknown): boolean =>
	err instanceof ApiError && err.code === 'changed_meanwhile';

/** The fields of `next` that differ from `was` */
export function changedFields<T extends object>(next: T, was: Partial<T>): Partial<T> {
	const out: Partial<T> = {};
	for (const key of Object.keys(next) as (keyof T)[]) if (!same(next[key], was[key])) out[key] = next[key];
	return out;
}

/** `fresh` with the edits on it: each field of `mine` that differs from `was`, the copy they were made on */
export function keepEdits<T extends object>(fresh: T, mine: T, was: T): T {
	return { ...fresh, ...changedFields(mine, was) };
}

/** The fields both changed since `was`, each to something else */
export function clashes<T extends object>(fresh: T, mine: T, was: T): (keyof T)[] {
	return (Object.keys(fresh) as (keyof T)[]).filter(
		(key) => !same(mine[key], was[key]) && !same(fresh[key], was[key]) && !same(mine[key], fresh[key])
	);
}

interface SaveOnTop<R, V extends object> {
	/** The copy the form was filled from */
	record: R;
	/** The form's values now, and those a copy fills it with */
	mine: V;
	valuesOf: (record: R) => V;
	/** Sends what `mine` changed on the copy `record`, with its version */
	send: (mine: V, record: R) => Promise<R>;
	/** Reads the copy that holds now */
	read: () => Promise<R>;
	/** What moves without a save, brought to the state it has in `now`, so it counts as nobody's change */
	settle?: (values: V, now: V, was: V) => V;
}

/** Saved, or the copy that holds now with the form's values for it, for the person to look at and save again */
export type SavedOnTop<R, V> = { saved: R } | { fresh: R; values: V };

/**
 * Saves a form. When somebody saved in between, the changes go on top of
 * the copy that holds now and are sent again, unless both changed the same
 * field: then the person decides.
 */
export async function saveOnTop<R, V extends object>(o: SaveOnTop<R, V>): Promise<SavedOnTop<R, V>> {
	let { record, mine } = o;
	for (let tries = 0; ; tries++) {
		try {
			return { saved: await o.send(mine, record) };
		} catch (err) {
			if (!isChangedMeanwhile(err) || tries === 3) throw err;
		}
		const before = o.valuesOf(record);
		record = await o.read();
		const now = o.valuesOf(record);
		const settle = (v: V) => o.settle?.(v, now, before) ?? v;
		const was = settle(before);
		mine = settle(mine);
		const asked = clashes(now, mine, was).length > 0;
		mine = keepEdits(now, mine, was);
		if (asked) return { fresh: record, values: mine };
	}
}
