/**
 * Conditions a person builds from a value, a comparison and what it is
 * compared with, and the expression the document keeps for them ("the
 * caller's number starts with +4930" is
 * starts_with(caller.number, '+4930')). An expression that is more than
 * such comparisons joined by one of "and" and "or" has no rows: it is
 * edited as it is written, and never rewritten by looking at it.
 */
import type { Variable } from '#lib/api/callflows.ts';
import { formatWords } from '#lib/i18n/format.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { either } from './names.ts';
import { VALUE_KEY } from './sentence.ts';

export const TEXT_OPS = ['is', 'is_not', 'starts', 'ends', 'contains', 'empty', 'filled'] as const;
export const NUMBER_OPS = ['is', 'is_not', 'more', 'less', 'at_least', 'at_most'] as const;
export const YES_NO_OPS = ['yes', 'no'] as const;
export type Op = (typeof TEXT_OPS)[number] | (typeof NUMBER_OPS)[number] | (typeof YES_NO_OPS)[number];

export interface Test {
	/** A built-in value or a variable */
	value: string;
	op: Op;
	to: string;
}

export interface Rule {
	/** All of the tests, or any one of them */
	all: boolean;
	tests: Test[];
}

export const OP_KEY: Readonly<Record<Op, string>> = {
	is: 'callflows.op.is',
	is_not: 'callflows.op.is_not',
	starts: 'callflows.op.starts',
	ends: 'callflows.op.ends',
	contains: 'callflows.op.contains',
	empty: 'callflows.op.empty',
	filled: 'callflows.op.filled',
	more: 'callflows.op.more',
	less: 'callflows.op.less',
	at_least: 'callflows.op.at_least',
	at_most: 'callflows.op.at_most',
	yes: 'callflows.op.yes',
	no: 'callflows.op.no'
};

const WHEN_KEY: Readonly<Record<Op, string>> = {
	is: 'callflows.when.is',
	is_not: 'callflows.when.is_not',
	starts: 'callflows.when.starts',
	ends: 'callflows.when.ends',
	contains: 'callflows.when.contains',
	empty: 'callflows.when.empty',
	filled: 'callflows.when.filled',
	more: 'callflows.when.more',
	less: 'callflows.when.less',
	at_least: 'callflows.when.at_least',
	at_most: 'callflows.when.at_most',
	yes: 'callflows.when.yes',
	no: 'callflows.when.no'
};

type Kind = Variable['type'];

export const opsOf = (kind: Kind): readonly Op[] =>
	kind === 'number' ? NUMBER_OPS : kind === 'boolean' ? YES_NO_OPS : TEXT_OPS;

export const needsValue = (op: Op): boolean => !['empty', 'filled', 'yes', 'no'].includes(op);

const NAME = String.raw`([A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*)`;
const TEXT = String.raw`('(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*")`;
const COMPARE = new RegExp(
	String.raw`^${NAME}\s*(==|!=|>=|<=|>|<)\s*(?:${TEXT}|(-?\d+(?:\.\d+)?)|(true|false))$`
);
const CALL = new RegExp(String.raw`^(starts_with|ends_with|contains)\(\s*${NAME}\s*,\s*${TEXT}\s*\)$`);
const BARE = new RegExp(`^(!?)${NAME}$`);

const unquote = (lit: string) =>
	lit.slice(1, -1).replace(/\\(.)/g, (_, c: string) => (c === 'n' ? '\n' : c === 't' ? '\t' : c));
const quote = (s: string) => `'${s.replace(/[\\']/g, '\\$&').replace(/\n/g, '\\n').replace(/\t/g, '\\t')}'`;

/** The parts of an expression between its && or || outside quotes and brackets; null when it mixes them */
function split(text: string): { all: boolean; parts: string[] } | null {
	const parts: string[] = [];
	let joint = '';
	let depth = 0;
	let from = 0;
	let q = '';
	for (let i = 0; i < text.length; i++) {
		const c = text.charAt(i);
		if (q) {
			if (c === '\\') i++;
			else if (c === q) q = '';
		} else if (c === "'" || c === '"') q = c;
		else if (c === '(') depth++;
		else if (c === ')') depth--;
		else if (!depth && (text.startsWith('&&', i) || text.startsWith('||', i))) {
			const j = text.slice(i, i + 2);
			if (joint && joint !== j) return null;
			joint = j;
			parts.push(text.slice(from, i));
			from = ++i + 1;
		}
	}
	parts.push(text.slice(from));
	return { all: joint !== '||', parts: parts.map((p) => p.trim()) };
}

