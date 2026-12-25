/**
 * /api/certificates: the server's certificate for HTTPS and SIP over TLS,
 * its sources (ACME, uploaded, files, self-signed), the ACME state and
 * the settings. Every write changes the key the server uses, so a browser
 * session needs a step-up first (withStepUp). No answer holds a private
 * key. Shapes as in openapi.json (Certificate, CertificateStatus).
 */

import * as v from 'valibot';
import { api, wrapped } from './client.ts';

export const SOURCES = ['acme', 'uploaded', 'files', 'self_signed'] as const;
export type CertSource = (typeof SOURCES)[number];

const Source = v.picklist(SOURCES);

export const Certificate = v.object({
	names: v.array(v.string()),
	subject: v.string(),
	issuer: v.string(),
	not_before: v.string(),
	not_after: v.string(),
	days_left: v.number(),
	serial: v.string(),
	fingerprint_sha256: v.string(),
	key_type: v.string(),
	self_signed: v.boolean(),
	trusted: v.boolean(),
	chain_length: v.number()
});
export type Certificate = v.InferOutput<typeof Certificate>;

export const SourceState = v.object({
	source: Source,
	certificate: v.nullable(Certificate),
	error_code: v.nullable(v.string()),
	/** The reason as a sentence in the request's language */
	error: v.nullable(v.string()),
	/** The technical reason: the file that does not read, the name it holds */
	detail: v.nullable(v.string())
});
export type SourceState = v.InferOutput<typeof SourceState>;

export const ACMEState = v.object({
	directory: v.string(),
	directory_name: v.picklist(['letsencrypt', 'letsencrypt-staging', 'custom']),
	email: v.nullable(v.string()),
	challenge: v.picklist(['auto', 'http-01', 'tls-alpn-01']),
	http_challenges: v.boolean(),
	tls_alpn_challenges: v.boolean(),
	ordering: v.boolean(),
	last_attempt_at: v.nullable(v.string()),
	last_success_at: v.nullable(v.string()),
	last_error_code: v.nullable(v.string()),
	last_error: v.nullable(v.string()),
	last_error_detail: v.nullable(v.string()),
	failures: v.number(),
	rate_limited: v.boolean(),
	next_attempt_at: v.nullable(v.string()),
	renew_at: v.nullable(v.string()),
	/** The directory chose renew_at (RFC 9773) */
	renew_by_directory: v.boolean()
});
export type ACMEState = v.InferOutput<typeof ACMEState>;

/** The certificate that comes into use once desk phones can check it */
export const CertificateWaits = v.object({
	source: Source,
	certificate: Certificate,
	since: v.string(),
	latest_at: v.string(),
	/** How many phones are not ready; phones names at most 50 the person may see */
	phones_total: v.number(),
	phones: v.array(
		v.object({
			id: v.string(),
			model: v.string(),
			extension_number: v.string(),
			extension_name: v.string(),
			reason: v.picklist(['waits', 'one_place', 'never', 'host']),
			last_fetch_at: v.nullable(v.string())
		})
	)
});
export type CertificateWaits = v.InferOutput<typeof CertificateWaits>;

export const CertificateStatus = v.object({
	source: Source,
	active_source: v.nullable(Source),
	active: v.nullable(Certificate),
	public_host: v.nullable(v.string()),
	warning: v.nullable(v.picklist(['waits_for_phones', 'fallback', 'self_signed', 'expiring', 'untrusted'])),
	warning_text: v.nullable(v.string()),
	warn_days: v.number(),
	waits: v.nullable(CertificateWaits),
	sources: v.array(SourceState),
	cert_file: v.nullable(v.string()),
	key_file: v.nullable(v.string()),
	acme: ACMEState,
	https: v.object({ enabled: v.boolean(), port: v.number(), http_port: v.number() }),
	sip_tls: v.object({
		enabled: v.boolean(),
		port: v.number(),
		asterisk: v.boolean(),
		asterisk_file: v.nullable(v.string()),
		error: v.nullable(v.string())
	})
});
export type CertificateStatus = v.InferOutput<typeof CertificateStatus>;

/** The settings PATCH takes; a field left out keeps its value, an empty text removes it */
export interface CertificateSettingsChange {
	public_host?: string;
	acme_email?: string;
	acme_directory?: string;
	acme_challenge?: 'auto' | 'http-01' | 'tls-alpn-01';
	cert_file?: string;
	key_file?: string;
	warn_days?: number;
	sip_tls?: boolean;
}

const Status = wrapped(CertificateStatus);

export function getCertificates(signal?: AbortSignal): Promise<CertificateStatus> {
	return api(Status, '/api/certificates', { signal });
}

export function saveCertificateSettings(body: CertificateSettingsChange): Promise<CertificateStatus> {
	return api(Status, '/api/certificates/settings', { method: 'PATCH', body });
}

export function setCertificateSource(source: CertSource): Promise<CertificateStatus> {
	return api(Status, '/api/certificates/source', { method: 'POST', body: { source } });
}

export function uploadCertificate(body: {
	certificate_pem: string;
	private_key_pem?: string;
	use?: boolean;
}): Promise<CertificateStatus> {
	return api(Status, '/api/certificates/upload', { method: 'POST', body });
}

export function newSelfSigned(): Promise<CertificateStatus> {
	return api(Status, '/api/certificates/self-signed', { method: 'POST' });
}

/** Uses the certificate that waits although desk phones are not ready for it */
export function useWaitingCertificate(): Promise<CertificateStatus> {
	return api(Status, '/api/certificates/use-now', { method: 'POST' });
}

/** Starts an order in the background (202); the status says when it is done */
export function orderCertificate(force: boolean): Promise<CertificateStatus> {
	return api(Status, '/api/certificates/acme/order', { method: 'POST', body: { force } });
}
