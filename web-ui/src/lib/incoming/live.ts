/**
 * Which console events change a path the page shows (docs/live-events.md):
 * a person on a path whose devices go online or offline, or whose status
 * changes; a queue on a path whose first agent logs in or whose last one
 * leaves; the state of a number's line; and resync. The pages reload their
 * paths once for such an event and ignore every other one, so a busy day of
 * ringing phones costs no requests. Unit tested in tests/unit/incoming.
 */

import type { IncomingPath, IncomingStep } from '#lib/api/incoming.ts';
import type { ConsoleEvent } from '#lib/shell/live-events.svelte.ts';

function* stepsOf(p: IncomingPath): Generator<IncomingStep> {
	for (const list of [p.open, p.closed, p.break, p.holiday]) {
		for (const s of list ?? []) {
			yield s;
			for (const k of s.keys ?? []) yield k.step;
		}
	}
}

function member(e: ConsoleEvent, name: string): Record<string, unknown> | null {
	const v = e[name];
	return v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : null;
}

/** Whether an event changes one of the paths */
export function relevantEvent(e: ConsoleEvent, paths: readonly IncomingPath[]): boolean {
	switch (e.type) {
		case 'resync':
			return true;
		case 'trunk.state': {
			const id = String(member(e, 'trunk')?.id ?? '');
			return !!id && paths.some((p) => p.trunk_id === id);
		}
		case 'extension.presence': {
			const x = member(e, 'extension');
			const id = String(x?.id ?? '');
			if (!id) return false;
			const offline = x?.state === 'offline';
			// Only a change between offline and online changes a path.
			return paths.some((p) => {
				for (const s of stepsOf(p))
					if (s.kind === 'extension' && s.id === id && s.offline !== offline) return true;
				return false;
			});
		}
		case 'queue.changed': {
			const q = member(e, 'queue');
			const id = String(q?.id ?? '');
			const agents = q && member(q as ConsoleEvent, 'agents');
			// An agent's own event has no counts
			if (!id || !agents) return false;
			const nobody = !Object.entries(agents).some(
				([state, n]) => state !== 'logged_out' && state !== 'on_break' && Number(n) > 0
			);
			return paths.some((p) => {
				for (const list of [p.open, p.closed, p.break, p.holiday]) {
					const s = list?.[0];
					if (s?.kind === 'queue' && s.id === id && s.offline !== nobody) return true;
				}
				return false;
			});
		}
		case 'extension.status': {
			const id = String(member(e, 'status')?.extension_id ?? '');
			return (
				!!id &&
				paths.some((p) => {
					for (const s of stepsOf(p)) if (s.kind === 'extension' && s.id === id) return true;
					return false;
				})
			);
		}
	}
	return false;
}
