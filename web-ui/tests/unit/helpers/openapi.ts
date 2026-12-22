/**
 * neopbx-server/openapi/openapi.json for the unit tests: its schemas, a
 * check of a JSON value against one, and the recorded fixtures the tests
 * compare with it (people/api-fixtures.test.ts,
 * settings/api-fixtures.test.ts). The server's contract suite holds the
 * real answers against the same file (neopbx-server/console/contract).
 */
import fs from 'node:fs';
import path from 'node:path';

export type Json = null | boolean | number | string | Json[] | { [k: string]: Json };
export type Schema = { [k: string]: Json };

const root = path.resolve(__dirname, '../../..');
export const openapi = JSON.parse(
	fs.readFileSync(path.join(root, '../neopbx-server/openapi/openapi.json'), 'utf8')
) as Schema;

/** A fixture file of a folder of tests/fixtures */
export const fixtureOf =
	(folder: string) =>
	(name: string): Json =>
		JSON.parse(fs.readFileSync(path.join(root, 'tests/fixtures', folder, `${name}.json`), 'utf8')) as Json;

export function resolveRef(ref: string): Schema {
	let node: Json = openapi;
	for (const part of ref.replace(/^#\//, '').split('/')) node = (node as Schema)[part] as Json;
	return node as Schema;
}

/** A schema with its $ref followed */
export function resolved(schema: Schema): Schema {
	let s = schema;
	while (typeof s.$ref === 'string') s = resolveRef(s.$ref);
	return s;
}

/** A component schema by name: components.schemas.<name> */
export function component(name: string): Schema {
	const s = ((openapi.components as Schema).schemas as Schema)[name];
	if (!s) throw new Error(`openapi.json has no schema ${name}`);
	return s as Schema;
}

/**
 * The schema of a part of a component or of an operation's answer:
 * "CertificateStatus.sources[]" is what the items of its member sources
 * are, "GET /api/x > data" the member data of that answer. A member that
 * takes null as well is its other value.
 */
export function described(ref: string): Schema {
	const [start = '', inside = ''] = ref.includes(' > ')
		? ref.split(' > ')
		: [ref.split('.')[0], ref.split('.').slice(1).join('.')];
	const [method = '', route = ''] = start.split(' ');
	let s = start.includes(' ') ? answerSchema(method.toLowerCase(), route) : component(start);
	for (const step of inside ? inside.split('.') : []) {
		const name = step.replace(/\[\]$/, '');
		const member = flatObject(s).properties[name] as Schema | undefined;
		if (!member) throw new Error(`openapi.json: ${ref} has no ${name}`);
		s = notNull(resolved(member));
		if (step.endsWith('[]')) s = notNull(resolved(s.items as Schema));
	}
	return s;
}

/** A schema of one value or null as that value's schema */
function notNull(s: Schema): Schema {
	const rest = ((s.oneOf ?? s.anyOf ?? []) as Schema[]).filter((x) => resolved(x).type !== 'null');
	return rest.length === 1 ? resolved(rest[0]!) : s;
}

/** The success answer's schema of an operation */
export function answerSchema(method: string, route: string): Schema {
	const op = ((openapi.paths as Schema)[route] as Schema)[method] as Schema;
	const responses = op.responses as Schema;
	const ok = Object.keys(responses).find((c) => c.startsWith('2'));
	return (((responses[ok!] as Schema).content as Schema)['application/json'] as Schema).schema as Schema;
}

/**
 * An object schema as one: the members of its allOf parts and its own,
 * required from all of them, closed when a part or the schema itself says
 * additionalProperties or unevaluatedProperties false.
 */
export function flatObject(schema: Schema): { properties: Schema; required: string[]; closed: boolean } {
	const s = resolved(schema);
	const parts = [
		...((s.allOf ?? []) as Schema[]).map((p) => flatObject(p)),
		{
			properties: (s.properties ?? {}) as Schema,
			required: (s.required ?? []) as string[],
			closed: s.additionalProperties === false || s.unevaluatedProperties === false
		}
	];
	const properties: Schema = {};
	for (const p of parts)
		for (const [k, sub] of Object.entries(p.properties)) {
			// A part may only narrow a member another part names (Page's items)
			const before = properties[k] as Schema | undefined;
			properties[k] = before ? { ...resolved(before), ...resolved(sub as Schema) } : sub;
		}
	return {
		properties,
		required: [...new Set(parts.flatMap((p) => p.required))],
		closed: parts.some((p) => p.closed)
	};
}

const typeOf = (x: Json): string =>
	x === null ? 'null' : Array.isArray(x) ? 'array' : Number.isInteger(x) ? 'integer' : typeof x;

/**
 * The JSON Schema the OpenAPI file uses: $ref, allOf, oneOf, type (one or
 * a list), pattern, enum, const, required, properties, additionalProperties and
 * unevaluatedProperties (false or a schema), items. Answers the problems,
 * empty when it fits.
 */
export function check(schema: Schema, value: Json, at = '$'): string[] {
	const s = resolved(schema);
	if (Array.isArray(s.oneOf)) {
		const fits = s.oneOf.filter((x) => check(x as Schema, value, at).length === 0).length;
		return fits === 1 ? [] : [`${at}: fits ${fits} of oneOf`];
	}
	const out: string[] = [];
	if ('const' in s && value !== s.const) out.push(`${at}: not ${JSON.stringify(s.const)}`);
	if (typeof s.pattern === 'string' && typeof value === 'string' && !new RegExp(s.pattern).test(value))
		out.push(`${at}: string does not match ${s.pattern}`);
	if (Array.isArray(s.enum) && !s.enum.includes(value as never))
		out.push(`${at}: ${JSON.stringify(value)} not in enum`);
	if (s.type !== undefined) {
		const types = (Array.isArray(s.type) ? s.type : [s.type]) as string[];
		const t = typeOf(value);
		const ok = types.includes(t) || (t === 'integer' && types.includes('number'));
		if (!ok) return [...out, `${at}: ${t}, wanted ${types.join(' or ')}`];
	}
	if (value && typeof value === 'object' && !Array.isArray(value)) {
		const { properties, required, closed } = flatObject(s);
		for (const r of required) if (!(r in value)) out.push(`${at}.${r}: missing`);
		for (const [k, sub] of Object.entries(value)) {
			if (k in properties) out.push(...check(properties[k] as Schema, sub, `${at}.${k}`));
			else if (closed) out.push(`${at}.${k}: not in the schema`);
			else if (s.additionalProperties && typeof s.additionalProperties === 'object')
				out.push(...check(s.additionalProperties as Schema, sub, `${at}.${k}`));
		}
	}
	if (Array.isArray(value)) {
		const items = (Array.isArray(s.allOf) ? flatArrayItems(s) : s.items) as Schema | undefined;
		if (items) value.forEach((x, i) => out.push(...check(items, x, `${at}[${i}]`)));
	}
	return out;
}

function flatArrayItems(s: Schema): Json | undefined {
	return s.items ?? ((s.allOf as Schema[]).map((p) => resolved(p).items).find(Boolean) as Json | undefined);
}
