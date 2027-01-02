/**
 * The words of the designer: a port's name, a field's label and hint, the
 * kinds of things a prompt item can be. Keys built from a word at run time
 * are tables of literal keys here, so the language test finds them.
 */

import type { FlowNode } from '#lib/api/callflows.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { whenText } from './condition.ts';

/** The names of the fixed ports */
export const PORT_KEY: Readonly<Record<string, string>> = {
	next: 'callflows.port.next',
	timeout: 'callflows.port.timeout',
	invalid: 'callflows.port.invalid',
	valid: 'callflows.port.valid',
	recorded: 'callflows.port.recorded',
	empty: 'callflows.port.empty',
	not_kept: 'callflows.port.not_kept',
	recognized: 'callflows.port.recognized',
	no_match: 'callflows.port.no_match',
	error: 'callflows.port.error',
	else: 'callflows.port.else',
	match: 'callflows.port.match',
	open: 'callflows.port.open',
	closed: 'callflows.port.closed',
	break: 'callflows.port.break',
	holiday: 'callflows.port.holiday',
	repeat: 'callflows.port.repeat',
	done: 'callflows.port.done',
	ok: 'callflows.port.ok',
	found: 'callflows.port.found',
	not_found: 'callflows.port.not_found',
	sent: 'callflows.port.sent',
	failed: 'callflows.port.failed',
	available: 'callflows.port.available',
	busy: 'callflows.port.busy',
	nobody: 'callflows.port.nobody',
	not_agent: 'callflows.port.not_agent',
	after_call: 'callflows.port.after_call',
	no_answer: 'callflows.port.no_answer',
	unavailable: 'callflows.port.unavailable',
	not_allowed: 'callflows.port.not_allowed',
	ended: 'callflows.port.ended',
	time_up: 'callflows.port.time_up',
	declined: 'callflows.port.declined',
	sent_on: 'callflows.port.sent_on'
};

/** Outputs that mean something else at one kind of step */
const PORT_AT: Readonly<Record<string, string>> = {
	'input:invalid': 'callflows.port.wrong_entry',
	'sub_flow:done': 'callflows.port.went_back',
	'agent_login:done': 'callflows.port.agent_done'
};

/** The way a call takes instead of an optional one that leads nowhere; without one here the call ends */
export const WAY_INSTEAD: Readonly<Record<string, string>> = {
	'record:not_kept': 'empty',
	'discord:not_allowed': 'unavailable',
	'discord:declined': 'no_answer'
};

