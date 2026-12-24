/**
 * What a key does on a step, the same on the map and in the list: Enter or
 * Space opens its settings, Insert or + adds a step after it, Delete
 * removes it, Ctrl+C, X and D copy, cut and duplicate, M moves it, and the
 * menu key opens its menu. Ctrl+V arrives as a paste event; undo, redo and
 * search belong to the whole page.
 */
import type { Designer } from './designer.svelte.ts';

export function stepKey(
	d: Designer,
	e: KeyboardEvent,
	id: string,
	el: HTMLElement,
	onmenu: (id: string, anchor: HTMLElement, at: null) => void
): void {
	const done = () => e.preventDefault();
	if (e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10')) {
		done();
		onmenu(id, el, null);
		return;
	}
	const key = e.key.toLowerCase();
	if (e.ctrlKey || e.metaKey) {
		if (key === 'c') {
			done();
			void d.copy(id);
		} else if (d.readonly) return;
		else if (key === 'x') {
			done();
			void d.cut(id);
		} else if (key === 'd') {
			done();
			d.duplicate(id);
		}
		return;
	}
	if (d.readonly || e.altKey) return;
	if (key === 'delete' || key === 'backspace') {
		done();
		void d.remove(id);
	} else if (key === 'insert' || key === '+') {
		const ways = d.after(id);
		if (!ways) return;
		done();
		d.pick(ways, el);
	} else if (key === 'm' && d.shape.nodes.get(id)?.type !== 'start') {
		done();
		d.placing = { kind: 'move', id };
	}
}