function testOf(text: string, kindOf: (name: string) => Kind | undefined): Test | null {
	const call = CALL.exec(text);
	if (call) {
		const op = call[1] === 'starts_with' ? 'starts' : call[1] === 'ends_with' ? 'ends' : 'contains';
		const value = call[2] ?? '';
		return (kindOf(value) ?? 'string') === 'string' ? { value, op, to: unquote(call[3] ?? "''") } : null;
	}
	const cmp = COMPARE.exec(text);
	if (cmp) {
		const [, value = '', sign = '', lit, num, bool] = cmp;
		const kind = kindOf(value) ?? (lit !== undefined ? 'string' : num !== undefined ? 'number' : 'boolean');
		if (lit !== undefined) {
			if (kind !== 'string' || !['==', '!='].includes(sign)) return null;
			const to = unquote(lit);
			if (!to) return { value, op: sign === '==' ? 'empty' : 'filled', to: '' };
			return { value, op: sign === '==' ? 'is' : 'is_not', to };
		}
		if (num !== undefined) {
			if (kind !== 'number') return null;
			const ops: Record<string, Op> = {
				'==': 'is',
				'!=': 'is_not',
				'>': 'more',
				'<': 'less',
				'>=': 'at_least',
				'<=': 'at_most'
			};
			return { value, op: ops[sign] ?? 'is', to: num };
		}
		if (kind !== 'boolean' || !['==', '!='].includes(sign)) return null;
		return { value, op: (bool === 'true') === (sign === '==') ? 'yes' : 'no', to: '' };
	}
	const bare = BARE.exec(text);
	if (bare && kindOf(bare[2] ?? '') === 'boolean')
		return { value: bare[2] ?? '', op: bare[1] ? 'no' : 'yes', to: '' };
	return null;
}

/** An expression as rows, or null when it is more than they can say */
export function ruleOf(when: string, kindOf: (name: string) => Kind | undefined): Rule | null {
	const found = split(when);
	if (!found) return null;
	const tests = found.parts.map((p) => testOf(p, kindOf));
	return tests.every((x) => x !== null) ? { all: found.all, tests } : null;
}

function testText(x: Test, kind: Kind): string {
	// A test that is not finished is written as far as it goes: the check then names it, and nothing is dropped
	if (!x.value) return '';
	const number = x.to.trim().replace(/^(-?\d+),(\d+)$/, '$1.$2');
	const to = kind === 'number' ? number : quote(x.to);
	switch (x.op) {
		case 'is':
			return `${x.value} == ${to}`;
		case 'is_not':
			return `${x.value} != ${to}`;
		case 'starts':
			return `starts_with(${x.value}, ${to})`;
		case 'ends':
			return `ends_with(${x.value}, ${to})`;
		case 'contains':
			return `contains(${x.value}, ${to})`;
		case 'empty':
			return `${x.value} == ''`;
		case 'filled':
			return `${x.value} != ''`;
		case 'more':
			return `${x.value} > ${to}`;
		case 'less':
			return `${x.value} < ${to}`;
		case 'at_least':
			return `${x.value} >= ${to}`;
		case 'at_most':
			return `${x.value} <= ${to}`;
		case 'yes':
			return `${x.value} == true`;
		case 'no':
			return `${x.value} == false`;
	}
}

/** The expression the document keeps for the rows */
export const expressionOf = (rule: Rule, kindOf: (name: string) => Kind | undefined): string =>
	rule.tests.map((x) => testText(x, kindOf(x.value) ?? 'string')).join(rule.all ? ' && ' : ' || ');

/** A value by its words: "the caller's number", or the variable's name */
export function valueName(name: string): string {
	const key = VALUE_KEY[name];
	return key ? t(key) : name;
}

const upperFirst = (s: string) => s.charAt(0).toLocaleUpperCase() + s.slice(1);

/** A condition as a person reads it; an expression with more in it as it is written */
export function whenText(when: string): string {
	const text = when.trim();
	if (text === 'true') return t('callflows.when.always');
	if (!text) return '';
	const rule = ruleOf(text, () => undefined);
	if (!rule) return text;
	const words = rule.tests.map((x) => t(WHEN_KEY[x.op], { value: valueName(x.value), to: x.to }));
	return upperFirst(rule.all ? formatWords(words) : either(words));
}
