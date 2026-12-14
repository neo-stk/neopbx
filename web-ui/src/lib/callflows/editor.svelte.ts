/**
 * The designer's state: the document being edited, the selected node, and
 * undo and redo. Every change goes through apply(), which keeps the
 * document before it; changes with the same merge key that follow each
 * other (a node dragged across the canvas, letters typed into a field)
 * make one step of undo.
 */

import type { FlowDocument, FlowNode } from '#lib/api/callflows.ts';

const MAX_HISTORY = 100;

export function changedText(saved: FlowDocument, next: FlowDocument): FlowNode | undefined {
	return next.nodes.find((node) => {
		if (node?.type !== 'send_sms') return false;
		const previous = saved.nodes.find((old) => old.type === 'send_sms' && old.id === node.id);
		return !previous || previous.config.to !== node.config?.to || previous.config.text !== node.config?.text;
	});
}

export class FlowEditor {
	doc = $state.raw<FlowDocument>(emptyDocument());
	/** The document as the server has it, to tell whether there are changes */
	saved = $state.raw<FlowDocument>(emptyDocument());
	selected = $state<string | null>(null);
	#past = $state.raw<FlowDocument[]>([]);
	#future = $state.raw<FlowDocument[]>([]);
	#lastMerge = '';

	readonly dirty = $derived(JSON.stringify(this.doc) !== JSON.stringify(this.saved));
	readonly canUndo = $derived(this.#allowed(this.#past.at(-1)));
	readonly canRedo = $derived(this.#allowed(this.#future[0]));
	/** There is history, but going there would bring back a text step the editor may not save */
	readonly undoBlocked = $derived(this.#past.length > 0 && !this.canUndo);
	readonly redoBlocked = $derived(this.#future.length > 0 && !this.canRedo);
	readonly #textsRestricted: () => boolean;

	/** textsRestricted says whether the editor lacks the permission to send texts in the flow's department */
	constructor(textsRestricted: () => boolean = () => false) {
		this.#textsRestricted = textsRestricted;
	}

	#allowed(next: FlowDocument | undefined): boolean {
		return !!next && (!this.#textsRestricted() || !changedText(this.saved, next));
	}

	/** Starts over with a document from the server */
	load(doc: FlowDocument): void {
		this.doc = doc;
		this.saved = doc;
		this.#past = [];
		this.#future = [];
		this.#lastMerge = '';
		if (this.selected && !doc.nodes.some((n) => n.id === this.selected)) this.selected = null;
	}

	/** Marks the current document as saved */
	markSaved(doc: FlowDocument = this.doc): void {
		this.saved = doc;
	}

	apply(next: FlowDocument, merge = ''): void {
		if (next === this.doc) return;
		if (!merge || merge !== this.#lastMerge) {
			this.#past = [...this.#past, this.doc].slice(-MAX_HISTORY);
		}
		this.#lastMerge = merge;
		this.#future = [];
		this.doc = next;
	}

	undo(): void {
		const prev = this.#past.at(-1);
		if (!prev || !this.canUndo) return;
		this.#past = this.#past.slice(0, -1);
		this.#future = [this.doc, ...this.#future];
		this.doc = prev;
		this.#lastMerge = '';
		this.#keepSelection();
	}

	redo(): void {
		const next = this.#future[0];
		if (!next || !this.canRedo) return;
		this.#future = this.#future.slice(1);
		this.#past = [...this.#past, this.doc];
		this.doc = next;
		this.#lastMerge = '';
		this.#keepSelection();
	}

	/** Ends the current merge, so the next change is a step of its own */
	breakMerge(): void {
		this.#lastMerge = '';
	}

	#keepSelection(): void {
		if (this.selected && !this.doc.nodes.some((n) => n.id === this.selected)) this.selected = null;
	}
}

export function emptyDocument(): FlowDocument {
	return {
		format: 'neopbx.call_flow',
		version: 1,
		time_zone: '',
		language: '',
		variables: [],
		nodes: [],
		edges: [],
		limits: { max_steps: 0, max_seconds: 0, max_requests: 0, max_mails: 0, max_calls: 0 },
		fallback: null
	};
}
