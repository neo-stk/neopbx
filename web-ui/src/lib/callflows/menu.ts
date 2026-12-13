/**
 * A menu's options as a person sets them (#1017): a key, what the caller
 * hears for it and where it goes. The document keeps them as the menu's
 * keys, an option prompt of the catalogue whose key placeholder is that
 * key, and the edge from the key's port; these functions keep the three
 * in step, so the menu never says "press 3" and takes 4, and nobody types
 * an expression.
 */
import type { FlowDocument, FlowNode } from '../api/callflows.ts';
import { connect } from './model.ts';

/** The keys a menu can take, in the order a new option takes them */
export const MENU_KEYS = ['1', '2', '3', '4', '5', '6', '7', '8', '9', '0', '*', '#'] as const;

/** Prompts of the catalogue that say what one key does; their placeholder is the key */
export const OPTION_PROMPT = /^(?:ivr\.option_|recording\.ask_key$)/;

type Item = Record<string, unknown>;

export interface MenuOption {
	key: string;
	/** The option prompt said for the key, '' for none */
	says: string;
}

const items = (cfg: FlowNode['config']): Item[] =>
	Array.isArray(cfg.prompts) ? (cfg.prompts as Item[]) : [];
const keysOf = (cfg: FlowNode['config']): string[] =>
	Array.isArray(cfg.options)
		? (cfg.options as unknown[]).filter((k): k is string => typeof k === 'string')
		: [];

/** The key an item says, when it is an option prompt with one key as its placeholder */
export function optionKeyOf(it: Item): string {
	if (typeof it.prompt !== 'string' || !OPTION_PROMPT.test(it.prompt)) return '';
	const v = (it.vars as Record<string, unknown> | undefined)?.key;
	const m = typeof v === 'string' ? /^\s*'([0-9*#])'\s*$/.exec(v) : null;
	return m?.[1] ?? '';
}

/** Whether an item belongs to one of the menu's options */
const isOptionItem = (it: Item, keys: readonly string[]) => {
	const k = optionKeyOf(it);
	return k !== '' && keys.includes(k);
};

export function menuOptions(node: FlowNode): MenuOption[] {
	const all = items(node.config);
	return keysOf(node.config).map((key) => ({
		key,
		says: (all.find((it) => optionKeyOf(it) === key)?.prompt as string | undefined) ?? ''
	}));
}

/** The keys no option of the menu takes yet */
export function freeKeys(node: FlowNode): string[] {
	const used = new Set(keysOf(node.config));
	return MENU_KEYS.filter((k) => !used.has(k));
}

/** What the menu says apart from its options: the greeting */
export function greetingOf(node: FlowNode): Item[] {
	const keys = keysOf(node.config);
	return items(node.config).filter((it) => !isOptionItem(it, keys));
}

/**
 * Puts a new greeting in, keeping each option's prompt where it stood
 * among the greeting's items (after as many as stood before it).
 */
export function withGreeting(doc: FlowDocument, node: FlowNode, greeting: Item[]): FlowDocument {
	const keys = keysOf(node.config);
	const out: Item[] = [...greeting];
	let before = 0;
	const placed: [number, Item][] = [];
	for (const it of items(node.config)) {
		if (isOptionItem(it, keys)) placed.push([before, it]);
		else before++;
	}
	// Later ones first, so earlier positions stay right
	for (const [at, it] of [...placed].reverse()) out.splice(Math.min(at, greeting.length), 0, it);
	return setConfig(doc, node, { prompts: out });
}

function setConfig(doc: FlowDocument, node: FlowNode, change: FlowNode['config']): FlowDocument {
	return {
		...doc,
		nodes: doc.nodes.map((n) => (n.id === node.id ? { ...n, config: { ...n.config, ...change } } : n))
	};
}

const optionItem = (says: string, key: string): Item => ({ prompt: says, vars: { key: `'${key}'` } });

/** Where a new option's prompt goes: after the last option prompt, else at the end */
function insertAt(all: Item[], keys: readonly string[]): number {
	const last = all.findLastIndex((it) => isOptionItem(it, keys));
	return last < 0 ? all.length : last + 1;
}

/** Adds an option on the first free key; '' says nothing for it. Unchanged when every key is taken. */
export function addOption(doc: FlowDocument, node: FlowNode, says: string): FlowDocument {
	const key = freeKeys(node)[0];
	if (!key) return doc;
	const keys = keysOf(node.config);
	const all = [...items(node.config)];
	if (says) all.splice(insertAt(all, keys), 0, optionItem(says, key));
	return setConfig(doc, node, { options: [...keys, key], prompts: all });
}

/** Gives an option another key: its prompt says the new key and its way leaves from it */
export function setOptionKey(doc: FlowDocument, node: FlowNode, from: string, to: string): FlowDocument {
	const keys = keysOf(node.config);
	if (from === to || !keys.includes(from) || keys.includes(to) || !MENU_KEYS.includes(to as never))
		return doc;
	const prompts = items(node.config).map((it) =>
		optionKeyOf(it) === from ? { ...it, vars: { ...(it.vars as object), key: `'${to}'` } } : it
	);
	const next = setConfig(doc, node, { options: keys.map((k) => (k === from ? to : k)), prompts });
	return {
		...next,
		edges: next.edges.map((e) => (e.from === node.id && e.port === from ? { ...e, port: to } : e))
	};
}

/** Changes what the caller hears for a key; '' says nothing for it */
export function setOptionSays(doc: FlowDocument, node: FlowNode, key: string, says: string): FlowDocument {
	const keys = keysOf(node.config);
	if (!keys.includes(key)) return doc;
	const all = [...items(node.config)];
	const i = all.findIndex((it) => optionKeyOf(it) === key);
	if (i >= 0 && says) all[i] = { ...all[i], prompt: says };
	else if (i >= 0) all.splice(i, 1);
	else if (says) all.splice(insertAt(all, keys), 0, optionItem(says, key));
	return setConfig(doc, node, { prompts: all });
}

/** Takes an option away with its prompt and its way */
export function removeOption(doc: FlowDocument, node: FlowNode, key: string): FlowDocument {
	const keys = keysOf(node.config);
	if (!keys.includes(key)) return doc;
	const next = setConfig(doc, node, {
		options: keys.filter((k) => k !== key),
		prompts: items(node.config).filter((it) => optionKeyOf(it) !== key)
	});
	return connect(next, node.id, key, '');
}

/** A prompt's text with the key filled in: "For sales, press 1." */
export function saidWith(text: string, key: string): string {
	return text.replace(/\{key\}/g, key);
}
