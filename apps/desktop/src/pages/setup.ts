/**
 * The app's first start, add-system flow and settings page
 * (?mode=first|add|settings, &address= prefills and connects at once).
 */

import type { HotkeyAction, HotkeyError } from '../hotkey.ts';
import { faxSetupAction, type FaxPrinterStatus } from '../fax/fax-view.ts';
import { appApi, setUpTexts, type AppSettings, type CheckResult } from './app-api.ts';

const $ = <E extends HTMLElement>(id: string) => document.getElementById(id) as E;
const params = new URLSearchParams(location.search);

function say(id: string, text: string, tone: 'ok' | 'error' | '' = ''): void {
	const el = $(id);
	el.textContent = text;
	el.className = `status ${tone}`.trim();
}

const ERROR_KEY: Record<Exclude<CheckResult, { ok: true }>['error'], string> = {
	address: 'apps.err_address',
	unreachable: 'apps.err_unreachable',
	not_neopbx: 'apps.err_not_neopbx'
};

async function main(): Promise<void> {
	const tr = await setUpTexts();
	const mode = params.get('mode') ?? 'first';
	let returnToSettings = false;

	const showConnectForm = (adding: boolean) => {
		returnToSettings = adding;
		$('first').hidden = false;
		$('settings').hidden = true;
		$('connect-heading').textContent = tr(adding ? 'desktop.settings_add_title' : 'desktop.setup_title');
		$('connect-intro').textContent = tr(adding ? 'desktop.settings_add_intro' : 'desktop.setup_intro');
		$('connect').textContent = tr(adding ? 'desktop.settings_add_button' : 'desktop.setup_connect');
		$('cancel-add').hidden = !adding;
		$<HTMLInputElement>('address').value = '';
		$<HTMLInputElement>('system-name').value = '';
		say('address-status', '');
		document.title = tr(adding ? 'desktop.settings_add_title' : 'desktop.setup_title');
		$('address').focus();
	};

	const renderConflicts = (conflicts: Partial<Record<HotkeyAction, HotkeyError>>) => {
		const el = $('hotkey-conflicts');
		const entries = Object.entries(conflicts) as Array<[HotkeyAction, HotkeyError]>;
		if (!entries.length) {
			el.hidden = true;
			el.textContent = '';
			return;
		}
		const actionLabel: Record<HotkeyAction, string> = {
			dial: tr('desktop.settings_hotkey_label'),
			answer: tr('desktop.settings_hotkey_answer_label'),
			hangup: tr('desktop.settings_hotkey_hangup_label')
		};
		const reasonLabel: Record<HotkeyError, string> = {
			invalid: tr('desktop.settings_hotkey_invalid'),
			duplicate: tr('desktop.settings_hotkey_duplicate'),
			taken: tr('desktop.settings_hotkey_taken')
		};
		el.textContent = entries
			.map(([action, reason]) =>
				tr('desktop.settings_hotkey_conflict', { action: actionLabel[action], reason: reasonLabel[reason] })
			)
			.join(' ');
		el.hidden = false;
	};

	const renderSystems = (s: AppSettings) => {
		const list = $('systems-list');
		list.textContent = '';
		if (!s.systems.length) {
			const empty = document.createElement('p');
			empty.className = 'facts';
			empty.textContent = tr('desktop.settings_systems_empty');
			list.append(empty);
		}
		s.systems.forEach((sys, index) => {
			const row = document.createElement('div');
			row.className = 'list-row';
			row.dataset.systemId = sys.id;

			const copy = document.createElement('div');
			copy.className = 'list-row-copy';
			const strong = document.createElement('strong');
			strong.textContent = sys.name;
			const detail = document.createElement('span');
			detail.textContent = sys.active
				? `${sys.origin}, ${tr('desktop.settings_systems_active')}`
				: sys.origin;
			copy.append(strong, detail);

			const actions = document.createElement('div');
			actions.className = 'system-actions';

			if (!sys.active) {
				const sw = document.createElement('button');
				sw.type = 'button';
				sw.className = 'small';
				sw.textContent = tr('desktop.settings_systems_switch');
				sw.onclick = async () => {
					await appApi.switchSystem(sys.id);
					await loadSettings();
				};
				actions.append(sw);
			}

			const rename = document.createElement('button');
			rename.type = 'button';
			rename.className = 'small';
			rename.textContent = tr('desktop.settings_systems_rename');
			rename.onclick = () => {
				if (copy.querySelector('.rename-inline')) return;
				const form = document.createElement('form');
				form.className = 'rename-inline';
				const input = document.createElement('input');
				input.type = 'text';
				input.maxLength = 60;
				input.value = sys.name;
				input.setAttribute('aria-label', tr('desktop.settings_system_name_label'));
				const saveBtn = document.createElement('button');
				saveBtn.type = 'submit';
				saveBtn.className = 'small primary';
				saveBtn.textContent = tr('desktop.settings_save');
				form.onsubmit = async (ev) => {
					ev.preventDefault();
					const res = await appApi.renameSystem(sys.id, input.value);
					if (!res.ok) {
						say('settings-status', tr('desktop.settings_system_name_invalid'), 'error');
						return;
					}
					say('settings-status', tr('desktop.settings_saved'), 'ok');
					await loadSettings();
				};
				form.append(input, saveBtn);
				copy.append(form);
				input.focus();
				input.select();
			};
			actions.append(rename);

			if (index > 0) {
				const up = document.createElement('button');
				up.type = 'button';
				up.className = 'small';
				up.textContent = tr('desktop.settings_systems_move_up');
				up.onclick = async () => {
					await appApi.moveSystem(sys.id, -1);
					await loadSettings();
				};
				actions.append(up);
			}

			if (index < s.systems.length - 1) {
				const down = document.createElement('button');
				down.type = 'button';
				down.className = 'small';
				down.textContent = tr('desktop.settings_systems_move_down');
				down.onclick = async () => {
					await appApi.moveSystem(sys.id, 1);
					await loadSettings();
				};
				actions.append(down);
			}

			const remove = document.createElement('button');
			remove.type = 'button';
			remove.className = 'small';
			remove.textContent = tr('desktop.settings_systems_remove');
			remove.onclick = async () => {
				await appApi.removeSystem(sys.id);
				await loadSettings();
			};
			actions.append(remove);

			row.append(copy, actions);
			list.append(row);
		});

		const defaultRow = $('default-link-row');
		const select = $<HTMLSelectElement>('default-link-system');
		defaultRow.hidden = s.systems.length < 2;
		select.textContent = '';
		const askOpt = document.createElement('option');
		askOpt.value = '';
		askOpt.textContent = tr('desktop.settings_default_link_ask');
		select.append(askOpt);
		for (const sys of s.systems) {
			const opt = document.createElement('option');
			opt.value = sys.id;
			opt.textContent = sys.name;
			select.append(opt);
		}
		select.value = s.defaultLinkSystemId;
	};

	/** The fax printer's state in one sentence, and the one action that fixes it */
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
	const renderFax = (st: FaxPrinterStatus) => {
		const box = $<HTMLInputElement>('fax-printer');
		box.disabled = st.state === 'policy-off';
		if (st.state === 'policy-off') box.checked = false;
		const text =
			st.state === 'ready'
				? tr(st.move ? 'desktop.fax_state_move' : st.background ? 'desktop.fax_state_background_ready' : 'desktop.fax_state_ready', { name: st.name })
				: st.state === 'set-up-again'
					? tr('desktop.fax_state_move', { name: st.name })
				: st.state === 'stuck'
					? tr('desktop.fax_state_stuck', { name: st.name })
					: st.state === 'kept'
						? tr('desktop.fax_state_kept', { name: st.name })
						: st.state === 'elsewhere'
							? tr('desktop.fax_state_elsewhere', { host: st.host })
						: st.state === 'failed'
							? tr('desktop.fax_state_failed', { reason: st.message || '-' })
							: st.state === 'off'
								? ''
								: tr(FAX_STATE_KEY[st.state]);
		$('fax-state').textContent = text;
		const action = faxSetupAction(st);
		$('fax-setup').hidden = action === null;
		$('fax-setup').textContent = action === 'remove' ? tr('desktop.fax_remove') : tr('desktop.fax_setup');
	};

	const loadSettings = async () => {
		const s = await appApi.settings();
		$('first').hidden = true;
		$('settings').hidden = false;
		document.title = tr('desktop.settings_title');
		renderSystems(s);
		$('version').textContent = tr('desktop.settings_version', { version: s.version });
		$('hotkey-form').setAttribute('aria-label', tr('desktop.settings_hotkey'));
		$('hotkey-hint').textContent = tr(
			s.selection ? 'desktop.settings_hotkey_hint_select' : 'desktop.settings_hotkey_hint_copy'
		);
		$<HTMLInputElement>('launch').checked = s.launchAtLogin;
		$<HTMLInputElement>('protocols').checked = s.protocols;
		$<HTMLInputElement>('confirm-links').checked = s.confirmLinks;
		$<HTMLInputElement>('hotkey-dial').value = s.hotkeys.dial;
		$<HTMLInputElement>('hotkey-answer').value = s.hotkeys.answer;
		$<HTMLInputElement>('hotkey-hangup').value = s.hotkeys.hangup;
		renderConflicts(s.hotkeyConflicts);
		$<HTMLInputElement>('call-page').value = s.callPage;
		$<HTMLSelectElement>('call-page-trigger').value = s.callPageTrigger;
		$<HTMLInputElement>('fax-printer').checked = s.faxPrinter;
		$('fax-background-row').hidden = s.faxBackground === undefined;
		$<HTMLInputElement>('fax-background').checked = !!s.faxBackground;
		$<HTMLInputElement>('fax-background').disabled = !s.faxPrinter;
		renderFax(s.faxPrinterStatus);
	};

	const connect = async (address: string, name: string) => {
		const input = $<HTMLInputElement>('address');
		const button = $<HTMLButtonElement>('connect');
		input.removeAttribute('aria-invalid');
		say('address-status', tr('desktop.setup_checking'));
		button.disabled = true;
		try {
			const r = await appApi.check(address);
			if (!r.ok) {
				input.setAttribute('aria-invalid', 'true');
				say('address-status', tr(ERROR_KEY[r.error]), 'error');
				input.focus();
				return;
			}
			say('address-status', tr('desktop.setup_connecting', { server: new URL(r.origin).host }), 'ok');
			const joined = await appApi.connect(r.origin, name);
			if (!joined.ok) {
				const errKey =
					joined.error === 'duplicate'
						? 'desktop.settings_system_duplicate'
						: joined.error === 'invalid_name'
							? 'desktop.settings_system_name_invalid'
							: 'apps.err_address';
				say('address-status', tr(errKey), 'error');
				return;
			}
			if (returnToSettings) await loadSettings();
		} finally {
			button.disabled = false;
		}
	};

	$<HTMLFormElement>('server-form').onsubmit = (e) => {
		e.preventDefault();
		void connect($<HTMLInputElement>('address').value, $<HTMLInputElement>('system-name').value);
	};

	$('cancel-add').onclick = () => void loadSettings();
	$('add-system').onclick = () => showConnectForm(true);

	const saved = async (v: Parameters<typeof appApi.saveSettings>[0], immediate = false) => {
		const r = await appApi.saveSettings(v);
		if (r.hotkeyConflicts) renderConflicts(r.hotkeyConflicts);
		if (r.ok) {
			say('settings-status', tr(immediate ? 'desktop.settings_applies' : 'desktop.settings_saved'), 'ok');
		} else if (r.error === 'call_page_invalid') {
			say('settings-status', tr('desktop.settings_call_page_invalid'), 'error');
		} else if (r.error === 'hotkey_duplicate') {
			say('settings-status', tr('desktop.settings_hotkey_duplicate'), 'error');
		} else if (r.error === 'hotkey_taken') {
			say('settings-status', tr('desktop.settings_hotkey_taken'), 'error');
		} else {
			say('settings-status', tr('desktop.settings_hotkey_invalid'), 'error');
		}
		return r;
	};

	$<HTMLInputElement>('launch').onchange = (e) =>
		void saved({ launchAtLogin: (e.target as HTMLInputElement).checked }, true);
	$<HTMLInputElement>('protocols').onchange = (e) =>
		void saved({ protocols: (e.target as HTMLInputElement).checked }, true);
	$<HTMLInputElement>('confirm-links').onchange = (e) =>
		void saved({ confirmLinks: (e.target as HTMLInputElement).checked }, true);
	$<HTMLInputElement>('fax-printer').onchange = async (e) => {
		const on = (e.target as HTMLInputElement).checked;
		$<HTMLInputElement>('fax-background').disabled = !on;
		const r = await saved({ faxPrinter: on }, true);
		if (r.faxPrinterStatus) renderFax(r.faxPrinterStatus);
	};
	$<HTMLInputElement>('fax-background').onchange = async (e) => {
		const r = await saved({ faxBackground: (e.target as HTMLInputElement).checked }, true);
		if (r.faxPrinterStatus) renderFax(r.faxPrinterStatus);
	};
	$<HTMLButtonElement>('fax-setup').onclick = async (e) => {
		const b = e.target as HTMLButtonElement;
		b.disabled = true;
		renderFax({ state: 'busy' });
		try {
			renderFax(await appApi.faxPrinterSetup());
		} finally {
			b.disabled = false;
		}
	};
	$<HTMLSelectElement>('default-link-system').onchange = (e) =>
		void saved({ defaultLinkSystemId: (e.target as HTMLSelectElement).value }, true);

	$<HTMLFormElement>('hotkey-form').onsubmit = async (e) => {
		e.preventDefault();
		const r = await saved({
			hotkeys: {
				dial: $<HTMLInputElement>('hotkey-dial').value,
				answer: $<HTMLInputElement>('hotkey-answer').value,
				hangup: $<HTMLInputElement>('hotkey-hangup').value
			}
		});
		if (r.hotkeys) {
			$<HTMLInputElement>('hotkey-dial').value = r.hotkeys.dial;
			$<HTMLInputElement>('hotkey-answer').value = r.hotkeys.answer;
			$<HTMLInputElement>('hotkey-hangup').value = r.hotkeys.hangup;
		}
	};

	$<HTMLFormElement>('call-page-form').onsubmit = async (e) => {
		e.preventDefault();
		const trigger = $<HTMLSelectElement>('call-page-trigger').value as 'ringing' | 'answered';
		const r = await saved({
			callPage: $<HTMLInputElement>('call-page').value,
			callPageTrigger: trigger
		});
		if (r.ok && r.callPage !== undefined) $<HTMLInputElement>('call-page').value = r.callPage;
	};

	$('save-diagnostics').onclick = async () => {
		const res = await appApi.saveDiagnostics();
		if (res.ok) say('settings-status', tr('desktop.settings_diagnostics_saved'), 'ok');
	};

	if (mode === 'settings') {
		await loadSettings();
		return;
	}
	if (mode === 'add') {
		showConnectForm(true);
		return;
	}

	showConnectForm(false);
	const preset = params.get('address');
	if (preset) {
		$<HTMLInputElement>('address').value = preset;
		void connect(preset, '');
	}
}

void main();
