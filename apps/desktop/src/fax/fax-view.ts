/** What the fax service knows of a phone system and of the printer (fax-service.ts). */

export type SystemFaxState = 'loading' | 'ready' | 'signed-out' | 'no-box' | 'offline';

export interface FaxSystemView {
	id: string;
	name: string;
	state: SystemFaxState;
	boxes: { id: string; name: string; fax_number: string }[];
	maxPages: number;
	maxBytes: number;
}

/** The printer's state, for the settings: one sentence and, where it helps, one action. */
export type FaxPrinterStatus =
	| { state: 'ready'; name: string; background?: boolean }
	| { state: 'stuck'; name: string }
	| { state: 'kept'; name: string }
	| { state: 'elsewhere'; host: string }
	| { state: 'missing' | 'needs-admin' | 'no-spooler' | 'profile-mismatch' | 'signed-out' | 'off' | 'policy-off' | 'busy' | 'storage-error' | 'background-elevated' | 'port-taken' }
	| { state: 'failed'; message: string };

export function faxSetupFailure(message: string): FaxPrinterStatus {
	if (message === 'registration_not_saved') return { state: 'storage-error' };
	return message === 'profile_mismatch' ? { state: 'profile-mismatch' } : { state: 'failed', message };
}
