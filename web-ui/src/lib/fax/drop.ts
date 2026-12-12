/**
 * Files dropped anywhere on the sender join the fax. While files are
 * dragged over it, the element has the class dropping, so the sender can
 * say "Drop to add".
 */

import type { FaxSend } from './send.svelte.ts';

export function dropFiles(node: HTMLElement, send: FaxSend) {
	let depth = 0;
	const has = (e: DragEvent) => Array.from(e.dataTransfer?.types ?? []).includes('Files');
	const enter = (e: DragEvent) => {
		if (!has(e)) return;
		e.preventDefault();
		depth++;
		node.classList.add('dropping');
	};
	const over = (e: DragEvent) => {
		if (!has(e)) return;
		e.preventDefault();
		if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy';
	};
	const leave = () => {
		depth = Math.max(0, depth - 1);
		if (!depth) node.classList.remove('dropping');
	};
	const drop = (e: DragEvent) => {
		if (!has(e)) return;
		e.preventDefault();
		depth = 0;
		node.classList.remove('dropping');
		send.addFiles(e.dataTransfer?.files);
	};
	node.addEventListener('dragenter', enter);
	node.addEventListener('dragover', over);
	node.addEventListener('dragleave', leave);
	node.addEventListener('drop', drop);
	return {
		update(next: FaxSend) {
			send = next;
		},
		destroy() {
			node.removeEventListener('dragenter', enter);
			node.removeEventListener('dragover', over);
			node.removeEventListener('dragleave', leave);
			node.removeEventListener('drop', drop);
		}
	};
}
