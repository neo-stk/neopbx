/**
 * Settings › Certificates without the DOM (unit tested): the page's
 * values from the server's answer, the requests for what changed, the
 * words and tone of the certificate's state, the line about the ACME
 * order, and the checks the page makes before it sends anything (the
 * server checks again).
 */

import type {
	ACMEState,
	CertificateSettingsChange,
	CertificateStatus,
	CertificateWaits,
	CertSource
} from '#lib/api/certificates.ts';

export interface CertValues {
	[field: string]: unknown;
	source: CertSource;
	public_host: string;
	acme_email: string;
	/** letsencrypt, letsencrypt-staging or custom (then acme_url) */
	acme_directory: 'letsencrypt' | 'letsencrypt-staging' | 'custom';
	acme_url: string;
	acme_challenge: 'auto' | 'http-01' | 'tls-alpn-01';
	cert_file: string;
	key_file: string;
	warn_days: number;
	sip_tls: boolean;
}

/** The label of each source (literal keys, so the language check finds them) */
export const SOURCE_LABEL: Readonly<Record<CertSource, string>> = {
	acme: 'certs.source_acme',
	uploaded: 'certs.source_uploaded',
	files: 'certs.source_files',
	self_signed: 'certs.source_self_signed'
};

/** One sentence under each source's choice */
export const SOURCE_HELP: Readonly<Record<CertSource, string>> = {
	acme: 'certs.source_acme_help',
	uploaded: 'certs.source_uploaded_help',
	files: 'certs.source_files_help',
	self_signed: 'certs.source_self_signed_help'
};

/** The page's values from the server's answer; defaults while there is none */
export function toValues(s: CertificateStatus | null): CertValues {
	const name = s?.acme.directory_name ?? 'letsencrypt';
	return {
		source: s?.source ?? 'self_signed',
		public_host: s?.public_host ?? '',
		acme_email: s?.acme.email ?? '',
		acme_directory: name,
		acme_url: name === 'custom' ? (s?.acme.directory ?? '') : '',
		acme_challenge: s?.acme.challenge ?? 'auto',
		cert_file: s?.cert_file ?? '',
		key_file: s?.key_file ?? '',
		warn_days: s?.warn_days ?? 21,
		sip_tls: s?.sip_tls.enabled ?? true
	};
}

export interface CertChange {
	/** The settings PATCH, or null when no setting changed */
	settings: CertificateSettingsChange | null;
	/** The source to switch to after the settings, or null */
	source: CertSource | null;
}

/**
 * What to send for the changed fields: the settings first (a new host
 * name or files are what the new source is checked with), then the
 * source.
 */
export function toChange(v: CertValues, changed: readonly string[]): CertChange {
	const has = (f: string) => changed.includes(f);
	const out: CertificateSettingsChange = {};
	if (has('public_host')) out.public_host = v.public_host.trim();
	if (has('acme_email')) out.acme_email = v.acme_email.trim();
	if (has('acme_directory') || has('acme_url'))
		out.acme_directory = v.acme_directory === 'custom' ? v.acme_url.trim() : v.acme_directory;
	if (has('acme_challenge')) out.acme_challenge = v.acme_challenge;
	if (has('cert_file')) out.cert_file = v.cert_file.trim();
	if (has('key_file')) out.key_file = v.key_file.trim();
	if (has('warn_days')) out.warn_days = Math.round(v.warn_days);
	if (has('sip_tls')) out.sip_tls = v.sip_tls;
	return {
		settings: Object.keys(out).length > 0 ? out : null,
		source: has('source') ? v.source : null
	};
}

/** The state of the certificate in use: a tone for Status and a label key */
export function certificateState(s: CertificateStatus): { tone: string; label: string } {
	const a = s.active;
	if (!a) return { tone: 'danger', label: 'certs.state_none' };
	if (a.days_left <= 0) return { tone: 'danger', label: 'certs.state_expired' };
	switch (s.warning) {
		case 'waits_for_phones':
			return { tone: 'warning', label: 'certs.state_waits' };
		case 'fallback':
			return { tone: 'warning', label: 'certs.state_fallback' };
		case 'self_signed':
			return { tone: 'warning', label: 'certs.state_self_signed' };
		case 'expiring':
			return { tone: 'warning', label: 'certs.state_expiring' };
		case 'untrusted':
			return { tone: 'warning', label: 'certs.state_untrusted' };
	}
	return { tone: 'good', label: 'certs.state_trusted' };
}

/**
 * The line about ACME orders: a key and its values. Times stay as the
 * server's strings; the page formats them.
 */
export function acmeLine(a: ACMEState): { key: string; at?: string | null; reason?: string | null } {
	if (a.ordering) return { key: 'certs.acme_ordering' };
	if (a.rate_limited) return { key: 'certs.acme_rate_limited', at: a.next_attempt_at };
	if (a.last_error_code) return { key: 'certs.acme_failed', at: a.next_attempt_at, reason: a.last_error };
	if (a.renew_at) return { key: 'certs.acme_renews', at: a.renew_at };
	return { key: 'certs.acme_none' };
}

/** Whether the page asks the server for the state again: while an order runs */
export function keepPolling(s: CertificateStatus | null): boolean {
	return !!s?.acme.ordering;
}

/** Why a phone is not ready for the certificate that waits (literal keys, so the language check finds them) */
export const WAIT_REASON: Readonly<Record<CertificateWaits['phones'][number]['reason'], string>> = {
	waits: 'certs.waits_reason_waits',
	one_place: 'certs.waits_reason_one_place',
	never: 'certs.waits_reason_never',
	host: 'certs.waits_reason_host'
};

/** A host name or an IP address, as the server takes it; '' when it fits, else a key */
export function checkHost(value: string): string {
	const h = value.trim().toLowerCase().replace(/\.$/, '');
	if (h === '') return '';
	if (/^[0-9.]+$/.test(h) || h.includes(':')) return /^[0-9a-f.:]+$/.test(h) ? '' : 'certs.host_invalid';
	if (h.length > 253) return 'certs.host_invalid';
	for (const label of h.split('.')) {
		if (!/^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(label)) return 'certs.host_invalid';
	}
	return '';
}

/** An absolute path or nothing; '' when it fits, else a key */
export function checkPath(value: string): string {
	const p = value.trim();
	return p === '' || p.startsWith('/') ? '' : 'certs.path_invalid';
}

/** An https:// address for a custom directory; '' when it fits, else a key */
export function checkDirectory(v: CertValues): string {
	if (v.acme_directory !== 'custom') return '';
	try {
		const u = new URL(v.acme_url.trim());
		return u.protocol === 'https:' && !u.username ? '' : 'certs.directory_invalid';
	} catch {
		return 'certs.directory_invalid';
	}
}

/** Whether the server can answer an ACME challenge, and if not, the key that says why */
export function acmeBlocker(s: CertificateStatus, v: CertValues): string {
	if (v.public_host.trim() === '') return 'certs.acme_needs_host';
	if (!s.acme.http_challenges && !s.acme.tls_alpn_challenges) return 'certs.acme_needs_https';
	return '';
}

/** The state of one source for its line under the choice */
export function sourceState(s: CertificateStatus, src: CertSource) {
	return s.sources.find((x) => x.source === src) ?? null;
}
