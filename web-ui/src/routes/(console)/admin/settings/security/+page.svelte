<!--
  Settings > Sign-in and security (/admin/settings/security): one tidy page
  combining Sign-in methods (server.config), Single sign-on & Directory
  (integration.view / integration.edit), Active sessions (account.sessions),
  Password rules (server.config), Attack protection (server.config) and Call
  limits (server.config). Every block checks the exact same permission and
  panel access as before, with one unified ChangesBar for editable settings.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { getAccountSettings, saveAccountSettings, type AccountSettings } from '#lib/api/accountSettings.ts';
	import { ApiError } from '#lib/api/client.ts';
	import { getLdapSettings, saveLdapSettings, testLdap, type LdapSettings } from '#lib/api/identity.ts';
	import {
		getCallLimits,
		getPasswordPolicy,
		getSecuritySettings,
		listCountries,
		listWeakPasswords,
		saveCallLimits,
		savePasswordPolicy,
		saveSecuritySettings,
		type CallLimitsAnswer,
		type Country,
		type PasswordPolicy,
		type SecuritySettings,
		type WeakPassword
	} from '#lib/api/security.ts';
	import { formatDateTime, formatNumber, formatWords, regionName } from '#lib/i18n/format.ts';
	import { t, tf, tn } from '#lib/i18n/i18n.svelte.ts';
	import GroupMapEditor from '#lib/identity/GroupMapEditor.svelte';
	import { choices } from '#lib/identity/choices.svelte.ts';
	import {
		defaultPort,
		directoryBody,
		directoryProblems,
		networkProblem,
		type DirectoryValues
	} from '#lib/identity/identity.ts';
	import { link } from '#lib/nav.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import CountryPicker from '#lib/security/CountryPicker.svelte';
	import DepartmentLimitsSheet from '#lib/security/DepartmentLimitsSheet.svelte';
	import {
		REASON_KEY,
		hasOwnLimits,
		requestLimitLow,
		toCallLimits,
		toProtectionChange,
		type LimitValues,
		type ProtectionValues
	} from '#lib/security/security.ts';
	import RailToggle from '#lib/settings/RailToggle.svelte';
	import { toSettings as toSignInSettings, type SignInValues } from '#lib/settings/tabs/signin.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { canPanel, canWritePanel, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import Time from '#lib/ui/Time.svelte';
	import ChangesBar from '#lib/ui/settings/ChangesBar.svelte';
	import ListEditor from '#lib/ui/settings/ListEditor.svelte';
	import SettingRow from '#lib/ui/settings/SettingRow.svelte';
	import SettingsBody from '#lib/ui/settings/SettingsBody.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import { PartlySaved, SettingsDraft, saveAndConfirm } from '#lib/ui/settings/draft.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import '#lib/settings/settings-pane.css';
	import ActiveSessionsGroup from './ActiveSessionsGroup.svelte';
	import AttackProtectionBlock from './AttackProtectionBlock.svelte';
	import DirectorySync from './DirectorySync.svelte';
	import SsoProvidersGroup from './SsoProvidersGroup.svelte';
	import {
		buildSecurityDraftValues,
		changedFieldsWithPrefix,
		extractPrefixed,
		type SecurityDraftValues
	} from './security-draft.ts';

	const hasConfig = $derived(canPanel('server.config', 'settings'));
	const canWriteConfig = $derived(canWritePanel('server.config', 'settings'));
	const hasIdentity = $derived(canPanel('integration.view', 'integrations'));
	const canWriteIdentity = $derived(canWritePanel('integration.edit', 'integrations'));
	const hasSessions = $derived(canPanel('account.sessions', 'users'));
	const allowed = $derived(hasConfig || hasIdentity);

	const mins = (v: unknown) => tn('settings.minutes_one', 'settings.minutes_other', Number(v));
	const hrs = (v: unknown) => tn('settings.hours_one', 'settings.hours_other', Number(v));
	const days = (v: unknown) => tn('settings.days_one', 'settings.days_other', Number(v));
	const hidden = () => t('identity.secret_hidden');

	const draft = new SettingsDraft<SecurityDraftValues>(
		buildSecurityDraftValues({ account: null, ldap: null, password: null, protection: null, limits: null }),
		{
			acct_idle_minutes: { label: t('settings.idle'), format: mins },
			acct_max_age_hours: { label: t('settings.max_age'), format: hrs },
			acct_remember_days: { label: t('settings.remember'), format: days },
			acct_sessions_per_account: { label: t('settings.per_account') },
			acct_login_max_failures: { label: t('settings.max_failures') },
			acct_lockout_minutes: { label: t('settings.lockout'), format: mins },
			acct_address_max_failures: { label: t('settings.address_failures') },
			acct_require_second_factor: { label: t('settings.require_factor') },
			acct_passkey_sign_in: { label: t('settings.passkey_sign_in') },
			acct_pictures_from_sign_in: { label: t('settings.pictures_from_sign_in') },
			acct_console_allow_from: { label: t('settings.allow_from') },
			ldap_enabled: { label: t('identity.ldap_enabled') },
			ldap_host: { label: t('identity.host') },
			ldap_port: { label: t('identity.port') },
			ldap_security: { label: t('identity.security') },
			ldap_skip_verify: { label: t('identity.skip_verify') },
			ldap_ca_certificate: {
				label: t('identity.ca_certificate'),
				format: (v) => (v ? t('identity.ca_set') : t('identity.ca_none'))
			},
			ldap_bind_dn: { label: t('identity.bind_dn') },
			ldap_bind_password: { label: t('identity.bind_password'), format: hidden },
			ldap_base_dn: { label: t('identity.base_dn') },
			ldap_user_filter: { label: t('identity.user_filter') },
			ldap_direct_bind_dn: { label: t('identity.direct_bind_dn') },
			ldap_attr_username: { label: t('identity.attr_username') },
			ldap_attr_email: { label: t('identity.attr_email') },
			ldap_attr_name: { label: t('identity.attr_name') },
			ldap_group_base_dn: { label: t('identity.group_base_dn') },
			ldap_group_filter: { label: t('identity.group_filter') },
			ldap_attr_group_name: { label: t('identity.attr_group_name') },
			ldap_attr_entry_id: { label: t('identity.attr_entry_id') },
			ldap_hold_back_percent: { label: t('identity.hold_back') },
			ldap_unchecked_alert_hours: { label: t('identity.unchecked_alert') },
			ldap_timeout_seconds: { label: t('identity.timeout') },
			ldap_allowed_networks: { label: t('identity.allowed_networks') },
			ldap_auto_create: { label: t('identity.auto_create') },
			ldap_sync_hours: { label: t('identity.sync_hours') },
			ldap_sync_create: { label: t('identity.sync_create') },
			ldap_default_department_id: {
				label: t('identity.default_department'),
				format: (v) => choices.departmentOptions.find((d) => d.value === v)?.label ?? String(v)
			},
			ldap_default_role: {
				label: t('identity.default_role'),
				format: (v) => choices.roles.find((r) => r.value === v)?.label ?? String(v)
			},
			ldap_group_map: {
				label: t('identity.group_map'),
				format: (v) => tn('identity.rules_one', 'identity.rules_other', (v as unknown[]).length)
			},
			pwd_min_length: { label: t('security.min_length') },
			pwd_require_mixed_case: { label: t('security.require_mixed_case') },
			pwd_require_digit: { label: t('security.require_digit') },
			pwd_require_symbol: { label: t('security.require_symbol') },
			pwd_refuse_common: { label: t('security.refuse_common') },
			pwd_refuse_username: { label: t('security.refuse_username') },
			prot_sip_password_failures: { label: t('security.sip_password_failures') },
			prot_sip_unknown_users: { label: t('security.sip_unknown_users') },
			prot_sip_bad_requests: { label: t('security.sip_bad_requests') },
			prot_sip_window_minutes: { label: t('security.window'), format: mins },
			prot_sip_block_minutes: { label: t('security.block_time'), format: mins },
			prot_sip_address_requests_per_second: { label: t('security.sip_address_requests') },
			prot_sip_phone_requests_per_second: { label: t('security.sip_phone_requests') },
			prot_web_failures: { label: t('security.web_failures') },
			prot_web_window_minutes: { label: t('security.window'), format: mins },
			prot_web_block_minutes: { label: t('security.block_time'), format: mins },
			prot_trust_known_addresses: { label: t('security.trust_known') },
			prot_notify_mail: { label: t('security.notify_mail') },
			prot_notify_interval_minutes: { label: t('security.notify_interval'), format: mins },
			prot_notify_to: { label: t('security.notify_to') },
			lim_allowed_countries: { label: t('security.allowed_countries') },
			lim_max_outbound_calls: { label: t('security.max_outbound_calls') },
			lim_max_call_minutes: { label: t('security.max_call_minutes'), format: mins },
			lim_max_internal_call_minutes: { label: t('security.max_internal_call_minutes'), format: mins },
			lim_daily_national_minutes: { label: t('security.daily_national'), format: mins },
			lim_daily_mobile_minutes: { label: t('security.daily_mobile'), format: mins },
			lim_daily_international_minutes: { label: t('security.daily_international'), format: mins }
		}
	);
	$effect(() => draft.track());

	let account = $state.raw<AccountSettings | null>(null);
	let ldap = $state.raw<LdapSettings | null>(null);
	let password = $state.raw<PasswordPolicy | null>(null);
	let protection = $state.raw<SecuritySettings | null>(null);
	let limits = $state.raw<CallLimitsAnswer | null>(null);
	let countries = $state.raw<Country[]>([]);
	let weak = $state.raw<WeakPassword[]>([]);
	let weakLoading = $state(false);
	let weakError = $state<string | null>(null);
	let loaded = $state(false);
	let error = $state<string | null>(null);

	function syncDraft() {
		draft.load(
			buildSecurityDraftValues({
				account,
				ldap,
				password,
				protection,
				limits: limits?.server ?? null
			})
		);
	}

	async function loadWeak() {
		if (!hasConfig) return;
		weakLoading = true;
		try {
			weak = await listWeakPasswords();
			weakError = null;
		} catch (err) {
			weakError = err instanceof ApiError && err.status === 403 ? err.message : t('security.weak_failed');
		} finally {
			weakLoading = false;
		}
	}

	async function load() {
		error = null;
		try {
			const tasks: Promise<unknown>[] = [];
			if (hasConfig) {
				tasks.push(
					Promise.all([
						getAccountSettings(),
						getPasswordPolicy(),
						getSecuritySettings(),
						getCallLimits(),
						listCountries()
					]).then(([a, p, sec, lim, cs]) => {
						account = a;
						password = p;
						protection = sec;
						limits = lim;
						countries = cs;
					})
				);
			}
			if (hasIdentity) {
				tasks.push(
					Promise.all([getLdapSettings(), choices.load()]).then(([l]) => {
						ldap = l;
					})
				);
			}
			await Promise.all(tasks);
			syncDraft();
			loaded = true;
			if (hasConfig) void loadWeak();
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('settings.load_failed');
		}
	}

	$effect(() => {
		if (!allowed) return;
		untrack(() => void load());
	});

	/* ── LDAP validation & live test connection ── */
	/** Sign-ins go to the directory these name, so only an owner changes them */
	const OWNER_FIELDS: readonly string[] = [
		'host',
		'port',
		'security',
		'skip_verify',
		'ca_certificate',
		'bind_dn',
		'bind_password',
		'base_dn',
		'user_filter',
		'direct_bind_dn',
		'attr_username',
		'attr_entry_id'
	];
	/** How groups are read is an owner's too while a group gives a system role */
	const GROUP_FIELDS: readonly string[] = ['group_base_dn', 'group_filter', 'attr_group_name'];
	const groupsLocked = (field: string) =>
		!session.isOwner && GROUP_FIELDS.includes(field) && !!ldap?.group_map.some((r) => !r.department_id);
	const ldapLocked = (field: string) =>
		!canWriteIdentity || (!session.isOwner && OWNER_FIELDS.includes(field)) || groupsLocked(field);
	const ldapVals = $derived(extractPrefixed<DirectoryValues>('ldap_', draft.values));
	const ldapProblems = $derived(hasIdentity ? directoryProblems(ldapVals) : {});
	const ldapProblem = (field: string) => (ldapProblems[field] ? t(ldapProblems[field]) : '');

	function setLdapSecurity(security: DirectoryValues['security']) {
		const followsDefault = draft.values.ldap_port === defaultPort(draft.values.ldap_security);
		draft.set('ldap_security', security);
		if (followsDefault) draft.set('ldap_port', defaultPort(security));
	}

	let ldapTestUser = $state('');
	let ldapTest = $state<{ message: string; tone: 'neutral' | 'ok' | 'error' }>({
		message: '',
		tone: 'neutral'
	});
	let ldapTesting = $state(false);

	async function runLdapTest() {
		if (ldapTesting) return;
		ldapTesting = true;
		ldapTest = { message: t('identity.testing'), tone: 'neutral' };
		try {
			const changed = changedFieldsWithPrefix(
				draft.changes.map((c) => c.field),
				'ldap_'
			);
			const r = await testLdap({
				...directoryBody(ldapVals, changed, choices.systemRoles),
				username: ldapTestUser.trim()
			});
			if (!ldapTestUser.trim()) ldapTest = { message: t('identity.ldap_test_ok'), tone: 'ok' };
			else if (!r.found)
				ldapTest = {
					message: t('identity.ldap_test_not_found', { name: ldapTestUser.trim() }),
					tone: 'error'
				};
			else
				ldapTest = {
					message: `${t('identity.ldap_test_found', {
						name: r.display_name || r.username,
						groups: r.groups.length ? formatWords(r.groups) : t('identity.no_groups')
					})} ${
						r.entry_id_attribute
							? t('identity.ldap_test_entry_id', { attribute: r.entry_id_attribute })
							: t('identity.ldap_test_no_entry_id')
					}`,
					tone: 'ok'
				};
		} catch (err) {
			ldapTest = { message: failureText(err, t('identity.ldap_test_failed')) ?? '', tone: 'error' };
		} finally {
			ldapTesting = false;
		}
	}

	/** Why a limit of SIP requests is refused, as the server says it */
	function requestLimitError(
		field: 'sip_phone_requests_per_second' | 'sip_address_requests_per_second'
	): string {
		return requestLimitLow(field, Number(draft.values[`prot_${field}`]))
			? t('api_errors.security_request_limit_low')
			: '';
	}

	/* ── Unified Save ── */
	async function save() {
		const allChanged = draft.changes.map((c) => c.field);
		const acctChanged = changedFieldsWithPrefix(allChanged, 'acct_');
		const ldapChanged = changedFieldsWithPrefix(allChanged, 'ldap_');
		const pwdChanged = changedFieldsWithPrefix(allChanged, 'pwd_');
		const protChanged = changedFieldsWithPrefix(allChanged, 'prot_');
		const limChanged = changedFieldsWithPrefix(allChanged, 'lim_');

		if (ldapChanged.length && Object.values(ldapProblems).some(Boolean)) {
			draft.error = t('identity.fix_marked');
			return;
		}

		await saveAndConfirm(draft, async () => {
			const saved: string[] = [];
			const runStep = async (fields: string[], fn: () => Promise<void>) => {
				if (!fields.length) return;
				try {
					await fn();
					saved.push(...fields);
				} catch (err) {
					if (saved.length > 0) {
						const msg = err instanceof Error && err.message ? err.message : t('settings_ui.save_failed');
						const partly = new PartlySaved(msg, saved);
						// A step-up cancelled after an earlier part saved: that part stays saved
						if (err instanceof Error && err.name === 'StepUpCancelled') partly.name = err.name;
						throw partly;
					}
					throw err;
				}
			};

			await runStep(
				acctChanged.map((f) => `acct_${f}`),
				async () => {
					const vals = extractPrefixed<SignInValues>('acct_', draft.values);
					const body = toSignInSettings(vals, acctChanged);
					account = await withStepUp(() => saveAccountSettings(body));
				}
			);

			await runStep(
				ldapChanged.map((f) => `ldap_${f}`),
				async () => {
					const body = directoryBody(ldapVals, ldapChanged, choices.systemRoles);
					ldap = await withStepUp(() => saveLdapSettings(body));
				}
			);

			await runStep(
				pwdChanged.map((f) => `pwd_${f}`),
				async () => {
					const body: PasswordPolicy = {
						min_length: Math.round(Number(draft.values.pwd_min_length)),
						require_mixed_case: draft.values.pwd_require_mixed_case,
						require_digit: draft.values.pwd_require_digit,
						require_symbol: draft.values.pwd_require_symbol,
						refuse_common: draft.values.pwd_refuse_common,
						refuse_username: draft.values.pwd_refuse_username
					};
					password = await withStepUp(() => savePasswordPolicy(body));
				}
			);

			await runStep(
				protChanged.map((f) => `prot_${f}`),
				async () => {
					const vals = extractPrefixed<ProtectionValues>('prot_', draft.values);
					const body = toProtectionChange(vals, protChanged);
					protection = await withStepUp(() => saveSecuritySettings(body));
				}
			);

			await runStep(
				limChanged.map((f) => `lim_${f}`),
				async () => {
					const vals = extractPrefixed<LimitValues>('lim_', draft.values);
					limits = await withStepUp(() => saveCallLimits(toCallLimits(vals)));
				}
			);

			syncDraft();
		});
	}

	/* ── Helpers for fields & tables ── */
	function checkAllowFrom(entry: string): string {
		return /^[0-9a-fA-F.:]+(\/\d{1,3})?$/.test(entry.trim()) ? '' : t('settings.allow_from_invalid');
	}

	function checkMail(entry: string): string {
		return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(entry.trim()) ? '' : t('security.notify_to_invalid');
	}

	const SECURITY_MODES = $derived([
		{ value: 'starttls' as const, label: t('identity.security_starttls') },
		{ value: 'ldaps' as const, label: t('identity.security_ldaps') },
		{ value: 'none' as const, label: t('identity.security_none') }
	]);

	type DeptRow = CallLimitsAnswer['departments'][number];
	let editingDept = $state<DeptRow | null>(null);

	function countryNames(codes: readonly string[]): string {
		if (!codes.length) return t('security.countries_all');
		return formatWords(
			codes.map((code) => {
				const region = countries.find((c) => c.code === code)?.regions[0];
				return region ? regionName(region, code) : `+${code}`;
			})
		);
	}

	function deptSummary(r: DeptRow): string {
		const e = r.effective;
		const calls = e.max_outbound_calls
			? tn('security.calls_at_once_one', 'security.calls_at_once_other', e.max_outbound_calls)
			: t('security.calls_no_limit');
		const length = e.max_call_seconds
			? t('security.longest_call', { minutes: formatNumber(Math.round(e.max_call_seconds / 60)) })
			: t('security.length_no_limit');
		return `${calls}, ${length}`;
	}