/** What the server calls an output in a finding: it knows the output, not the step it is of */
export const plainPort = (port: string): string =>
	/^[0-9*#]$/.test(port) ? t('callflows.port_key', { key: port }) : textOf(PORT_KEY, port);

/** When a way is taken, as the words on its line: "Presses 1", "No key", "Closed" */
export function portLabel(node: FlowNode, port: string): string {
	if (node.type === 'menu' && !(port in PORT_KEY)) return t('callflows.port_key', { key: port });
	if (node.type === 'condition') {
		const branches = Array.isArray(node.config.branches)
			? (node.config.branches as { id: string; label?: string; when?: string }[])
			: [];
		// A branch may have the id of another component's way, such as "unavailable"
		const b = branches.find((x) => x.id === port);
		if (b || !(port in PORT_KEY))
			return b?.label || whenText(b?.when ?? '') || t('callflows.port.no_condition');
	}
	const key = PORT_AT[`${node.type}:${port}`] ?? PORT_KEY[port];
	return key ? t(key) : port;
}

/** The names of the component types */
export const TYPE_KEY: Readonly<Record<string, string>> = {
	start: 'callflows.type.start',
	play: 'callflows.type.play',
	menu: 'callflows.type.menu',
	input: 'callflows.type.input',
	record: 'callflows.type.record',
	transfer: 'callflows.type.transfer',
	discord: 'callflows.type.discord',
	disconnect: 'callflows.type.disconnect',
	speech_input: 'callflows.type.speech_input',
	condition: 'callflows.type.condition',
	date_time: 'callflows.type.date_time',
	office_hours: 'callflows.type.office_hours',
	set: 'callflows.type.set',
	loop: 'callflows.type.loop',
	log: 'callflows.type.log',
	http_request: 'callflows.type.http_request',
	lookup: 'callflows.type.lookup',
	email: 'callflows.type.email',
	make_call: 'callflows.type.make_call',
	extension_status: 'callflows.type.extension_status',
	set_language: 'callflows.type.set_language',
	queue_status: 'callflows.type.queue_status',
	agent_login: 'callflows.type.agent_login',
	record_call: 'callflows.type.record_call',
	send_sms: 'callflows.type.send_sms',
	chat_post: 'callflows.type.chat_post',
	webhook_event: 'callflows.type.webhook_event',
	sub_flow: 'callflows.type.sub_flow',
	go_back: 'callflows.type.go_back',
	tag_call: 'callflows.type.tag_call',
	show_caller_as: 'callflows.type.show_caller_as'
};

/** What each component type does, in one sentence */
export const TYPE_ABOUT_KEY: Readonly<Record<string, string>> = {
	start: 'callflows.type_about.start',
	play: 'callflows.type_about.play',
	menu: 'callflows.type_about.menu',
	input: 'callflows.type_about.input',
	record: 'callflows.type_about.record',
	transfer: 'callflows.type_about.transfer',
	discord: 'callflows.type_about.discord',
	disconnect: 'callflows.type_about.disconnect',
	speech_input: 'callflows.type_about.speech_input',
	condition: 'callflows.type_about.condition',
	date_time: 'callflows.type_about.date_time',
	office_hours: 'callflows.type_about.office_hours',
	set: 'callflows.type_about.set',
	loop: 'callflows.type_about.loop',
	log: 'callflows.type_about.log',
	http_request: 'callflows.type_about.http_request',
	lookup: 'callflows.type_about.lookup',
	email: 'callflows.type_about.email',
	make_call: 'callflows.type_about.make_call',
	extension_status: 'callflows.type_about.extension_status',
	set_language: 'callflows.type_about.set_language',
	queue_status: 'callflows.type_about.queue_status',
	agent_login: 'callflows.type_about.agent_login',
	record_call: 'callflows.type_about.record_call',
	send_sms: 'callflows.type_about.send_sms',
	chat_post: 'callflows.type_about.chat_post',
	webhook_event: 'callflows.type_about.webhook_event',
	sub_flow: 'callflows.type_about.sub_flow',
	go_back: 'callflows.type_about.go_back',
	tag_call: 'callflows.type_about.tag_call',
	show_caller_as: 'callflows.type_about.show_caller_as'
};

/** The text of a key a table gives for a word, or the fallback when the table has none */
export function textOf(table: Readonly<Record<string, string>>, word: string, fallback = word): string {
	const key = table[word];
	return key ? t(key) : fallback;
}

export const typeName = (type: string) => textOf(TYPE_KEY, type);

/** The labels of the settings, by name; one word serves every component that has it */
export const FIELD_KEY: Readonly<Record<string, string>> = {
	prompts: 'callflows.field.prompts',
	interruptible: 'callflows.field.interruptible',
	options: 'callflows.field.options',
	timeout_seconds: 'callflows.field.timeout_seconds',
	repeats: 'callflows.field.repeats',
	max_invalid: 'callflows.field.max_invalid',
	hide_key: 'callflows.field.hide_key',
	variable: 'callflows.field.variable',
	min_digits: 'callflows.field.min_digits',
	max_digits: 'callflows.field.max_digits',
	stop_key: 'callflows.field.stop_key',
	digit_timeout_seconds: 'callflows.field.digit_timeout_seconds',
	valid: 'callflows.field.valid',
	max_seconds: 'callflows.field.max_seconds',
	silence_seconds: 'callflows.field.silence_seconds',
	quiet_level: 'callflows.field.quiet_level',
	heard_ms: 'callflows.field.heard_ms',
	beep: 'callflows.field.beep',
	target: 'callflows.field.target',
	destination: 'callflows.field.destination',
	number: 'callflows.field.number',
	reach: 'callflows.field.reach',
	branches: 'callflows.field.branches',
	times: 'callflows.field.times',
	dates: 'callflows.field.dates',
	dids: 'callflows.field.dids',
	schedule_id: 'callflows.field.schedule_id',
	assignments: 'callflows.field.assignments',
	count: 'callflows.field.count',
	message: 'callflows.field.message',
	method: 'callflows.field.method',
	url: 'callflows.field.url',
	headers: 'callflows.field.headers',
	body: 'callflows.field.body',
	content_type: 'callflows.field.content_type',
	timeout_ms: 'callflows.field.timeout_ms',
	max_bytes: 'callflows.field.max_bytes',
	status_variable: 'callflows.field.status_variable',
	body_variable: 'callflows.field.body_variable',
	extract: 'callflows.field.extract',
	provider: 'callflows.field.provider',
	name_variable: 'callflows.field.name_variable',
	company_variable: 'callflows.field.company_variable',
	to: 'callflows.field.to',
	subject: 'callflows.field.subject',
	extension_id: 'callflows.field.extension_id',
	when: 'callflows.field.when',
	while_waiting: 'callflows.field.while_waiting',
	language: 'callflows.field.language',
	queue_id: 'callflows.field.queue_id',
	action: 'callflows.field.action',
	waiting_variable: 'callflows.field.waiting_variable',
	longest_variable: 'callflows.field.longest_variable',
	record: 'callflows.field.record',
	recording: 'callflows.field.recording',
	text: 'callflows.field.text',
	event: 'callflows.field.event',
	variables: 'callflows.field.variables',
	flow_id: 'callflows.field.flow_id',
	inputs: 'callflows.field.inputs',
	outputs: 'callflows.field.outputs',
	tag: 'callflows.field.tag',
	name: 'callflows.field.name',
	channel_id: 'callflows.field.channel_id',
	alone_seconds: 'callflows.field.alone_seconds',
	max_minutes: 'callflows.field.max_minutes',
	welcome: 'discord.welcome',
	waiting: 'discord.waiting',
	music_class: 'discord.music_class',
	mute_hint: 'discord.mute_hint',
	enter: 'callflows.field.enter',
	ring_seconds: 'callflows.field.ring_seconds',
	chat_message: 'callflows.field.chat_message',
	sound_join: 'discord.sound_join',
	sound_leave: 'discord.sound_leave',
	sound_ring: 'discord.sound_ring'
};

/** Hints under some settings */
export const FIELD_HINT_KEY: Readonly<Record<string, string>> = {
	valid: 'callflows.hint.valid',
	url: 'callflows.hint.url',
	body: 'callflows.hint.body',
	recording: 'callflows.hint.recording',
	number: 'callflows.hint.number',
	reach: 'callflows.hint.reach',
	message: 'callflows.hint.message',
	interruptible: 'callflows.hint.interruptible',
	hide_key: 'callflows.hint.hide_key',
	dids: 'callflows.hint.dids',
	extract: 'callflows.hint.extract',
	timeout_ms: 'callflows.hint.timeout_ms',
	max_bytes: 'callflows.hint.max_bytes',
	stop_key: 'callflows.hint.stop_key',
	quiet_level: 'callflows.hint.quiet_level',
	heard_ms: 'callflows.hint.heard_ms',
	event: 'callflows.hint.event',
	inputs: 'callflows.hint.inputs',
	outputs: 'callflows.hint.outputs',
	tag: 'callflows.hint.tag',
	alone_seconds: 'callflows.hint.alone_seconds',
	max_minutes: 'callflows.hint.max_minutes',
	enter: 'callflows.hint.enter'
};

export const fieldLabel = (name: string) => textOf(FIELD_KEY, name);
export const fieldHint = (name: string) => (FIELD_HINT_KEY[name] ? textOf(FIELD_HINT_KEY, name) : undefined);

/** The words of the choices of choice settings */
export const CHOICE_KEY: Readonly<Record<string, string>> = {
	destination: 'callflows.choice.destination',
	number: 'callflows.choice.number',
	internal: 'callflows.choice.internal',
	outside: 'callflows.choice.outside',
	now: 'callflows.choice.now',
	after_call: 'callflows.choice.after_call',
	phonebook: 'callflows.choice.phonebook',
	providers: 'callflows.choice.providers',
	yes: 'callflows.choice.yes',
	no: 'callflows.choice.no',
	login: 'callflows.choice.login',
	logout: 'callflows.choice.logout',
	'': 'callflows.choice.as_channel',
	standard: 'discord.welcome_standard',
	music: 'discord.waiting_music',
	ringing: 'discord.waiting_ringing',
	none: 'discord.nothing',
	on: 'callflows.choice.on',
	off: 'callflows.choice.off',
	join: 'callflows.choice.join',
	ring: 'callflows.choice.ring'
};

/** The words of the choices of a sound in Discord */
export const SOUND_CHOICE_KEY: Readonly<Record<string, string>> = {
	'': 'callflows.choice.as_channel',
	standard: 'discord.sound_standard',
	none: 'discord.sound_none'
};

export const choiceLabel = (v: string) => textOf(CHOICE_KEY, v);

/** The results of a test run */
export const RESULT_KEY: Readonly<Record<string, string>> = {
	transfer: 'callflows.result.transfer',
	disconnect: 'callflows.result.disconnect',
	error: 'callflows.result.error',
	limit: 'callflows.result.limit',
	left: 'callflows.result.left',
	running: 'callflows.result.running',
	not_published: 'callflows.result.not_published',
	loop_limit: 'callflows.result.loop_limit',
	sub_flow: 'callflows.result.sub_flow',
	went_back: 'callflows.result.went_back'
};

/** The weekdays of a time rule, 1 for Monday */
export const DAYS = [1, 2, 3, 4, 5, 6, 7] as const;

/** Examples of code the fields take; code is the same in every language */
export const EXAMPLE = {
	when: "caller.number == '+493023125017'",
	value: 'tries + 1',
	path: 'customer.name',
	header: 'Authorization',
	headerValue: 'Bearer {{secret.api_key}}'
} as const;

/** The steps as a person asks for them ("Say something"), in the add dialog */
export const ADD_KEY: Readonly<Record<string, string>> = {
	play: 'callflows.story.add.play',
	menu: 'callflows.story.add.menu',
	input: 'callflows.story.add.input',
	speech_input: 'callflows.story.add.speech_input',
	record: 'callflows.story.add.record',
	transfer: 'callflows.story.add.transfer',
	discord: 'callflows.story.add.discord',
	disconnect: 'callflows.story.add.disconnect',
	make_call: 'callflows.story.add.make_call',
	office_hours: 'callflows.story.add.office_hours',
	date_time: 'callflows.story.add.date_time',
	condition: 'callflows.story.add.condition',
	loop: 'callflows.story.add.loop',
	http_request: 'callflows.story.add.http_request',
	lookup: 'callflows.story.add.lookup',
	email: 'callflows.story.add.email',
	set: 'callflows.story.add.set',
	extension_status: 'callflows.story.add.extension_status',
	log: 'callflows.story.add.log',
	set_language: 'callflows.story.add.set_language',
	queue_status: 'callflows.story.add.queue_status',
	agent_login: 'callflows.story.add.agent_login',
	record_call: 'callflows.story.add.record_call',
	send_sms: 'callflows.story.add.send_sms',
	chat_post: 'callflows.story.add.chat_post',
	webhook_event: 'callflows.story.add.webhook_event',
	sub_flow: 'callflows.story.add.sub_flow',
	go_back: 'callflows.story.add.go_back',
	tag_call: 'callflows.story.add.tag_call',
	show_caller_as: 'callflows.story.add.show_caller_as'
};

/** A few words under each step in the sidebar */
export const SHORT_KEY: Readonly<Record<string, string>> = {
	play: 'callflows.story.short.play',
	menu: 'callflows.story.short.menu',
	transfer: 'callflows.story.short.transfer',
	office_hours: 'callflows.story.short.office_hours',
	record: 'callflows.story.short.record',
	email: 'callflows.story.short.email',
	disconnect: 'callflows.story.short.disconnect',
	input: 'callflows.story.short.input',
	speech_input: 'callflows.story.short.speech_input',
	set_language: 'callflows.story.short.set_language',
	discord: 'callflows.story.short.discord',
	condition: 'callflows.story.short.condition',
	date_time: 'callflows.story.short.date_time',
	queue_status: 'callflows.story.short.queue_status',
	loop: 'callflows.story.short.loop',
	http_request: 'callflows.story.short.http_request',
	lookup: 'callflows.story.short.lookup',
	send_sms: 'callflows.story.short.send_sms',
	chat_post: 'callflows.story.short.chat_post',
	webhook_event: 'callflows.story.short.webhook_event',
	make_call: 'callflows.story.short.make_call',
	sub_flow: 'callflows.story.short.sub_flow',
	go_back: 'callflows.story.short.go_back',
	record_call: 'callflows.story.short.record_call',
	tag_call: 'callflows.story.short.tag_call',
	show_caller_as: 'callflows.story.short.show_caller_as',
	agent_login: 'callflows.story.short.agent_login',
	set: 'callflows.story.short.set',
	extension_status: 'callflows.story.short.extension_status',
	log: 'callflows.story.short.log'
};

/** The steps in the picker: the common ones first, then the rest by what they are for */
export const STEP_GROUPS: readonly { key: string; types: readonly string[] }[] = [
	{
		key: 'callflows.story.group.common',
		types: ['play', 'menu', 'transfer', 'office_hours', 'record', 'email', 'disconnect']
	},
	{ key: 'callflows.story.group.say', types: ['input', 'speech_input', 'set_language'] },
	{ key: 'callflows.story.group.decide', types: ['condition', 'date_time', 'queue_status', 'loop'] },
	{
		key: 'callflows.story.group.systems',
		types: ['http_request', 'lookup', 'send_sms', 'chat_post', 'webhook_event']
	},
	{ key: 'callflows.story.group.send', types: ['discord', 'make_call', 'sub_flow', 'go_back'] },
	{
		key: 'callflows.story.group.keep',
		types: ['record_call', 'tag_call', 'show_caller_as', 'agent_login', 'set', 'extension_status', 'log']
	}
];
