<!--
  Settings › Fax (server.config, GET and PATCH /api/fax/settings). On top
  what admins change: which new numbers take faxes (and what that costs a
  caller), where faxes may be forwarded by mail (decision P109: any
  address, only listed domains, or off), how long faxes are kept, the
  cover page text. Mail to fax and
  Advanced are closed: Advanced holds how faxes go (error correction, T.38,
  speeds), how they are sent (resolution, tries, upload limits), the
  listening time, the sending limit and the limits of forwarding, each with a default that works.
  The head of Advanced names the settings in it that are not at their
  default, so a changed one shows without opening it. A browser session
  proves the password again before a save (decision P26).

  Mail to fax (GET and PATCH /api/fax/mail-to-fax): the mailbox the server
  reads, how a sender is proven, the limits, and a check that signs in to
  the mailbox. Its password never comes back: the field stays empty and
  says whether one is stored. One save sends each PATCH for the fields
  that changed.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { listBackupTargets, type BackupTarget } from '#lib/api/backups.ts';
	import {
		checkFaxMailbox,
		getFaxMail,
		getFaxSettings,
		getLimits,
		saveFaxMail,
		saveFaxSettings,
		type FaxMailSettings,
		type FaxSettings
	} from '#lib/api/fax.ts';
	import { formatModemRate, formatNumber, formatWords } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import PrintersGroup from '#lib/fax/PrintersGroup.svelte';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import ChangesBar from '#lib/ui/settings/ChangesBar.svelte';
	import SettingRow from '#lib/ui/settings/SettingRow.svelte';
	import SettingsBody from '#lib/ui/settings/SettingsBody.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import SettingsMore from '#lib/settings/SettingsMore.svelte';
	import { SettingsDraft, saveAndConfirm } from '#lib/ui/settings/draft.svelte.ts';
	import Time from '#lib/ui/Time.svelte';
	import {
		ADVANCED_FIELDS,
		FAX_RATES,
		MAIL_PORT,
		notDefault,
		faxChange,
		faxValues,
		isMailField,
		mailChange,
		mailNeedsPassword,
		badDomain,
		type FaxValues
	} from './fax-values.ts';

	/** The words of the choices for new numbers, named literally for the language check */
	const NEW_NUMBERS_KEY = {
		all: 'settings.fax.detect_new_all',
		direct: 'settings.fax.detect_new_direct',
		off: 'settings.fax.detect_new_off'
	} as const;

	/** The words of where faxes may be forwarded, named literally for the language check */
	const FORWARD_KEY = {
		any: 'settings.fax.forward_any',
		domains: 'settings.fax.forward_domains_only',
		off: 'settings.fax.forward_off'
	} as const;

	const draft = new SettingsDraft<FaxValues>(faxValues(null), {
		ecm: { label: t('settings.fax.ecm') },
		t38: { label: t('settings.fax.t38') },
		adapter_t38: { label: t('settings.fax.adapter_t38') },
		min_rate_bps: { label: t('settings.fax.min_rate') },
		max_rate_bps: { label: t('settings.fax.max_rate') },
		resolution: { label: t('settings.fax.resolution') },
		attempts: { label: t('settings.fax.attempts') },
		retry_minutes: { label: t('settings.fax.retry_minutes') },
		max_upload_mb: { label: t('settings.fax.max_upload') },
		max_pages: { label: t('settings.fax.max_pages') },
		cover_template: { label: t('settings.fax.cover_template') },
		detect_seconds: { label: t('settings.fax.detect_seconds') },
		max_faxes_per_10_minutes: { label: t('settings.fax.max_faxes_per_10_minutes') },
		retention_days: { label: t('settings.fax.retention_days') },
		detect_new_numbers: {
			label: t('settings.fax.detect_new_numbers'),
			format: (v) => t(NEW_NUMBERS_KEY[v as FaxValues['detect_new_numbers']])
		},
		forward: {
			label: t('settings.fax.forward'),
			format: (v) => t(FORWARD_KEY[v as FaxValues['forward']])
		},
		forward_domains: { label: t('settings.fax.forward_domain_list') },
		forward_addresses: { label: t('settings.fax.forward_addresses') },
		forwards_per_hour: { label: t('settings.fax.forwards_per_hour') },
		archive_target_id: {
			label: t('voicemail.srv_archive_target'),
			format: (v) => targetOptions.find((o) => o.value === v)?.label ?? String(v)
		},
		archive_after_days: { label: t('voicemail.srv_archive_after') },
		archive_keep: { label: t('settings.fax.archive_keep') },
		mail_enabled: { label: t('settings.fax.mail_enabled') },
		mail_address: { label: t('settings.fax.mail_address') },
		mail_number_in: {
			label: t('settings.fax.mail_number_in'),
			format: (v) =>
				t(v === 'subject' ? 'settings.fax.mail_number_in_subject' : 'settings.fax.mail_number_in_address')
		},
		mail_host: { label: t('settings.fax.mail_host') },
		mail_security: {
			label: t('settings.fax.mail_security'),
			format: (v) =>
				t(v === 'starttls' ? 'settings.fax.mail_security_starttls' : 'settings.fax.mail_security_tls')
		},
		mail_port: { label: t('settings.fax.mail_port') },
		mail_username: { label: t('settings.fax.mail_username') },
		mail_password: {
			label: t('settings.fax.mail_password'),
			format: () => t('settings.fax.mail_password_new')
		},
		mail_folder: { label: t('settings.fax.mail_folder') },
		mail_authserv_id: { label: t('settings.fax.mail_authserv_id') },
		mail_secrets: { label: t('settings.fax.mail_secrets') },
		mail_cover: { label: t('settings.fax.mail_cover') },
		mail_max_per_hour: { label: t('settings.fax.mail_max_per_hour') },
		mail_poll_seconds: { label: t('settings.fax.mail_poll_seconds') },
		mail_delete: { label: t('settings.fax.mail_delete') }
	});
	$effect(() => draft.track());

	let loaded = $state(false);
	let error = $state<string | null>(null);
	let placeholders = $state.raw<string[]>([]);
	let faxSaved = $state.raw<FaxSettings | null>(null);
	/** The stored mail to fax settings; null on a server that has none */
	let mailSaved = $state.raw<FaxMailSettings | null>(null);
	let targets = $state.raw<BackupTarget[]>([]);
	/** The archive sends faxes to a backup target: choosing it takes the right to see them */
	const canArchive = can('backup.view');
	const targetOptions = $derived([
		{ value: '', label: t('voicemail.srv_archive_none') },
		...targets.map((x) => ({ value: x.id, label: x.name }))
	]);

	async function load() {
		try {
			const [fax, mail] = await Promise.all([getFaxSettings(), getFaxMail().catch(() => null)]);
			faxSaved = fax;
			mailSaved = mail;
			draft.load(faxValues(fax, mail));
			loaded = true;
			error = null;
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('settings.load_failed');
		}
		getLimits()
			.then((l) => (placeholders = l.cover_placeholders))
			.catch(() => (placeholders = []));
		if (canArchive)
			listBackupTargets()
				.then((page) => (targets = page.items))
				.catch(() => (targets = []));
	}

	$effect(() => {
		untrack(() => void load());
	});

	const passwordNeeded = $derived(mailNeedsPassword(draft.values, mailSaved));

	/** What is wrong with the domains of forward 'domains'; '' when they work */
	const domainsError = $derived.by(() => {
		if (draft.values.forward !== 'domains') return '';
		if (!draft.values.forward_domains.trim()) return t('settings.fax.forward_domains_needed');
		const bad = badDomain(draft.values.forward_domains);
		return bad ? t('settings.fax.forward_domain_invalid', { domain: bad }) : '';
	});

	async function save() {
		if (passwordNeeded || domainsError) return;
		const without = faxSaved?.archive.without_copy ?? 0;
		if (without && draft.isChanged('archive_target_id') && !draft.values.archive_target_id) {
			const yes = await confirm({
				title: t('settings.fax.archive_off_title'),
				message: tn(
					'settings.fax.archive_off_message_one',
					'settings.fax.archive_off_message_other',
					without
				),
				confirmLabel: t('chat.settings.archive_off_confirm'),
				danger: true
			});
			if (!yes) return;
		}
		await saveAndConfirm(draft, async (changes) => {
			const fields = changes.map((c) => c.field as keyof FaxValues);
			if (fields.some((f) => !isMailField(String(f)))) {
				faxSaved = await withStepUp(() => saveFaxSettings(faxChange(draft.values, fields)));
			}
			if (fields.some((f) => isMailField(String(f)))) {
				mailSaved = await withStepUp(() => saveFaxMail(mailChange(draft.values, fields)));
			}
			draft.load(faxValues(faxSaved, mailSaved));
		});
	}

	// The check of the mailbox
	let checkBusy = $state(false);
	let checkLine = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({
		message: '',
		tone: 'neutral'
	});

	async function checkMailbox() {
		if (checkBusy) return;
		checkBusy = true;
		checkLine = { message: '', tone: 'neutral' };
		try {
			await checkFaxMailbox();
			checkLine = { message: t('settings.fax.mail_check_ok'), tone: 'ok' };
		} catch (err) {
			checkLine = { message: failureText(err, t('settings.fax.mail_check_failed')) ?? '', tone: 'error' };
		} finally {
			checkBusy = false;
		}
		try {
			mailSaved = await getFaxMail();
		} catch {
			// The line above already says how the check went.
		}
	}

	const securityOptions = $derived([
		{ value: 'tls' as const, label: t('settings.fax.mail_security_tls') },
		{ value: 'starttls' as const, label: t('settings.fax.mail_security_starttls') }
	]);
	const numberInOptions = $derived([
		{ value: 'address' as const, label: t('settings.fax.mail_number_in_address') },
		{ value: 'subject' as const, label: t('settings.fax.mail_number_in_subject') }
	]);

	type NumberField =
		| 'attempts'
		| 'retry_minutes'
		| 'max_upload_mb'
		| 'max_pages'
		| 'detect_seconds'
		| 'max_faxes_per_10_minutes'
		| 'retention_days'
		| 'archive_after_days'
		| 'forward_addresses'
		| 'forwards_per_hour'
		| 'mail_port'
		| 'mail_max_per_hour'
		| 'mail_poll_seconds';

	const forwardOptions = $derived(
		(['any', 'domains', 'off'] as const).map((v) => ({ value: v, label: t(FORWARD_KEY[v]) }))
	);
	const newNumberOptions = $derived(
		(['all', 'direct', 'off'] as const).map((v) => ({ value: v, label: t(NEW_NUMBERS_KEY[v]) }))
	);
	/** The settings under Advanced that are not at their default, by name */
	const advancedChanged = $derived(
		notDefault(draft.values, ADVANCED_FIELDS).map((f) => draft.label(String(f)))
	);

	const rateOptions = $derived(FAX_RATES.map((r) => ({ value: r, label: formatModemRate(r) })));
	const resolutionOptions = $derived([
		{ value: 'fine' as const, label: t('settings.fax.resolution_fine') },
		{ value: 'normal' as const, label: t('settings.fax.resolution_normal') }
	]);
	const rateError = $derived(
		draft.values.min_rate_bps <= draft.values.max_rate_bps ? '' : t('settings.fax.rate_invalid')
	);
	const range = (field: NumberField, min: number, max: number) => {
		const v = Number(draft.values[field]);
		return Number.isInteger(v) && v >= min && v <= max
			? ''
			: t('settings.fax.range', { min: formatNumber(min), max: formatNumber(max) });
	};
