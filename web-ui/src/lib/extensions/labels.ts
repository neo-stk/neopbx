/**
 * Language keys the extension pages pick at run time, as tables of literal
 * keys so the language file test finds every one.
 */

import type {
	DeviceKind,
	OutboundCalls,
	RegistrationState,
	ShowNumber,
	Transport
} from '#lib/api/extensions.ts';
import { KIND_KEY } from '#lib/callrules/callrules.ts';

type Tone = 'good' | 'waiting' | 'neutral' | 'warning' | 'danger';

export const DEVICE_KIND_KEY: Readonly<Record<DeviceKind, string>> = {
	desk_phone: 'extensions.kind_desk_phone',
	web: 'extensions.kind_web',
	app: 'extensions.kind_app',
	adapter: 'extensions.kind_adapter',
	sip: 'extensions.kind_sip'
};

export const DEVICE_KIND_HINT_KEY: Readonly<Record<DeviceKind, string>> = {
	desk_phone: 'extensions.kind_desk_phone_hint',
	web: 'extensions.kind_web_hint',
	app: 'extensions.kind_app_hint',
	adapter: 'extensions.kind_adapter_hint',
	sip: 'extensions.kind_sip_hint'
};

export const TRANSPORT_KEY: Readonly<Record<Transport, string>> = {
	udp: 'extensions.transport_udp',
	tcp: 'extensions.transport_tcp',
	tls: 'extensions.transport_tls',
	ws: 'extensions.transport_ws'
};

export const OUTBOUND_KEY: Readonly<Record<OutboundCalls, string>> = {
	all: 'extensions.outbound_all',
	national: 'extensions.outbound_national',
	internal: 'extensions.outbound_internal'
};

/** The choices of their own; the department's default names what it does */
export const SHOW_NUMBER_KEY: Readonly<Record<Exclude<ShowNumber, 'department'>, string>> = {
	always: 'extensions.show_number_always',
	never: 'extensions.show_number_never'
};

/** The word and tone of a device's registration */
export const REGISTRATION: Readonly<Record<RegistrationState, { key: string; tone: Tone }>> = {
	online: { key: 'extensions.reg_online', tone: 'good' },
	offline: { key: 'extensions.reg_offline', tone: 'neutral' },
	unknown: { key: 'extensions.reg_unknown', tone: 'waiting' }
};

/** What owns a number in the number space, by kind; a kind the console does not know yet shows its key */
export const NUMBER_KIND_KEY: Readonly<Record<string, string>> = {
	...KIND_KEY,
	extension: 'extensions.owner_extension',
	park_slot: 'presence.kind_park'
};

/** Transports a device of a kind may use: WebSocket only for the web caller and the apps */
export function transportsFor(kind: DeviceKind): Transport[] {
	return kind === 'web' || kind === 'app' ? ['udp', 'tcp', 'tls', 'ws'] : ['udp', 'tcp', 'tls'];
}

/** The transport a new device of a kind gets, as the server picks it */
export function defaultTransport(kind: DeviceKind): Transport {
	return kind === 'web' ? 'ws' : 'udp';
}

/** Kinds whose credentials are set up by hand, so the dialog offers a QR code for a softphone */
export function softphoneKind(kind: DeviceKind): boolean {
	return kind === 'app' || kind === 'sip';
}