</script>

{#snippet numInput(
	field: keyof SecurityDraftValues & string,
	min: number,
	max: number | undefined,
	disabled: boolean,
	f: { id: string; describedby: string | undefined }
)}
	<Input
		id={f.id}
		describedby={f.describedby}
		type="number"
		width="short"
		{min}
		{max}
		{disabled}
		value={Number(draft.values[field] ?? 0)}
		oninput={(e) => draft.set(field, Number(e.currentTarget.value) as never)}
	/>
{/snippet}

{#snippet ldapText(
	field: keyof DirectoryValues & string,
	id: string,
	label: string,
	help: string | undefined,
	opts: { mono?: boolean; password?: boolean; number?: boolean } = {}
)}
	{@const draftKey = `ldap_${field}` as keyof SecurityDraftValues & string}
	<SettingRow
		{id}
		{label}
		{help}
		keyName={`ldap.${field}`}
		changed={draft.isChanged(draftKey)}
		error={ldapProblem(field)}
		needs={canWriteIdentity && groupsLocked(field) ? [{ text: t('api_errors.owner_only_setting') }] : []}
	>
		{#snippet control(f)}
			<Input
				id={f.id}
				describedby={f.describedby}
				invalid={f.invalid}
				class={opts.mono ? 'mono' : undefined}
				type={opts.password ? 'password' : opts.number ? 'number' : 'text'}
				width={opts.number ? 'short' : undefined}
				autocomplete={opts.password ? 'new-password' : 'off'}
				spellcheck={false}
				disabled={ldapLocked(field)}
				value={String(draft.values[draftKey] ?? '')}
				oninput={(e) => {
					const raw = (e.currentTarget as HTMLInputElement).value;
					draft.set(draftKey, (opts.number ? Number(raw) : raw) as never);
				}}
			/>
		{/snippet}
	</SettingRow>
{/snippet}

{#if !allowed}
	<NoAccess />
{:else if error}
	<States kind="error" message={error} onretry={() => void load()} />
{:else if !loaded}
	<States kind="loading" />
{:else}
	<div class="settings-unified">
		<SettingsBody>
			{#snippet top()}
				{#if (hasConfig && !canWriteConfig) || (hasIdentity && !canWriteIdentity)}
					<ReadOnlyHint
						writable={false}
						writes={[
							...(hasConfig && !canWriteConfig ? ['server.config'] : []),
							...(hasIdentity && !canWriteIdentity ? ['integration.edit'] : [])
						]}
					/>
				{/if}
			{/snippet}

			{#if hasConfig && account}
				<SettingsGroup
					id="signin-methods"
					title={tf('settings.security.signin_methods', 'Sign-in methods')}
					level={3}
				>
					<SettingRow
						id="passkey-sign-in"
						label={t('settings.passkey_sign_in')}
						help={t('settings.passkey_sign_in_help')}
						keyName="auth.passkey_sign_in"
						changed={draft.isChanged('acct_passkey_sign_in')}
					>
						{#snippet control(f)}
							<RailToggle
								id={f.id}
								describedby={f.describedby}
								checked={draft.values.acct_passkey_sign_in}
								disabled={!canWriteConfig}
								onLabel={tf('settings.security.allowed', 'Allowed')}
								offLabel={t('settings_ui.off')}
								onchange={(on) => draft.set('acct_passkey_sign_in', on)}
							/>
						{/snippet}
					</SettingRow>
					<SettingRow
						id="pictures-from-sign-in"
						label={t('settings.pictures_from_sign_in')}
						help={t('settings.pictures_from_sign_in_help')}
						keyName="auth.pictures_from_sign_in"
						changed={draft.isChanged('acct_pictures_from_sign_in')}
					>
						{#snippet control(f)}
							<RailToggle
								id={f.id}
								describedby={f.describedby}
								checked={draft.values.acct_pictures_from_sign_in}
								disabled={!canWriteConfig}
								onLabel={t('settings_ui.on')}
								offLabel={t('settings_ui.off')}
								onchange={(on) => draft.set('acct_pictures_from_sign_in', on)}
							/>
						{/snippet}
					</SettingRow>
					<SettingRow
						id="require-second-factor"
						label={t('settings.require_factor')}
						keyName="auth.require_second_factor"
						changed={draft.isChanged('acct_require_second_factor')}
					>
						{#snippet control(f)}
							<RailToggle
								id={f.id}
								describedby={f.describedby}
								checked={draft.values.acct_require_second_factor}
								disabled={!canWriteConfig}
								onLabel={tf('settings.security.required', 'Required')}
								offLabel={tf('settings.security.optional', 'Optional')}
								onchange={(on) => draft.set('acct_require_second_factor', on)}
							/>
						{/snippet}
					</SettingRow>
					<SettingRow
						id="session-remember"
						label={t('settings.remember')}
						keyName="NEOPBX_REMEMBER_ME_SECONDS"
						changed={draft.isChanged('acct_remember_days')}
					>
						{#snippet control(f)}{@render numInput(
								'acct_remember_days',
								1,
								366,
								!canWriteConfig,
								f
							)}{/snippet}
					</SettingRow>
					<SettingRow
						id="session-idle"
						label={t('settings.idle')}
						help={t('settings.idle_help')}
						keyName="NEOPBX_SESSION_IDLE_SECONDS"
						changed={draft.isChanged('acct_idle_minutes')}
					>
						{#snippet control(f)}{@render numInput(
								'acct_idle_minutes',
								0,
								527040,
								!canWriteConfig,
								f
							)}{/snippet}
					</SettingRow>
				</SettingsGroup>

				<Disclosure id="signin-more" title={tf('settings.more', 'More')} level={4}>
					<div class="disclosure-body">
						<SettingsGroup id="sessions-group" title={t('settings.sessions')} level={3}>
							<SettingRow
								id="session-max-age"
								label={t('settings.max_age')}
								help={t('settings.max_age_help')}
								keyName="NEOPBX_SESSION_MAX_SECONDS"
								changed={draft.isChanged('acct_max_age_hours')}
							>
								{#snippet control(f)}{@render numInput(
										'acct_max_age_hours',
										0,
										8784,
										!canWriteConfig,
										f
									)}{/snippet}
							</SettingRow>
							<SettingRow
								id="sessions-per-account"
								label={t('settings.per_account')}
								help={t('settings.per_account_help')}
								keyName="NEOPBX_SESSIONS_PER_ACCOUNT"
								changed={draft.isChanged('acct_sessions_per_account')}
							>
								{#snippet control(f)}{@render numInput(
										'acct_sessions_per_account',
										1,
										1000,
										!canWriteConfig,
										f
									)}{/snippet}
							</SettingRow>
						</SettingsGroup>

						<SettingsGroup id="lockout-group" title={t('settings.lockout_title')} level={3}>
							<SettingRow
								id="login-max-failures"
								label={t('settings.max_failures')}
								help={t('settings.max_failures_help')}
								keyName="NEOPBX_LOGIN_MAX_FAILURES"
								changed={draft.isChanged('acct_login_max_failures')}
							>
								{#snippet control(f)}{@render numInput(
										'acct_login_max_failures',
										1,
										1000,
										!canWriteConfig,
										f
									)}{/snippet}
							</SettingRow>
							<SettingRow
								id="login-lockout"
								label={t('settings.lockout')}
								keyName="NEOPBX_LOGIN_LOCKOUT_SECONDS"
								changed={draft.isChanged('acct_lockout_minutes')}
							>
								{#snippet control(f)}{@render numInput(
										'acct_lockout_minutes',
										1,
										1440,
										!canWriteConfig,
										f
									)}{/snippet}
							</SettingRow>
							<SettingRow
								id="address-max-failures"
								label={t('settings.address_failures')}
								help={t('settings.address_failures_help')}
								keyName="NEOPBX_ADDRESS_MAX_FAILURES"
								changed={draft.isChanged('acct_address_max_failures')}
							>
								{#snippet control(f)}{@render numInput(
										'acct_address_max_failures',
										1,
										100000,
										!canWriteConfig,
										f
									)}{/snippet}
							</SettingRow>
						</SettingsGroup>

						<SettingsGroup id="network-group" title={t('settings.network_title')} level={3}>
							<SettingRow
								id="console-allow-from"
								label={t('settings.allow_from')}
								help={t('settings.allow_from_help', { address: account.your_address })}
								keyName="console.allow_from"
								changed={draft.isChanged('acct_console_allow_from')}
							>
								{#snippet control(f)}
									<ListEditor
										id={f.id}
										describedby={f.describedby}
										items={draft.values.acct_console_allow_from}
										disabled={!canWriteConfig}
										onchange={(items) => draft.set('acct_console_allow_from', items)}
										itemLabel={(n) => t('settings.allow_from_entry', { n: formatNumber(n) })}
										check={checkAllowFrom}
										addLabel={t('settings.allow_from_add')}
										quick={account?.your_address
											? [{ value: account.your_address, label: t('settings.allow_from_mine') }]
											: []}
									/>
								{/snippet}
							</SettingRow>
						</SettingsGroup>
					</div>
				</Disclosure>
			{/if}

			{#if hasIdentity}
				<SsoProvidersGroup canEdit={canWriteIdentity} />

				{#if ldap}
					<div id="directory-sync" class="ldap-section">
						<SettingsGroup id="ldap-connection" title={t('settings.tab_directory')} level={3}>
							{#snippet note()}
								{#if canWriteIdentity && !session.isOwner}<Notice
										message={t('api_errors.owner_only_setting')}
									/>{/if}
								{#if draft.values.ldap_security === 'none' || draft.values.ldap_skip_verify}
									<Notice
										tone="warning"
										message={draft.values.ldap_security === 'none'
											? t('identity.plain_warning')
											: t('identity.skip_verify_warning')}
									/>
								{/if}
							{/snippet}
							<SettingRow
								id="ldap-enabled"
								label={t('identity.ldap_enabled')}
								help={t('identity.ldap_enabled_help')}
								keyName="ldap.enabled"
								changed={draft.isChanged('ldap_enabled')}
							>
								{#snippet control(f)}
									<RailToggle
										id={f.id}
										describedby={f.describedby}
										checked={draft.values.ldap_enabled}
										disabled={!canWriteIdentity}
										onchange={(on) => draft.set('ldap_enabled', on)}
									/>
								{/snippet}
							</SettingRow>
							{@render ldapText('host', 'ldap-host', t('identity.host'), undefined, {
								mono: true
							})}
							<SettingRow
								id="ldap-security"
								label={t('identity.security')}
								keyName="ldap.security"
								changed={draft.isChanged('ldap_security')}
							>
								{#snippet control(f)}
									<Select
										id={f.id}
										describedby={f.describedby}
										options={SECURITY_MODES}
										disabled={ldapLocked('security')}
										value={draft.values.ldap_security}
										onchange={(e) =>
											setLdapSecurity(
												(e.currentTarget as HTMLSelectElement).value as DirectoryValues['security']
											)}
									/>
								{/snippet}
							</SettingRow>
							{@render ldapText('port', 'ldap-port', t('identity.port'), t('identity.port_help'), {
								number: true
							})}
						</SettingsGroup>

						<Disclosure
							id="ldap-more"
							title={tf('settings.security.more_directory', 'More directory settings')}
							level={4}
						>
							<div class="disclosure-body">
								<SettingsGroup
									id="ldap-tls-network"
									title={tf('settings.security.ldap_tls', 'Certificate and network')}
									level={3}
								>
									<SettingRow
										id="ldap-skip-verify"
										label={t('identity.skip_verify')}
										help={t('identity.skip_verify_help')}
										keyName="ldap.skip_verify"
										changed={draft.isChanged('ldap_skip_verify')}
									>
										{#snippet control(f)}
											<RailToggle
												id={f.id}
												describedby={f.describedby}
												checked={draft.values.ldap_skip_verify}
												disabled={ldapLocked('skip_verify')}
												onchange={(on) => draft.set('ldap_skip_verify', on)}
											/>
										{/snippet}
									</SettingRow>
									<SettingRow
										id="ldap-ca"
										label={t('identity.ca_certificate')}
										help={t('identity.ca_certificate_help')}
										keyName="ldap.ca_certificate"
										changed={draft.isChanged('ldap_ca_certificate')}
									>
										{#snippet control(f)}
											<Textarea
												id={f.id}
												describedby={f.describedby}
												class="mono"
												rows={4}
												spellcheck={false}
												disabled={ldapLocked('ca_certificate')}
												value={draft.values.ldap_ca_certificate}
												oninput={(e) =>
													draft.set('ldap_ca_certificate', (e.currentTarget as HTMLTextAreaElement).value)}
											/>
										{/snippet}
									</SettingRow>
									{@render ldapText(
										'timeout_seconds',
										'ldap-timeout',
										t('identity.timeout'),
										t('identity.timeout_help'),
										{
											number: true
										}
									)}
									<SettingRow
										id="ldap-networks"
										label={t('identity.allowed_networks')}
										help={t('identity.allowed_networks_hint')}
										keyName="ldap.allowed_networks"
										changed={draft.isChanged('ldap_allowed_networks')}
										error={ldapProblem('allowed_networks')}
									>
										{#snippet control(f)}
											<ListEditor
												id={f.id}
												describedby={f.describedby}
												items={draft.values.ldap_allowed_networks}
												disabled={!canWriteIdentity}
												onchange={(items) => draft.set('ldap_allowed_networks', items)}
												itemLabel={(n) => t('identity.network_n', { n: formatNumber(n) })}
												check={(s) => (networkProblem(s) ? t(networkProblem(s)) : '')}
												addLabel={t('identity.network_add')}
											/>
										{/snippet}
									</SettingRow>
								</SettingsGroup>

								<SettingsGroup id="ldap-search" title={t('identity.ldap_search')} level={3}>
									{@render ldapText(
										'bind_dn',
										'ldap-bind-dn',
										t('identity.bind_dn'),
										t('identity.bind_dn_help'),
										{
											mono: true
										}
									)}
									{@render ldapText(
										'bind_password',
										'ldap-bind-password',
										t('identity.bind_password'),
										ldap.bind_password_set
											? t('identity.bind_password_set_help')
											: t('identity.bind_password_help'),
										{ password: true }
									)}
									{@render ldapText(
										'base_dn',
										'ldap-base-dn',
										t('identity.base_dn'),
										t('identity.base_dn_help'),
										{
											mono: true
										}
									)}
									{@render ldapText(
										'user_filter',
										'ldap-user-filter',
										t('identity.user_filter'),
										t('identity.user_filter_help'),
										{ mono: true }
									)}
									{@render ldapText(
										'attr_username',
										'ldap-attr-username',
										t('identity.attr_username'),
										t('identity.attr_username_help'),
										{ mono: true }
									)}
									{@render ldapText('attr_email', 'ldap-attr-email', t('identity.attr_email'), undefined, {
										mono: true
									})}
									{@render ldapText('attr_name', 'ldap-attr-name', t('identity.attr_name'), undefined, {
										mono: true
									})}
									{@render ldapText(
										'attr_entry_id',
										'ldap-attr-entry-id',
										t('identity.attr_entry_id'),
										t('identity.attr_entry_id_help'),
										{ mono: true }
									)}
									{@render ldapText(
										'direct_bind_dn',
										'ldap-direct-bind',
										t('identity.direct_bind_dn'),
										t('identity.direct_bind_dn_help'),
										{ mono: true }
									)}
								</SettingsGroup>

								<SettingsGroup id="ldap-accounts" title={t('identity.ldap_accounts')} level={3}>
									<SettingRow
										id="ldap-auto-create"
										label={t('identity.auto_create')}
										help={t('identity.auto_create_help')}
										keyName="ldap.auto_create"
										changed={draft.isChanged('ldap_auto_create')}
									>
										{#snippet control(f)}
											<RailToggle
												id={f.id}
												describedby={f.describedby}
												checked={draft.values.ldap_auto_create}
												disabled={!canWriteIdentity}
												onchange={(on) => draft.set('ldap_auto_create', on)}
											/>
										{/snippet}
									</SettingRow>
									<SettingRow
										id="ldap-default-department"
										label={t('identity.default_department')}
										help={t('identity.default_department_help')}
										keyName="ldap.default_department_id"
										changed={draft.isChanged('ldap_default_department_id')}
									>
										{#snippet control(f)}
											<Select
												id={f.id}
												describedby={f.describedby}
												options={choices.departmentOptions}
												disabled={!canWriteIdentity}
												value={draft.values.ldap_default_department_id}
												onchange={(e) =>
													draft.set(
														'ldap_default_department_id',
														(e.currentTarget as HTMLSelectElement).value
													)}
											/>
										{/snippet}
									</SettingRow>
									<SettingRow
										id="ldap-default-role"
										label={t('identity.default_role')}
										help={t('identity.default_role_hint')}
										keyName="ldap.default_role"
										changed={draft.isChanged('ldap_default_role')}
									>
										{#snippet control(f)}
											<Select
												id={f.id}
												describedby={f.describedby}
												options={choices.defaultRoles}
												disabled={!canWriteIdentity}
												value={draft.values.ldap_default_role}
												onchange={(e) =>
													draft.set('ldap_default_role', (e.currentTarget as HTMLSelectElement).value)}
											/>
										{/snippet}
									</SettingRow>
									{@render ldapText(
										'sync_hours',
										'ldap-sync-hours',
										t('identity.sync_hours'),
										t('identity.sync_hours_help'),
										{ number: true }
									)}
									<SettingRow
										id="ldap-sync-create"
										label={t('identity.sync_create')}
										help={t('identity.sync_create_help')}
										keyName="ldap.sync_create"
										changed={draft.isChanged('ldap_sync_create')}
									>
										{#snippet control(f)}
											<RailToggle
												id={f.id}
												describedby={f.describedby}
												checked={draft.values.ldap_sync_create}
												disabled={!canWriteIdentity}
												onchange={(on) => draft.set('ldap_sync_create', on)}
											/>
										{/snippet}
									</SettingRow>
									{#if ldap.last_sync || (canWriteIdentity && ldap.enabled)}
										<DirectorySync
											last={ldap.last_sync}
											canSync={canWriteIdentity && ldap.enabled}
											onsynced={(s) => {
												if (ldap) ldap = { ...ldap, last_sync: s };
											}}
										/>
									{/if}
									{@render ldapText(
										'hold_back_percent',
										'ldap-hold-back',
										t('identity.hold_back'),
										t('identity.hold_back_help'),
										{ number: true }
									)}
									{@render ldapText(
										'unchecked_alert_hours',
										'ldap-unchecked-alert',
										t('identity.unchecked_alert'),
										t('identity.unchecked_alert_help'),
										{ number: true }
									)}
									{@render ldapText(
										'group_base_dn',
										'ldap-group-base',
										t('identity.group_base_dn'),
										t('identity.group_base_dn_help'),
										{ mono: true }
									)}
									{@render ldapText(
										'group_filter',
										'ldap-group-filter',
										t('identity.group_filter'),
										t('identity.group_filter_help'),
										{ mono: true }
									)}
									{@render ldapText(
										'attr_group_name',
										'ldap-attr-group',
										t('identity.attr_group_name'),
										undefined,
										{ mono: true }
									)}
									<SettingRow
										id="ldap-group-map"
										label={t('identity.group_map')}
										help={t('identity.ldap_group_map_hint')}
										keyName="ldap.group_map"
										group
										changed={draft.isChanged('ldap_group_map')}
									>
										{#snippet control(f)}
											<GroupMapEditor
												id={f.id}
												describedby={f.describedby}
												rows={draft.values.ldap_group_map}
												roles={choices.roles}
												departments={choices.departmentOptions}
												systemRoles={choices.systemRoles}
												disabled={!canWriteIdentity}
												onchange={(rows) => draft.set('ldap_group_map', rows)}
											/>
										{/snippet}
									</SettingRow>
									<p class="linked-note">
										{tn('identity.linked_one', 'identity.linked_other', ldap.linked_accounts)}
									</p>
									{#if ldap.released_accounts.length}
										<div class="released" id="ldap-released">
											<p class="released-title">{t('identity.released_title')}</p>
											<p class="released-help">{t('identity.released_help')}</p>
											<ul>
												{#each ldap.released_accounts as r (r.username + r.at)}
													<li>
														<span class="released-name">{r.username}</span>
														<span
															>{r.reason === 'admin'
																? t('identity.released_admin', { dn: r.dn })
																: t('identity.released_shared_dn', { dn: r.dn })}</span
														>
														<span class="released-at">{formatDateTime(r.at)}</span>
													</li>
												{/each}
											</ul>
										</div>
									{/if}
								</SettingsGroup>
							</div>
						</Disclosure>

						{#if canWriteIdentity}
							<div id="ldap-test" class="ldap-test">
								<label class="test-label" for="ldap-test-user">{t('identity.test_username')}</label>
								<div class="test-line">
									<Input
										id="ldap-test-user"
										width="medium"
										small
										autocomplete="off"
										spellcheck={false}
										bind:value={ldapTestUser}
									/>
									<Button size="sm" icon={ICONS.refresh} busy={ldapTesting} onclick={() => void runLdapTest()}
										>{t('identity.test_connection')}</Button
									>
								</div>
								{#if ldapTest.message}
									<div class="test-result">
										<FormStatus message={ldapTest.message} tone={ldapTest.tone} />
									</div>
								{/if}
							</div>
						{/if}
					</div>
				{/if}
			{/if}

			{#if hasSessions}
				<ActiveSessionsGroup />
			{/if}

			{#if hasConfig && password}
				<SettingsGroup id="password-policy" title={t('security.policy_title')} level={3}>
					<SettingRow
						id="min-length"
						label={t('security.min_length')}
						help={t('security.min_length_help')}
						changed={draft.isChanged('pwd_min_length')}
					>
						{#snippet control(f)}{@render numInput('pwd_min_length', 8, 128, !canWriteConfig, f)}{/snippet}
					</SettingRow>
					<SettingRow
						id="require-mixed-case"
						label={t('security.require_mixed_case')}
						changed={draft.isChanged('pwd_require_mixed_case')}
					>
						{#snippet control(f)}
							<RailToggle
								id={f.id}
								describedby={f.describedby}
								checked={draft.values.pwd_require_mixed_case}
								disabled={!canWriteConfig}
								onchange={(on) => draft.set('pwd_require_mixed_case', on)}
							/>
						{/snippet}
					</SettingRow>
					<SettingRow
						id="require-digit"
						label={t('security.require_digit')}
						changed={draft.isChanged('pwd_require_digit')}
					>
						{#snippet control(f)}
							<RailToggle
								id={f.id}
								describedby={f.describedby}
								checked={draft.values.pwd_require_digit}
								disabled={!canWriteConfig}
								onchange={(on) => draft.set('pwd_require_digit', on)}
							/>
						{/snippet}
					</SettingRow>
					<SettingRow
						id="require-symbol"
						label={t('security.require_symbol')}
						changed={draft.isChanged('pwd_require_symbol')}
					>
						{#snippet control(f)}
							<RailToggle
								id={f.id}
								describedby={f.describedby}
								checked={draft.values.pwd_require_symbol}
								disabled={!canWriteConfig}
								onchange={(on) => draft.set('pwd_require_symbol', on)}
							/>
						{/snippet}
					</SettingRow>
				</SettingsGroup>

				<Disclosure
					id="password-more"
					title={tf('settings.security.more_passwords', 'More password rules')}
					level={4}
				>
					<div class="disclosure-body">
						<SettingsGroup
							id="password-checks"
							title={tf('settings.security.password_checks', 'Additional checks')}
							level={3}
						>
							<SettingRow
								id="refuse-common"
								label={t('security.refuse_common')}
								help={t('security.refuse_common_help')}
								changed={draft.isChanged('pwd_refuse_common')}
							>
								{#snippet control(f)}
									<RailToggle
										id={f.id}
										describedby={f.describedby}
										checked={draft.values.pwd_refuse_common}
										disabled={!canWriteConfig}
										onchange={(on) => draft.set('pwd_refuse_common', on)}
									/>
								{/snippet}
							</SettingRow>
							<SettingRow
								id="refuse-username"
								label={t('security.refuse_username')}
								changed={draft.isChanged('pwd_refuse_username')}
							>
								{#snippet control(f)}
									<RailToggle
										id={f.id}
										describedby={f.describedby}
										checked={draft.values.pwd_refuse_username}
										disabled={!canWriteConfig}
										onchange={(on) => draft.set('pwd_refuse_username', on)}
									/>
								{/snippet}
							</SettingRow>
						</SettingsGroup>

						<SettingsGroup id="weak-passwords" title={t('security.weak_title')} level={3}>
							<div class="group-body">
								{#if weakError}
									<States kind="error" message={weakError} onretry={() => void loadWeak()} />
								{:else if weakLoading && !weak.length}
									<States kind="loading" message={t('security.weak_loading')} />
								{:else}
									<RowList label={t('security.weak_title')}>
										{#each weak as w (w.account_id)}
											<ListRow
												title={w.name || w.username}
												href={link(`/admin/people/users/${encodeURIComponent(w.account_id)}`)}
											>
												{#snippet sub()}{#if w.name}{w.username},
													{/if}{formatWords(w.reasons.map((r) => t(REASON_KEY[r] ?? r)))}{/snippet}
												{#snippet end()}<Time value={w.flagged_at} kind="dateTime" />{/snippet}
											</ListRow>
										{:else}
											<ListRow empty title={t('security.weak_empty')} />
										{/each}
									</RowList>
								{/if}
							</div>
						</SettingsGroup>
					</div>
				</Disclosure>
			{/if}

			{#if hasConfig && protection}
				<AttackProtectionBlock writable={canWriteConfig}>
					{#snippet thresholds()}
						<SettingsGroup id="sip-protection" title={t('security.sip_title')} level={3}>
							<SettingRow
								id="sip-password-failures"
								label={t('security.sip_password_failures')}
								help={t('security.threshold_help')}
								changed={draft.isChanged('prot_sip_password_failures')}
							>
								{#snippet control(f)}{@render numInput(
										'prot_sip_password_failures',
										0,
										100000,
										!canWriteConfig,
										f
									)}{/snippet}
							</SettingRow>
							<SettingRow
								id="sip-unknown-users"
								label={t('security.sip_unknown_users')}
								help={t('security.threshold_help')}
								changed={draft.isChanged('prot_sip_unknown_users')}
							>
								{#snippet control(f)}{@render numInput(
										'prot_sip_unknown_users',
										0,
										100000,
										!canWriteConfig,
										f
									)}{/snippet}
							</SettingRow>
							<SettingRow
								id="sip-bad-requests"
								label={t('security.sip_bad_requests')}
								help={t('security.threshold_help')}
								changed={draft.isChanged('prot_sip_bad_requests')}
							>
								{#snippet control(f)}{@render numInput(
										'prot_sip_bad_requests',
										0,
										100000,
										!canWriteConfig,
										f
									)}{/snippet}
							</SettingRow>
							<SettingRow
								id="sip-window"
								label={t('security.window')}
								changed={draft.isChanged('prot_sip_window_minutes')}
							>
								{#snippet control(f)}{@render numInput(
										'prot_sip_window_minutes',
										1,
										10080,
										!canWriteConfig,
										f
									)}{/snippet}
							</SettingRow>
							<SettingRow
								id="sip-block"
								label={t('security.block_time')}
								help={t('security.block_help')}
								changed={draft.isChanged('prot_sip_block_minutes')}
							>
								{#snippet control(f)}{@render numInput(
										'prot_sip_block_minutes',
										0,
										527040,
										!canWriteConfig,
										f
									)}{/snippet}
							</SettingRow>
							<SettingRow
								id="sip-phone-requests"
								label={t('security.sip_phone_requests')}
								help={t('security.requests_help')}
								changed={draft.isChanged('prot_sip_phone_requests_per_second')}
								error={requestLimitError('sip_phone_requests_per_second')}
							>
								{#snippet control(f)}{@render numInput(
										'prot_sip_phone_requests_per_second',
										0,
										10000,
										!canWriteConfig,
										f
									)}{/snippet}
							</SettingRow>
							<SettingRow
								id="sip-address-requests"
								label={t('security.sip_address_requests')}
								changed={draft.isChanged('prot_sip_address_requests_per_second')}
								error={requestLimitError('sip_address_requests_per_second')}
							>
								{#snippet control(f)}{@render numInput(
										'prot_sip_address_requests_per_second',
										0,
										10000,
										!canWriteConfig,
										f
									)}{/snippet}
							</SettingRow>
						</SettingsGroup>

						<SettingsGroup id="web-protection" title={t('security.web_title')} level={3}>
							<SettingRow
								id="web-failures"
								label={t('security.web_failures')}
								help={t('security.threshold_help')}
								changed={draft.isChanged('prot_web_failures')}
							>
								{#snippet control(f)}{@render numInput(
										'prot_web_failures',
										0,
										100000,
										!canWriteConfig,
										f
									)}{/snippet}
							</SettingRow>
							<SettingRow
								id="web-window"
								label={t('security.window')}
								changed={draft.isChanged('prot_web_window_minutes')}
							>
								{#snippet control(f)}{@render numInput(
										'prot_web_window_minutes',
										1,
										10080,
										!canWriteConfig,
										f
									)}{/snippet}
							</SettingRow>
							<SettingRow
								id="web-block"
								label={t('security.block_time')}
								help={t('security.block_help')}
								changed={draft.isChanged('prot_web_block_minutes')}
							>
								{#snippet control(f)}{@render numInput(
										'prot_web_block_minutes',
										0,
										527040,
										!canWriteConfig,
										f
									)}{/snippet}
							</SettingRow>
							<SettingRow
								id="trust-known"
								label={t('security.trust_known')}
								help={t('security.trust_known_help')}
								changed={draft.isChanged('prot_trust_known_addresses')}
							>
								{#snippet control(f)}
									<RailToggle
										id={f.id}
										describedby={f.describedby}
										checked={draft.values.prot_trust_known_addresses}
										disabled={!canWriteConfig}
										onchange={(on) => draft.set('prot_trust_known_addresses', on)}
									/>
								{/snippet}
							</SettingRow>
						</SettingsGroup>

						<SettingsGroup id="security-notices" title={t('security.notify_title')} level={3}>
							<SettingRow
								id="notify-mail"
								label={t('security.notify_mail')}
								help={t('security.notify_mail_help')}
								changed={draft.isChanged('prot_notify_mail')}
							>
								{#snippet control(f)}
									<RailToggle
										id={f.id}
										describedby={f.describedby}
										checked={draft.values.prot_notify_mail}
										disabled={!canWriteConfig}
										onchange={(on) => draft.set('prot_notify_mail', on)}
									/>
								{/snippet}
							</SettingRow>
							<SettingRow
								id="notify-interval"
								label={t('security.notify_interval')}
								help={t('security.notify_interval_help')}
								changed={draft.isChanged('prot_notify_interval_minutes')}
							>
								{#snippet control(f)}{@render numInput(
										'prot_notify_interval_minutes',
										1,
										527040,
										!canWriteConfig,
										f
									)}{/snippet}
							</SettingRow>
							<SettingRow
								id="notify-to"
								label={t('security.notify_to')}
								help={t('security.notify_to_help')}
								changed={draft.isChanged('prot_notify_to')}
							>
								{#snippet control(f)}
									<ListEditor
										id={f.id}
										describedby={f.describedby}
										items={draft.values.prot_notify_to}
										disabled={!canWriteConfig}
										onchange={(items) => draft.set('prot_notify_to', items)}
										itemLabel={(n) => t('security.notify_to_entry', { n: formatNumber(n) })}
										check={checkMail}
										addLabel={t('security.notify_to_add')}
										inputmode="email"
									/>
								{/snippet}
							</SettingRow>
						</SettingsGroup>
					{/snippet}
				</AttackProtectionBlock>
			{/if}

			{#if hasConfig && limits}
				<div id="call-limits" class="limits-block">
					<SettingsGroup id="server-limits" title={t('security.limits_title')} level={3}>
						<SettingRow
							id="allowed-countries"
							label={t('security.allowed_countries')}
							help={t('security.allowed_countries_help')}
							changed={draft.isChanged('lim_allowed_countries')}
						>
							{#snippet control(f)}
								<CountryPicker
									id={f.id}
									describedby={f.describedby}
									{countries}
									selected={draft.values.lim_allowed_countries}
									onchange={(codes) => draft.set('lim_allowed_countries', codes)}
								/>
							{/snippet}
						</SettingRow>
						<SettingRow
							id="max-outbound-calls"
							label={t('security.max_outbound_calls')}
							help={t('security.max_outbound_calls_help')}
							changed={draft.isChanged('lim_max_outbound_calls')}
						>
							{#snippet control(f)}{@render numInput(
									'lim_max_outbound_calls',
									0,
									undefined,
									!canWriteConfig,
									f
								)}{/snippet}
						</SettingRow>
						<SettingRow
							id="max-call-minutes"
							label={t('security.max_call_minutes')}
							help={t('security.max_call_minutes_help')}
							changed={draft.isChanged('lim_max_call_minutes')}
						>
							{#snippet control(f)}{@render numInput(
									'lim_max_call_minutes',
									0,
									undefined,
									!canWriteConfig,
									f
								)}{/snippet}
						</SettingRow>
					</SettingsGroup>

					<Disclosure
						id="call-limits-more"
						title={tf('settings.security.more_limits', 'More call limits')}
						level={4}
					>
						<div class="disclosure-body">
							<SettingsGroup id="daily-limits" title={t('security.daily_title')} level={3}>
								<SettingRow
									id="daily-national"
									label={t('security.daily_national')}
									help={t('security.zero_no_limit')}
									changed={draft.isChanged('lim_daily_national_minutes')}
								>
									{#snippet control(f)}{@render numInput(
											'lim_daily_national_minutes',
											0,
											undefined,
											!canWriteConfig,
											f
										)}{/snippet}
								</SettingRow>
								<SettingRow
									id="daily-mobile"
									label={t('security.daily_mobile')}
									help={t('security.zero_no_limit')}
									changed={draft.isChanged('lim_daily_mobile_minutes')}
								>
									{#snippet control(f)}{@render numInput(
											'lim_daily_mobile_minutes',
											0,
											undefined,
											!canWriteConfig,
											f
										)}{/snippet}
								</SettingRow>
								<SettingRow
									id="daily-international"
									label={t('security.daily_international')}
									help={t('security.zero_no_limit')}
									changed={draft.isChanged('lim_daily_international_minutes')}
								>
									{#snippet control(f)}{@render numInput(
											'lim_daily_international_minutes',
											0,
											undefined,
											!canWriteConfig,
											f
										)}{/snippet}
								</SettingRow>
							</SettingsGroup>

							<SettingsGroup id="internal-limits" title={t('security.internal_title')} level={3}>
								<SettingRow
									id="max-internal-call-minutes"
									label={t('security.max_internal_call_minutes')}
									help={t('security.max_internal_call_minutes_help')}
									changed={draft.isChanged('lim_max_internal_call_minutes')}
								>
									{#snippet control(f)}{@render numInput(
											'lim_max_internal_call_minutes',
											0,
											undefined,
											!canWriteConfig,
											f
										)}{/snippet}
								</SettingRow>
							</SettingsGroup>

							<SettingsGroup id="department-limits" title={t('security.departments_title')} level={3}>
								<div class="group-body">
									<RowList label={t('security.departments_title')}>
										{#each limits.departments as r (r.department_id)}
											<ListRow title={r.department_name}>
												{#snippet sub()}{hasOwnLimits(r.own)
														? t('security.own_values')
														: t('security.inherits')},
													{countryNames(r.effective.allowed_countries)}, {deptSummary(r)}{/snippet}
												{#snippet actions()}
													{#if canWriteConfig}
														<Button size="sm" icon={ICONS.edit} onclick={() => (editingDept = r)}
															>{t('security.dept_edit')}<span class="sr-only">: {r.department_name}</span
															></Button
														>
													{/if}
												{/snippet}
											</ListRow>
										{:else}
											<ListRow empty title={t('security.departments_empty')} />
										{/each}
									</RowList>
								</div>
							</SettingsGroup>
						</div>
					</Disclosure>
				</div>
			{/if}

			{#snippet bar()}
				{#if canWriteConfig || canWriteIdentity}
					<ChangesBar
						{draft}
						onsave={save}
						applies={tf(
							'settings.security.applies',
							'Changes apply within seconds; sign-in and password rules apply at the next sign-in or password change. Saving asks for your password.'
						)}
					/>
				{/if}
			{/snippet}
		</SettingsBody>
	</div>

	{#if editingDept && limits}
		<DepartmentLimitsSheet
			departmentName={editingDept.department_name}
			own={editingDept.own}
			server={limits.server}
			{countries}
			onclose={() => (editingDept = null)}
			onsaved={(a) => {
				limits = a;
				editingDept = null;
				toast.success(t('security.dept_saved'));
			}}
		/>
	{/if}
	<StepUpHost />
{/if}

<style>
	.ldap-section,
	.limits-block {
		display: flex;
		flex-direction: column;
		gap: 16px;
		min-width: 0;
	}
	.ldap-test {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		max-width: var(--np-reading-w, 720px);
	}
	.test-line {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.test-label {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.test-result {
		overflow-wrap: anywhere;
	}
	.linked-note {
		margin: var(--space-3) 0 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.released {
		margin-top: var(--space-4);
	}
	.released-title {
		margin: 0;
		font-weight: 600;
	}
	.released-help {
		margin: var(--space-1) 0 var(--space-2);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.released ul {
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.released li {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-3);
		padding: var(--space-2) 0;
		border-top: 1px solid var(--rule);
		font-size: var(--text-sm);
	}
	.released-name {
		font-weight: 600;
	}
	.released-at {
		color: var(--text-muted);
	}
	@media (pointer: coarse) {
		.ldap-test :global(.btn),
		.ldap-test :global(input) {
			min-height: 44px;
		}
	}
</style>
