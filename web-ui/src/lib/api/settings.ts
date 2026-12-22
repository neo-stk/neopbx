/**
 * /api/settings/general and /api/settings/network: Settings › General
 * (server name, default language, time zone, default formats and clock)
 * and Settings › Network (SIP and audio ports, the external address, the
 * local networks). Both need server.config. A save of the network applies
 * Asterisk's configuration and says whether Asterisk needs a restart.
 * Shapes as in openapi.json (GeneralSettings, NetworkSettings,
 * NetworkSaved).
 */

import * as v from 'valibot';
import { api, wrapped } from './client.ts';

export const GeneralSettings = v.object({
	server_name: v.string(),
	default_language: v.string(),
	time_zone: v.string(),
	/** '' for the console language's formats */
	default_formats: v.string(),
	/** '', 12h or 24h */
	default_clock: v.string()
});
export type GeneralSettings = v.InferOutput<typeof GeneralSettings>;

export const NetworkSettings = v.object({
	sip_port: v.number(),
	sip_tls_port: v.number(),
	rtp_port_start: v.number(),
	rtp_port_end: v.number(),
	/** off, on, or auto: on when the machine has a public IPv6 address */
	sip_ipv6: v.string(),
	external_address: v.string(),
	local_networks: v.array(v.string()),
	automatic_local_networks: v.array(v.string())
});
export type NetworkSettings = v.InferOutput<typeof NetworkSettings>;

export const NetworkSaved = v.object({
	settings: NetworkSettings,
	/** What the apply after the save did; null when the server runs without Asterisk */
	apply: v.nullable(
		v.object({
			restart_needed: v.boolean(),
			restart_files: v.array(v.string()),
			error: v.nullable(v.object({ code: v.string(), message: v.string() }))
		})
	)
});
export type NetworkSaved = v.InferOutput<typeof NetworkSaved>;

export function getGeneralSettings(signal?: AbortSignal): Promise<GeneralSettings> {
	return api(wrapped(GeneralSettings), '/api/settings/general', { signal });
}

export function saveGeneralSettings(body: Partial<GeneralSettings>): Promise<GeneralSettings> {
	return api(wrapped(GeneralSettings), '/api/settings/general', { method: 'PATCH', body });
}

export function getNetworkSettings(signal?: AbortSignal): Promise<NetworkSettings> {
	return api(wrapped(NetworkSettings), '/api/settings/network', { signal });
}

export function saveNetworkSettings(body: Partial<NetworkSettings>): Promise<NetworkSaved> {
	return api(wrapped(NetworkSaved), '/api/settings/network', { method: 'PATCH', body });
}