</script>

{#snippet number(
	field: NumberField,
	min: number,
	max: number,
	f: { id: string; describedby: string | undefined; invalid: boolean }
)}
	<Input
		id={f.id}
		describedby={f.describedby}
		invalid={f.invalid}
		type="number"
		width="short"
		{min}
		{max}
		value={draft.values[field]}
		oninput={(e) => draft.set(field, Number(e.currentTarget.value))}
	/>
{/snippet}

{#snippet text(
	field: 'mail_address' | 'mail_host' | 'mail_username' | 'mail_folder' | 'mail_authserv_id',
	id: string,
	label: string,
	help: string,
	type: 'text' | 'email'
)}
	<SettingRow {id} label={t(label)} help={help ? t(help) : ''} changed={draft.isChanged(field)}>
		{#snippet control(f)}<Input
				id={f.id}
				describedby={f.describedby}
				{type}
				autocomplete="off"
				spellcheck={false}
				value={draft.values[field]}
				oninput={(e) => draft.set(field, e.currentTarget.value)}
			/>{/snippet}
	</SettingRow>
{/snippet}

{#if error}
	<States kind="error" message={error} onretry={() => void load()} />
{:else if !loaded}
	<States kind="loading" />
{:else}
	<SettingsBody>
		<SettingsGroup id="fax-settings" title={t('settings.fax.title')}>
			<SettingRow
				id="fax-detect-new-numbers"
				label={t('settings.fax.detect_new_numbers')}
				help={t('settings.fax.detect_new_numbers_help')}
				changed={draft.isChanged('detect_new_numbers')}
			>
				{#snippet control(f)}<Select
						id={f.id}
						describedby={f.describedby}
						width="host"
						options={newNumberOptions}
						value={draft.values.detect_new_numbers}
						onchange={(e) => {
							const v = e.currentTarget.value;
							draft.set('detect_new_numbers', v === 'direct' || v === 'off' ? v : 'all');
						}}
					/>{/snippet}
			</SettingRow>
			<SettingRow
				id="fax-forward"
				label={t('settings.fax.forward')}
				help={t('settings.fax.forward_help')}
				changed={draft.isChanged('forward')}
			>
				{#snippet control(f)}<Select
						id={f.id}
						describedby={f.describedby}
						width="host"
						options={forwardOptions}
						value={draft.values.forward}
						onchange={(e) => {
							const v = e.currentTarget.value;
							draft.set('forward', v === 'domains' || v === 'off' ? v : 'any');
						}}
					/>{/snippet}
			</SettingRow>
			{#if draft.values.forward === 'domains'}
				<SettingRow
					id="fax-forward-domains"
					label={t('settings.fax.forward_domain_list')}
					help={t('settings.fax.forward_domain_list_help')}
					changed={draft.isChanged('forward_domains')}
					error={domainsError}
				>
					{#snippet control(f)}<Textarea
							id={f.id}
							describedby={f.describedby}
							rows={3}
							spellcheck={false}
							placeholder={t('settings.fax.forward_domain_placeholder')}
							value={draft.values.forward_domains}
							oninput={(e) => draft.set('forward_domains', e.currentTarget.value)}
						/>{/snippet}
				</SettingRow>
			{/if}
			<SettingRow
				id="fax-retention-days"
				label={t('settings.fax.retention_days')}
				help={t('settings.fax.retention_days_help')}
				changed={draft.isChanged('retention_days')}
				error={range('retention_days', 0, 3650)}
			>
				{#snippet control(f)}{@render number('retention_days', 0, 3650, f)}{/snippet}
			</SettingRow>
			<SettingRow
				id="fax-cover-template"
				label={t('settings.fax.cover_template')}
				help={t('settings.fax.cover_template_help', {
					placeholders: formatWords(placeholders.map((p) => `{${p}}`))
				})}
				changed={draft.isChanged('cover_template')}
			>
				{#snippet control(f)}<Textarea
						id={f.id}
						describedby={f.describedby}
						rows={8}
						maxlength={2000}
						value={draft.values.cover_template}
						oninput={(e) => draft.set('cover_template', e.currentTarget.value)}
					/>{/snippet}
			</SettingRow>
		</SettingsGroup>

		<PrintersGroup />

		{#if canArchive}
			<SettingsGroup
				id="fax-archive"
				title={t('voicemail.srv_archive_title')}
				consequence={t('voicemail.srv_hourly')}
			>
				{#if faxSaved?.archive.failed}
					<FormStatus
						tone="error"
						message={t('voicemail.srv_archive_failed', { error: faxSaved.archive.last_error })}
					/>
				{/if}
				{#if faxSaved?.archive.copies_not_removed}
					<FormStatus
						tone="error"
						message={t('settings.fax.archive_copies_stay', {
							count: faxSaved.archive.copies_not_removed,
							error: faxSaved.archive.removal_error
						})}
					/>
				{/if}
				<SettingRow
					id="fax-archive-target"
					label={t('voicemail.srv_archive_target')}
					help={targets.length ? undefined : t('voicemail.srv_archive_no_targets')}
					changed={draft.isChanged('archive_target_id')}
				>
					{#snippet control(f)}<Select
							id={f.id}
							describedby={f.describedby}
							width="medium"
							options={targetOptions}
							value={draft.values.archive_target_id}
							onchange={(e) => draft.set('archive_target_id', e.currentTarget.value)}
						/>{/snippet}
				</SettingRow>
				{#if draft.values.archive_target_id}
					<SettingRow
						id="fax-archive-after"
						label={t('voicemail.srv_archive_after')}
						help={t('settings.fax.archive_after_help')}
						changed={draft.isChanged('archive_after_days')}
						error={range('archive_after_days', 0, 3650)}
					>
						{#snippet control(f)}{@render number('archive_after_days', 0, 3650, f)}{/snippet}
					</SettingRow>
					<SettingRow
						id="fax-archive-keep"
						label={t('settings.fax.archive_keep')}
						help={t('settings.fax.archive_keep_help')}
						checked={draft.values.archive_keep}
						changed={draft.isChanged('archive_keep')}
						onchange={(on) => draft.set('archive_keep', on)}
					/>
				{/if}
			</SettingsGroup>
		{/if}

		{#if mailSaved}
			<SettingsMore
				id="fax-mail-more"
				title={t('settings.fax.mail_title')}
				meta={draft.values.mail_enabled ? t('common.on') : t('common.off')}
			>
				<SettingsGroup
					id="fax-mail-group"
					title={t('settings.fax.mail_box_title')}
					description={t('settings.fax.mail_desc')}
					consequence={t('settings.applies_now')}
				>
					<SettingRow
						id="fax-mail-enabled"
						label={t('settings.fax.mail_enabled')}
						help={t('settings.fax.mail_enabled_help')}
						checked={draft.values.mail_enabled}
						onchange={(on) => draft.set('mail_enabled', on)}
						changed={draft.isChanged('mail_enabled')}
					/>
					{@render text(
						'mail_address',
						'fax-mail-address',
						'settings.fax.mail_address',
						'settings.fax.mail_address_help',
						'email'
					)}
					<SettingRow
						id="fax-mail-number-in"
						label={t('settings.fax.mail_number_in')}
						changed={draft.isChanged('mail_number_in')}
					>
						{#snippet control(f)}<Select
								id={f.id}
								describedby={f.describedby}
								width="host"
								options={numberInOptions}
								value={draft.values.mail_number_in}
								onchange={(e) =>
									draft.set('mail_number_in', e.currentTarget.value === 'subject' ? 'subject' : 'address')}
							/>{/snippet}
					</SettingRow>
					{@render text(
						'mail_host',
						'fax-mail-host',
						'settings.fax.mail_host',
						'settings.fax.mail_host_help',
						'text'
					)}
					<SettingRow
						id="fax-mail-security"
						label={t('settings.fax.mail_security')}
						changed={draft.isChanged('mail_security')}
					>
						{#snippet control(f)}<Select
								id={f.id}
								describedby={f.describedby}
								width="medium"
								options={securityOptions}
								value={draft.values.mail_security}
								onchange={(e) => {
									const next = e.currentTarget.value === 'starttls' ? 'starttls' : 'tls';
									if (Number(draft.values.mail_port) === MAIL_PORT[draft.values.mail_security])
										draft.set('mail_port', MAIL_PORT[next]);
									draft.set('mail_security', next);
								}}
							/>{/snippet}
					</SettingRow>
					<SettingRow
						id="fax-mail-port"
						label={t('settings.fax.mail_port')}
						changed={draft.isChanged('mail_port')}
						error={range('mail_port', 1, 65535)}
					>
						{#snippet control(f)}{@render number('mail_port', 1, 65535, f)}{/snippet}
					</SettingRow>
					{@render text('mail_username', 'fax-mail-username', 'settings.fax.mail_username', '', 'text')}
					<SettingRow
						id="fax-mail-password"
						label={t('settings.fax.mail_password')}
						help={mailSaved.password_set ? t('settings.fax.mail_password_stored') : ''}
						changed={draft.isChanged('mail_password')}
						error={passwordNeeded ? t('settings.fax.mail_password_needed') : ''}
					>
						{#snippet control(f)}<Input
								id={f.id}
								describedby={f.describedby}
								invalid={f.invalid}
								type="password"
								autocomplete="new-password"
								value={draft.values.mail_password}
								oninput={(e) => draft.set('mail_password', e.currentTarget.value)}
							/>{/snippet}
					</SettingRow>
					{@render text('mail_folder', 'fax-mail-folder', 'settings.fax.mail_folder', '', 'text')}
					{@render text(
						'mail_authserv_id',
						'fax-mail-authserv-id',
						'settings.fax.mail_authserv_id',
						'settings.fax.mail_authserv_id_help',
						'text'
					)}
					<SettingRow
						id="fax-mail-secrets"
						label={t('settings.fax.mail_secrets')}
						help={t('settings.fax.mail_secrets_help')}
						checked={draft.values.mail_secrets}
						onchange={(on) => draft.set('mail_secrets', on)}
						changed={draft.isChanged('mail_secrets')}
					/>
					<SettingRow
						id="fax-mail-cover"
						label={t('settings.fax.mail_cover')}
						help={t('settings.fax.mail_cover_help')}
						checked={draft.values.mail_cover}
						onchange={(on) => draft.set('mail_cover', on)}
						changed={draft.isChanged('mail_cover')}
					/>
					<SettingRow
						id="fax-mail-max-per-hour"
						label={t('settings.fax.mail_max_per_hour')}
						help={t('settings.fax.mail_max_per_hour_help')}
						changed={draft.isChanged('mail_max_per_hour')}
						error={range('mail_max_per_hour', 1, 500)}
					>
						{#snippet control(f)}{@render number('mail_max_per_hour', 1, 500, f)}{/snippet}
					</SettingRow>
					<SettingRow
						id="fax-mail-poll-seconds"
						label={t('settings.fax.mail_poll_seconds')}
						changed={draft.isChanged('mail_poll_seconds')}
						error={range('mail_poll_seconds', 15, 3600)}
					>
						{#snippet control(f)}{@render number('mail_poll_seconds', 15, 3600, f)}{/snippet}
					</SettingRow>
					<SettingRow
						id="fax-mail-delete"
						label={t('settings.fax.mail_delete')}
						help={t('settings.fax.mail_delete_help')}
						checked={draft.values.mail_delete}
						onchange={(on) => draft.set('mail_delete', on)}
						changed={draft.isChanged('mail_delete')}
					/>
				</SettingsGroup>

				<section class="section fax-mail-check" id="fax-mail-check" aria-labelledby="fax-mail-check-title">
					<h3 id="fax-mail-check-title">{t('settings.fax.mail_check_title')}</h3>
					<p class="note">
						{#if mailSaved.last_poll_at}
							{t('settings.fax.mail_last_poll')} <Time value={mailSaved.last_poll_at} />
						{:else}
							{t('settings.fax.mail_never_polled')}
						{/if}
					</p>
					{#if mailSaved.last_error}
						<p class="note last-error">{t(`api_errors.${mailSaved.last_error}`)}</p>
					{/if}
					<div class="controls">
						<Button busy={checkBusy} disabled={!mailSaved.password_set} onclick={() => void checkMailbox()}
							>{t('settings.fax.mail_check')}</Button
						>
					</div>
					<FormStatus message={checkLine.message} tone={checkLine.tone} />
				</section>
			</SettingsMore>
		{/if}

		<SettingsMore
			id="fax-more"
			title={t('settings.fax.advanced')}
			meta={advancedChanged.length
				? t('settings.fax.advanced_changed', { settings: formatWords(advancedChanged) })
				: ''}
		>
			<SettingsGroup
				id="fax-transfer-group"
				title={t('settings.fax.transfer_title')}
				consequence={t('settings.fax.next_fax')}
			>
				<SettingRow
					id="fax-ecm"
					label={t('settings.fax.ecm')}
					help={t('settings.fax.ecm_help')}
					checked={draft.values.ecm}
					onchange={(on) => draft.set('ecm', on)}
					changed={draft.isChanged('ecm')}
				/>
				<SettingRow
					id="fax-t38"
					label={t('settings.fax.t38')}
					help={t('settings.fax.t38_help')}
					checked={draft.values.t38}
					onchange={(on) => draft.set('t38', on)}
					changed={draft.isChanged('t38')}
				/>
				<SettingRow
					id="fax-adapter-t38"
					label={t('settings.fax.adapter_t38')}
					checked={draft.values.adapter_t38}
					onchange={(on) => draft.set('adapter_t38', on)}
					changed={draft.isChanged('adapter_t38')}
				/>
				<SettingRow
					id="fax-min-rate"
					label={t('settings.fax.min_rate')}
					changed={draft.isChanged('min_rate_bps')}
					error={rateError}
				>
					{#snippet control(f)}<Select
							id={f.id}
							describedby={f.describedby}
							width="medium"
							options={rateOptions}
							value={draft.values.min_rate_bps}
							onchange={(e) => draft.set('min_rate_bps', Number(e.currentTarget.value))}
						/>{/snippet}
				</SettingRow>
				<SettingRow
					id="fax-max-rate"
					label={t('settings.fax.max_rate')}
					help={t('settings.fax.max_rate_help')}
					changed={draft.isChanged('max_rate_bps')}
				>
					{#snippet control(f)}<Select
							id={f.id}
							describedby={f.describedby}
							width="medium"
							options={rateOptions}
							value={draft.values.max_rate_bps}
							onchange={(e) => draft.set('max_rate_bps', Number(e.currentTarget.value))}
						/>{/snippet}
				</SettingRow>
			</SettingsGroup>

			<SettingsGroup
				id="fax-sending-group"
				title={t('settings.fax.sending_title')}
				consequence={t('settings.fax.next_fax')}
			>
				<SettingRow
					id="fax-resolution"
					label={t('settings.fax.resolution')}
					help={t('settings.fax.resolution_help')}
					changed={draft.isChanged('resolution')}
				>
					{#snippet control(f)}<Select
							id={f.id}
							describedby={f.describedby}
							width="host"
							options={resolutionOptions}
							value={draft.values.resolution}
							onchange={(e) =>
								draft.set('resolution', e.currentTarget.value === 'normal' ? 'normal' : 'fine')}
						/>{/snippet}
				</SettingRow>
				<SettingRow
					id="fax-attempts"
					label={t('settings.fax.attempts')}
					changed={draft.isChanged('attempts')}
					error={range('attempts', 1, 10)}
				>
					{#snippet control(f)}{@render number('attempts', 1, 10, f)}{/snippet}
				</SettingRow>
				<SettingRow
					id="fax-retry-minutes"
					label={t('settings.fax.retry_minutes')}
					changed={draft.isChanged('retry_minutes')}
					error={range('retry_minutes', 1, 1440)}
				>
					{#snippet control(f)}{@render number('retry_minutes', 1, 1440, f)}{/snippet}
				</SettingRow>
				<SettingRow
					id="fax-max-upload"
					label={t('settings.fax.max_upload')}
					changed={draft.isChanged('max_upload_mb')}
					error={range('max_upload_mb', 1, 50)}
				>
					{#snippet control(f)}{@render number('max_upload_mb', 1, 50, f)}{/snippet}
				</SettingRow>
				<SettingRow
					id="fax-max-pages"
					label={t('settings.fax.max_pages')}
					changed={draft.isChanged('max_pages')}
					error={range('max_pages', 1, 200)}
				>
					{#snippet control(f)}{@render number('max_pages', 1, 200, f)}{/snippet}
				</SettingRow>
			</SettingsGroup>

			<SettingsGroup id="fax-limits-group" title={t('settings.fax.limits_title')}>
				<SettingRow
					id="fax-detect-seconds"
					label={t('settings.fax.detect_seconds')}
					help={t('settings.fax.detect_seconds_help')}
					changed={draft.isChanged('detect_seconds')}
					error={range('detect_seconds', 2, 15)}
				>
					{#snippet control(f)}{@render number('detect_seconds', 2, 15, f)}{/snippet}
				</SettingRow>
				<SettingRow
					id="fax-max-faxes-per-10-minutes"
					label={t('settings.fax.max_faxes_per_10_minutes')}
					help={t('settings.fax.max_faxes_per_10_minutes_help')}
					changed={draft.isChanged('max_faxes_per_10_minutes')}
					error={range('max_faxes_per_10_minutes', 1, 1000)}
				>
					{#snippet control(f)}{@render number('max_faxes_per_10_minutes', 1, 1000, f)}{/snippet}
				</SettingRow>
				<SettingRow
					id="fax-forward-addresses"
					label={t('settings.fax.forward_addresses')}
					changed={draft.isChanged('forward_addresses')}
					error={range('forward_addresses', 1, 20)}
				>
					{#snippet control(f)}{@render number('forward_addresses', 1, 20, f)}{/snippet}
				</SettingRow>
				<SettingRow
					id="fax-forwards-per-hour"
					label={t('settings.fax.forwards_per_hour')}
					help={t('settings.fax.forwards_per_hour_help')}
					changed={draft.isChanged('forwards_per_hour')}
					error={range('forwards_per_hour', 1, 1000)}
				>
					{#snippet control(f)}{@render number('forwards_per_hour', 1, 1000, f)}{/snippet}
				</SettingRow>
			</SettingsGroup>
		</SettingsMore>
		{#snippet bar()}<ChangesBar {draft} onsave={save} />{/snippet}
	</SettingsBody>
	<StepUpHost />
{/if}

<style>
	.note {
		margin: 0;
		color: var(--text-muted);
		max-width: var(--measure);
	}
	.last-error {
		color: var(--danger);
	}
	.fax-mail-check {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.controls {
		display: flex;
		gap: var(--space-2);
	}
</style>
