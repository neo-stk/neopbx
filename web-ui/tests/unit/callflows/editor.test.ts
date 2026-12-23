/**
 * The designer's state: undo and redo, merged steps, unsaved changes, and
 * the parts that turn prompt rows into items and back.
 */
import { describe, expect, test } from 'vitest';
import { emptyDocument, FlowEditor } from '../../../src/lib/callflows/editor.svelte.ts';
import { moveNode } from '../../../src/lib/callflows/model.ts';
import { itemsFromRows, parseVars, varsText } from '../../../src/lib/callflows/rows.ts';
import type { FlowDocument } from '../../../src/lib/api/callflows.ts';

function withNodes(): FlowDocument {
	return {
		...emptyDocument(),
		nodes: [
			{ id: 'start', type: 'start', label: '', x: 0, y: 0, config: {} },
			{ id: 'log', type: 'log', label: '', x: 0, y: 160, config: { message: 'x' } }
		],
		edges: [{ from: 'start', port: 'next', to: 'log' }]
	};
}

describe('FlowEditor', () => {
	test('history cannot reintroduce a saved removal without permission to send texts', () => {
		const plain = withNodes();
		const withText = withNodes();
		withText.nodes.push({
			id: 'notice',
			type: 'send_sms',
			label: '',
			x: 0,
			y: 0,
			config: { to: 'caller', text: 'Ready' }
		});
		const editor = new FlowEditor(() => ({ texts: 'Sales' }));
		editor.load(withText);
		editor.apply(plain);
		editor.undo();
		expect(editor.doc).toBe(withText);
		editor.redo();
		editor.markSaved();
		expect(editor.canUndo).toBe(false);
		expect(editor.undoBlocked).toBe(true);
		editor.undo();
		expect(editor.doc).toBe(plain);
		editor.apply(moveNode(plain, 'log', 80, 160));
		editor.undo();
		expect(editor.doc).toBe(plain);
		const allowed = new FlowEditor();
		allowed.load(withText);
		allowed.apply(plain);
		allowed.markSaved();
		allowed.undo();
		expect(allowed.doc).toBe(withText);
	});

	test('redo cannot change a saved text without permission', () => {
		const editor = new FlowEditor(() => ({ texts: 'Sales' }));
		const draft = withNodes();
		draft.nodes.push({ id: 'notice', type: 'send_sms', label: '', x: 0, y: 0, config: { text: 'Ready' } });
		editor.load(draft);
		editor.apply({
			...draft,
			nodes: draft.nodes.map((node) =>
				node.id === 'notice' ? { ...node, config: { text: 'Changed' } } : node
			)
		});
		editor.undo();
		expect(editor.canRedo).toBe(false);
		editor.redo();
		expect(editor.doc).toBe(draft);
	});

	test('a change is unsaved until it is marked saved', () => {
		const e = new FlowEditor();
		e.load(withNodes());
		expect(e.dirty).toBe(false);
		e.apply(moveNode(e.doc, 'log', 80, 160));
		expect(e.dirty).toBe(true);
		e.markSaved();
		expect(e.dirty).toBe(false);
	});

	test('undo and redo walk the history', () => {
		const e = new FlowEditor();
		e.load(withNodes());
		e.apply(moveNode(e.doc, 'log', 80, 160));
		e.apply(moveNode(e.doc, 'log', 160, 160));
		expect(e.doc.nodes[1]?.x).toBe(160);
		e.undo();
		expect(e.doc.nodes[1]?.x).toBe(80);
		e.undo();
		expect(e.doc.nodes[1]?.x).toBe(0);
		expect(e.canUndo).toBe(false);
		e.redo();
		expect(e.doc.nodes[1]?.x).toBe(80);
		expect(e.canRedo).toBe(true);
		// A new change drops what could be redone
		e.apply(moveNode(e.doc, 'log', 8, 160));
		expect(e.canRedo).toBe(false);
	});

	test('changes with the same merge key make one step', () => {
		const e = new FlowEditor();
		e.load(withNodes());
		for (const x of [8, 16, 24, 32]) e.apply(moveNode(e.doc, 'log', x, 160), 'move:log');
		e.breakMerge();
		e.apply(moveNode(e.doc, 'log', 64, 160), 'move:log');
		e.undo();
		expect(e.doc.nodes[1]?.x).toBe(32);
		e.undo();
		expect(e.doc.nodes[1]?.x).toBe(0);
	});

	test('undoing past a node that was added drops it from the selection', () => {
		const e = new FlowEditor();
		e.load(withNodes());
		e.apply({
			...e.doc,
			nodes: [...e.doc.nodes, { id: 'new', type: 'log', label: '', x: 0, y: 320, config: {} }]
		});
		e.selected = 'new';
		e.undo();
		expect(e.selected).toBeNull();
	});

	test('loading a document starts the history over', () => {
		const e = new FlowEditor();
		e.load(withNodes());
		e.apply(moveNode(e.doc, 'log', 80, 160));
		e.load(withNodes());
		expect(e.canUndo).toBe(false);
		expect(e.dirty).toBe(false);
	});
});

describe('prompt rows', () => {
	test('placeholders read with quotes, brackets and semicolons in their expressions', () => {
		expect(parseVars("key = '1'; count = len('a;b') + 1; text = \"x; y\"")).toEqual({
			key: "'1'",
			count: "len('a;b') + 1",
			text: '"x; y"'
		});
		expect(parseVars('no equals; Bad = 1; ok = 2')).toEqual({ ok: '2' });
	});

	test('rows turn into items and placeholders back into text', () => {
		const items = itemsFromRows([
			{ kind: 'prompt', value: 'ivr.option_sales', vars: "key = '1'" },
			{ kind: 'prompt', value: 'ivr.welcome', vars: '' },
			{ kind: 'text', value: 'Hello {{caller.name}}', vars: 'ignored = 1' },
			{ kind: 'recording', value: 'message', vars: '' }
		]);
		expect(items).toEqual([
			{ prompt: 'ivr.option_sales', vars: { key: "'1'" } },
			{ prompt: 'ivr.welcome' },
			{ text: 'Hello {{caller.name}}' },
			{ recording: 'message' }
		]);
		expect(varsText({ value: 'n', key: "'1'" })).toBe("key = '1'; value = n");
	});
});
