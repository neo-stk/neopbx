/**
 * /api/people: each account with its extension, devices, direct numbers,
 * status, voicemail box and whether calls reach it now (GET /api/people,
 * GET /api/people/{id}), and Add a person in one request (POST /api/people:
 * the account with its extension, desk phone and voicemail box, all or
 * nothing). The shapes are those of openapi.json (Person, PersonDetail,
 * PersonPage, PersonExtension, PersonDevice, PersonPresence); docs/people.md
 * says which permission shows which part. A part the caller may not see is
 * null.
 */

import * as v from 'valibot';
import { api, wrapped } from './client.ts';
import { PasswordLink, User, pageOf, type NewUser } from './users.ts';

export const REACHES = [
	'reachable',
	'unreachable',
	'no_device',
	'no_extension',
	'extension_off',
	'disabled',
	'unknown'
] as const;
export type Reach = (typeof REACHES)[number];

export const PersonExtension = v.object({
	id: v.string(),
	number: v.string(),
	name: v.string(),
	department_id: v.string(),
	department_name: v.string(),
	enabled: v.boolean(),
	outbound_caller_id: v.string()
});
export type PersonExtension = v.InferOutput<typeof PersonExtension>;

export const PersonDevice = v.object({
	id: v.string(),
	name: v.string(),
	kind: v.string(),
	/** web, desktop or mobile for a device the person's own client made */
	client_kind: v.string(),
	enabled: v.boolean(),
	state: v.picklist(['online', 'offline', 'unknown']),
	last_seen_at: v.nullable(v.string())
});
export type PersonDevice = v.InferOutput<typeof PersonDevice>;

export const PersonPresence = v.object({ status: v.string(), status_message: v.string(), line: v.string() });
export type PersonPresence = v.InferOutput<typeof PersonPresence>;

export const Person = v.object({
	user: User,
	extension: v.nullable(PersonExtension),
	devices: v.nullable(v.array(PersonDevice)),
	direct_numbers: v.nullable(v.array(v.string())),
	presence: v.nullable(PersonPresence),
	voicemail_box_id: v.string(),
	reach: v.picklist(REACHES)
});
export type Person = v.InferOutput<typeof Person>;

export const ENGINES = ['off', 'connected', 'disconnected'] as const;
export type Engine = (typeof ENGINES)[number];

export const ReachCounts = v.object({
	everyone: v.number(),
	reachable: v.number(),
	unreachable: v.number(),
	no_device: v.number()
});
export type ReachCounts = v.InferOutput<typeof ReachCounts>;

export const PersonPage = v.object({
	...pageOf(Person).entries,
	counts: ReachCounts,
	engine: v.picklist(ENGINES)
});
export type PersonPage = v.InferOutput<typeof PersonPage>;

/** The flags of the list (?flag=): addresses that link nobody, directory accounts whose entry is gone, and those the directory check could not check for a while */
export const FLAGS = [
	'email_unconfirmed',
	'email_duplicate',
	'directory_entry_gone',
	'directory_unchecked'
] as const;
export type PeopleFlag = (typeof FLAGS)[number];

export interface PeopleQuery {
	q?: string;
	department_id?: string;
	reach?: '' | 'reachable' | 'unreachable' | 'no_device';
	/** Accounts the Admin home's rows point at (FLAGS) */
	flag?: '' | PeopleFlag;
	/** A field, with '-' in front from the end */
	sort?: string;
	limit: number;
	offset: number;
}

export function listPeople(query: PeopleQuery, signal?: AbortSignal): Promise<PersonPage> {
	return api(wrapped(PersonPage), '/api/people', { query: { ...query }, signal });
}

/** One person with engine as the list has it (PersonDetail) */
export const PersonDetail = v.object({
	...Person.entries,
	engine: v.picklist(ENGINES),
	/** What the caller may change of this person, as the server decides it for their departments */
	may: v.object({
		edit_account: v.boolean(),
		manage_sign_in: v.boolean(),
		delete_account: v.boolean(),
		release_directory_entry: v.boolean(),
		edit_extension: v.boolean(),
		delete_extension: v.boolean(),
		edit_status: v.boolean(),
		edit_forwarding: v.boolean(),
		edit_voicemail: v.boolean()
	})
});
export type PersonDetail = v.InferOutput<typeof PersonDetail>;

export function getPerson(id: string, signal?: AbortSignal): Promise<PersonDetail> {
	return api(wrapped(PersonDetail), `/api/people/${encodeURIComponent(id)}`, { signal });
}

/** The extension of a new person: its number, a desk phone on it, and whether its voicemail box stays on */
export interface NewPersonExtension {
	number: string;
	desk_phone?: boolean;
	desk_phone_name?: string;
	voicemail?: boolean;
}

export interface NewPerson extends NewUser {
	/** Left out for an account alone */
	extension?: NewPersonExtension;
}

export const PersonCreated = v.object({
	user: User,
	password_link: v.nullable(PasswordLink),
	extension: v.nullable(v.object({ id: v.string(), number: v.string() })),
	desk_phone_id: v.nullable(v.string()),
	voicemail_box_id: v.nullable(v.string())
});
export type PersonCreated = v.InferOutput<typeof PersonCreated>;

/** Adds a person whole: a part the server refuses makes nothing (a desk phone needs a step-up first) */
export function addPerson(body: NewPerson): Promise<PersonCreated> {
	return api(wrapped(PersonCreated), '/api/people', { method: 'POST', body });
}
