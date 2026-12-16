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
	| { state: 'ready'; name: string; background?: boolean; move?: boolean }
	| { state: 'stuck'; name: string }
	| { state: 'kept'; name: string }
	| { state: 'set-up-again'; name: string }
	| { state: 'elsewhere'; host: string }
	| { state: 'missing' | 'needs-admin' | 'no-spooler' | 'profile-mismatch' | 'signed-out' | 'off' | 'policy-off' | 'busy' | 'storage-error' | 'background-elevated' | 'port-taken' }
	| { state: 'failed'; message: string };

/**
 * The sentence key Settings shows for the printer's state, with its values. A failed step is said in the
 * person's words: the step's own text stays in the log (P146b (3)).
 */
export function faxStateText(st: FaxPrinterStatus): [key: string, values?: Record<string, string>] | null {
	switch (st.state) {
		case 'ready':
			return [st.move ? 'desktop.fax_state_move' : st.background ? 'desktop.fax_state_background_ready' : 'desktop.fax_state_ready', { name: st.name }];
		case 'set-up-again':
			return ['desktop.fax_state_set_up_again'];
		case 'stuck':
			return ['desktop.fax_state_stuck', { name: st.name }];
		case 'kept':
			return ['desktop.fax_state_kept', { name: st.name }];
		case 'elsewhere':
			return ['desktop.fax_state_elsewhere', { host: st.host }];
		case 'failed':
			return [st.message === 'name_taken' ? 'desktop.fax_state_name_taken' : 'desktop.fax_state_failed'];
		case 'off':
			return null;
		default:
			return [FAX_STATE_KEY[st.state]];
	}
}

const FAX_STATE_KEY = {
	'background-elevated': 'desktop.fax_state_background_elevated',
	missing: 'desktop.fax_state_missing',
	'needs-admin': 'desktop.fax_state_needs_admin',
	'port-taken': 'desktop.fax_state_port_taken',
	'no-spooler': 'desktop.fax_state_no_spooler',
	'profile-mismatch': 'desktop.fax_state_profile_mismatch',
	'signed-out': 'desktop.fax_state_signed_out',
	'policy-off': 'desktop.fax_state_policy_off',
	'storage-error': 'desktop.fax_state_storage_error',
	busy: 'desktop.fax_state_busy'
} as const;

/** The one action Settings offers for the printer's state, if any: set it up, or remove it. */
export function faxSetupAction(st: FaxPrinterStatus): 'setup' | 'remove' | null {
	if (st.state === 'stuck') return 'remove';
	if (st.state === 'missing' || st.state === 'needs-admin' || st.state === 'port-taken' || st.state === 'set-up-again' || st.state === 'failed' || st.state === 'storage-error') return 'setup';
	// P140b: the printer works and waits for the administrator's move
	if (st.state === 'ready' && st.move) return 'setup';
	return null;
}

export function faxSetupFailure(message: string): FaxPrinterStatus {
	if (message === 'registration_not_saved') return { state: 'storage-error' };
	return message === 'profile_mismatch' ? { state: 'profile-mismatch' } : { state: 'failed', message };
}
