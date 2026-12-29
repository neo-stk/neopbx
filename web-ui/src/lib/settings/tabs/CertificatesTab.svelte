<!--
  Settings › Certificates (server.config): the certificate HTTPS and SIP
  over TLS use, where it comes from (Let's Encrypt or another ACME
  directory, an upload, files on the server, a self-signed one), the host
  name it is for, and SIP over TLS (GET, PATCH /api/certificates/settings,
  POST /api/certificates/source; docs/certificates.md).

  The settings are one form with one save; it asks for the password again
  (step-up), sends the settings first and then the source. Ordering,
  uploading and a new self-signed certificate are actions of their own,
  each with its answer next to its button. While an ACME order runs, the
  page asks the server again every two seconds. No answer holds a key.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		SOURCES,
		getCertificates,
		newSelfSigned,
		orderCertificate,
		saveCertificateSettings,
		setCertificateSource,
		useWaitingCertificate,
		type CertificateStatus
	} from '#lib/api/certificates.ts';
	import { formatDate, formatDateTime, formatNumber, formatWords } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { StepUpCancelled, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { poll } from '#lib/state/live.ts';
	import { link } from '#lib/nav.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import Facts, { type Fact } from '#lib/ui/Facts.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Select from '#lib/ui/Select.svelte';
	import ShowWhen from '#lib/ui/ShowWhen.svelte';
	import States from '#lib/ui/States.svelte';
	import Status from '#lib/ui/Status.svelte';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';
	import ChangesBar from '#lib/ui/settings/ChangesBar.svelte';
	import SettingRow from '#lib/ui/settings/SettingRow.svelte';
	import SettingsBody from '#lib/ui/settings/SettingsBody.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import SettingsMore from '#lib/settings/SettingsMore.svelte';
	import { SettingsDraft, saveAndConfirm } from '#lib/ui/settings/draft.svelte.ts';
	import UploadDialog from './UploadCertificateDialog.svelte';
	import {
		SOURCE_HELP,
		SOURCE_LABEL,
		WAIT_REASON,
		acmeBlocker,
		acmeLine,
		certificateState,
		checkDirectory,
		checkHost,
		checkPath,
		keepPolling,
		sourceState,
		toChange,
		toValues,
		type CertValues
	} from './certificates.ts';

	const DIRECTORY_LABEL = {
		letsencrypt: 'certs.directory_letsencrypt',
		'letsencrypt-staging': 'certs.directory_staging',
		custom: 'certs.directory_custom'
	} as const;
	const CHALLENGE_LABEL = {
		auto: 'certs.challenge_auto',
		'http-01': 'certs.challenge_http',
		'tls-alpn-01': 'certs.challenge_tls_alpn'
	} as const;

	const draft = new SettingsDraft<CertValues>(toValues(null), {
		source: { label: t('certs.source'), format: (v) => t(SOURCE_LABEL[v as CertValues['source']]) },
		public_host: { label: t('certs.public_host') },
		acme_email: { label: t('certs.acme_email') },
		acme_directory: {
			label: t('certs.acme_directory'),
			format: (v) => t(DIRECTORY_LABEL[v as CertValues['acme_directory']])
		},
		acme_url: { label: t('certs.acme_url') },
		acme_challenge: {
			label: t('certs.acme_challenge'),
			format: (v) => t(CHALLENGE_LABEL[v as CertValues['acme_challenge']])
		},
		cert_file: { label: t('certs.cert_file') },
		key_file: { label: t('certs.key_file') },
		warn_days: {
			label: t('certs.warn_days'),
			format: (v) => tn('settings.days_one', 'settings.days_other', Number(v))
		},
		sip_tls: { label: t('certs.sip_tls') }
	});
	$effect(() => draft.track());

	let current = $state.raw<CertificateStatus | null>(null);
	let error = $state<string | null>(null);
	let uploading = $state(false);
	let action = $state<{
		where: 'acme' | 'self_signed' | 'upload' | 'waits';
		text: string;
		tone: 'ok' | 'error' | 'neutral';
	} | null>(null);
	let busy = $state<'' | 'order' | 'self_signed' | 'use_now'>('');

	function message(err: unknown): string {
		return err instanceof Error && err.message ? err.message : t('certs.failed');
	}

	async function load() {
		try {
			current = await getCertificates();
			draft.load(toValues(current));
			error = null;
		} catch (err) {
			error = message(err);
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	// While an order runs, ask again every two seconds; the draft keeps
	// what the person typed.
	$effect(() => {
		if (!keepPolling(current)) return;
		return poll(
			async () => {
				current = await getCertificates();
				if (!keepPolling(current) && action?.where === 'acme') {
					action = current.acme.last_error_code
						? { where: 'acme', text: current.acme.last_error ?? t('certs.failed'), tone: 'error' }
						: { where: 'acme', text: inUse(current, t('certs.ordered')), tone: 'ok' };
				}
			},
			{ every: 2000, immediate: false }
		);
	});

	const hostError = $derived(draft.values.public_host ? checkHost(draft.values.public_host) : '');
	const certFileError = $derived(checkPath(draft.values.cert_file));
	const keyFileError = $derived(checkPath(draft.values.key_file));
	const directoryError = $derived(checkDirectory(draft.values));
	const invalid = $derived(!!(hostError || certFileError || keyFileError || directoryError));

	async function save() {
		await saveAndConfirm(draft, async (changes) => {
			if (invalid) throw new Error(t('certs.fix_fields'));
			const change = toChange(
				draft.values,
				changes.map((c) => c.field)
			);
			let s = current;
			const settings = change.settings;
			if (settings) s = await withStepUp(() => saveCertificateSettings(settings));
			const source = change.source;
			if (source) s = await withStepUp(() => setCertificateSource(source));
			if (s) {
				current = s;
				draft.load(toValues(s));
			}
		});
	}

	async function order(force: boolean) {
		busy = 'order';
		action = { where: 'acme', text: t('certs.acme_ordering'), tone: 'neutral' };
		try {
			current = await withStepUp(() => orderCertificate(force));
		} catch (err) {
			action = err instanceof StepUpCancelled ? null : { where: 'acme', text: message(err), tone: 'error' };
		} finally {
			busy = '';
		}
	}

	async function renewSelfSigned() {
		const ok = await confirm({
			title: t('certs.self_signed_confirm_title'),
			message: t('certs.self_signed_confirm'),
			confirmLabel: t('certs.self_signed_new')
		});
		if (!ok) return;
		busy = 'self_signed';
		try {
			current = await withStepUp(() => newSelfSigned());
			action = { where: 'self_signed', text: inUse(current, t('certs.self_signed_done')), tone: 'ok' };
		} catch (err) {
			action =
				err instanceof StepUpCancelled ? null : { where: 'self_signed', text: message(err), tone: 'error' };
		} finally {
			busy = '';
		}
	}

	// A new certificate that waits for phones is not in use yet
	function inUse(s: CertificateStatus, done: string): string {
		return s.warning === 'waits_for_phones' && s.warning_text ? s.warning_text : done;
	}

	async function useNow() {
		const ok = await confirm({
			title: t('certs.use_now_title'),
			message: t('certs.use_now_confirm'),
			confirmLabel: t('certs.use_now')
		});
		if (!ok) return;
		busy = 'use_now';
		action = null;
		try {
			current = await withStepUp(() => useWaitingCertificate());
		} catch (err) {
			action = err instanceof StepUpCancelled ? null : { where: 'waits', text: message(err), tone: 'error' };
		} finally {
			busy = '';
		}
	}

	function uploaded(s: CertificateStatus) {
		current = s;
		draft.load(toValues(s));
		action = { where: 'upload', text: inUse(s, t('certs.uploaded')), tone: 'ok' };
	}

	function errorText(err: unknown): string {
		return err instanceof ApiError ? err.message : message(err);
	}

	const certState = $derived(current ? certificateState(current) : null);
	const line = $derived(current ? acmeLine(current.acme) : null);
	const blocker = $derived(current ? acmeBlocker(current, draft.values) : '');
	const acmeCert = $derived(current ? sourceState(current, 'acme') : null);

	function facts(s: CertificateStatus): Fact[] {
		const a = s.active;
		if (!a) return [];
		return [
			{ label: t('certs.names'), value: joinParts(a.names) },
			{ label: t('certs.issuer'), value: a.issuer },
			{
				label: t('certs.valid_until'),
				value: t('certs.valid_until_value', {
					date: formatDate(a.not_after),
					days: tn('settings.days_one', 'settings.days_other', a.days_left)
				})
			},
			{ label: t('certs.in_use_from'), value: s.active_source ? t(SOURCE_LABEL[s.active_source]) : '' },
			{ label: t('certs.key_type'), value: a.key_type },
			{ label: t('certs.fingerprint'), value: fingerprint }
		];
	}
</script>

{#snippet fingerprint()}
	<ValueCopy value={current?.active?.fingerprint_sha256} label={t('certs.fingerprint')} />
{/snippet}

{#snippet sourceLine(src: (typeof SOURCES)[number])}
	{@const st = current ? sourceState(current, src) : null}
	{#if st?.error}
		<p class="source-line is-error" id="cert-{src}-state">{st.error} {st.detail ?? ''}</p>
	{:else if st?.certificate}
		<p class="source-line" id="cert-{src}-state">
			{t('certs.source_has', {
				names: formatWords(st.certificate.names),
				date: formatDate(st.certificate.not_after)
			})}
		</p>
	{:else}
		<p class="source-line" id="cert-{src}-state">{t('certs.source_empty')}</p>
	{/if}
{/snippet}

{#if error}
	<States kind="error" message={error} onretry={() => void load()} />
{:else if !current}
	<States kind="loading" />
{:else}
	<SettingsBody>
		<SettingsGroup id="certificate-in-use" title={t('certs.in_use')} description={t('certs.in_use_desc')}>
			<div class="in-use">
				{#if certState}<p class="state"><Status tone={certState.tone} label={t(certState.label)} /></p>{/if}
				{#if current.warning_text}<Notice tone="warning" message={current.warning_text} />{/if}
				{#if current.active}
					<Facts items={facts(current)} label={t('certs.in_use')} />
				{/if}
			</div>
		</SettingsGroup>

		{#if current.waits}
			{@const waits = current.waits}
			<SettingsGroup
				id="certificate-next"
				title={tn('certs.waits_one', 'certs.waits_other', waits.phones_total)}
			>
				<div class="source-actions">
					<p class="source-line">{t('certs.waits_since', { date: formatDateTime(waits.since) })}</p>
					<p class="source-line">{t('certs.waits_latest', { date: formatDateTime(waits.latest_at) })}</p>
				</div>
				<ul class="phones">
					{#each waits.phones as p (p.id)}
						<li>
							<a href={link(`/admin/devices/phones/${encodeURIComponent(p.id)}`)}
								>{[p.extension_number, p.extension_name].filter(Boolean).join(' ') || p.model}</a
							>
							<span>{p.model}</span>
							<span>{t(WAIT_REASON[p.reason])}</span>
							<span
								>{p.last_fetch_at
									? t('certs.waits_fetched', { date: formatDate(p.last_fetch_at) })
									: ''}</span
							>
						</li>
					{/each}
					{#if waits.phones_total > waits.phones.length && waits.phones.length > 0}
						<li>
							{t('certs.waits_more', { count: formatNumber(waits.phones_total - waits.phones.length) })}
						</li>
					{/if}
				</ul>
				<div class="source-actions">
					<div class="buttons">
						<Button busy={busy === 'use_now'} onclick={() => void useNow()}>{t('certs.use_now_ask')}</Button>
					</div>
					{#if action?.where === 'waits'}<FormStatus message={action.text} tone={action.tone} />{/if}
				</div>
			</SettingsGroup>
		{/if}

		<SettingsGroup
			id="certificate-host"
			title={t('certs.host_title')}
			description={t('certs.host_desc')}
			consequence={t('settings.applies_now')}
		>
			<SettingRow
				id="cert-public-host"
				label={t('certs.public_host')}
				help={t('certs.public_host_help')}
				keyName="NEOPBX_PUBLIC_HOST"
				changed={draft.isChanged('public_host')}
				error={hostError ? t(hostError) : ''}
				needs={session.isOwner ? [] : [{ text: t('api_errors.owner_only_setting') }]}
			>
				{#snippet control(f)}
					<Input
						id={f.id}
						describedby={f.describedby}
						disabled={!session.isOwner}
						invalid={f.invalid}
						width="host"
						autocomplete="off"
						spellcheck={false}
						value={draft.values.public_host}
						oninput={(e) => draft.set('public_host', e.currentTarget.value)}
					/>
				{/snippet}
			</SettingRow>
			<SettingRow
				id="cert-warn-days"
				label={t('certs.warn_days')}
				help={t('certs.warn_days_help')}
				keyName="NEOPBX_CERT_WARN_DAYS"
				changed={draft.isChanged('warn_days')}
			>
				{#snippet control(f)}
					<Input
						id={f.id}
						describedby={f.describedby}
						type="number"
						width="short"
						min={0}
						max={365}
						value={draft.values.warn_days}
						oninput={(e) => draft.set('warn_days', Number(e.currentTarget.value))}
					/>
				{/snippet}
			</SettingRow>
		</SettingsGroup>

		<SettingsGroup
			id="certificate-source"
			title={t('certs.source_title')}
			description={t('certs.source_desc')}
			consequence={t('settings.applies_now')}
		>
			<SettingRow
				id="cert-source"
				label={t('certs.source')}
				help={t('certs.source_help')}
				keyName="NEOPBX_CERT_SOURCE"
				group
				changed={draft.isChanged('source')}
			>
				{#snippet control(f)}
					<ChoiceList
						labelledby={f.labelledby}
						describedby={f.describedby}
						name="cert-source"
						value={draft.values.source}
						choices={SOURCES.map((s) => ({
							value: s,
							id: s === 'acme' ? f.id : undefined,
							title: t(SOURCE_LABEL[s]),
							description: t(SOURCE_HELP[s]),
							controls: `cert-${s}-fields`
						}))}
						onchange={(v) => draft.set('source', v)}
					/>
				{/snippet}
			</SettingRow>

			<ShowWhen id="cert-acme-fields" when={draft.values.source === 'acme'}>
				<SettingRow
					id="cert-acme-email"
					label={t('certs.acme_email')}
					help={t('certs.acme_email_help')}
					keyName="NEOPBX_ACME_EMAIL"
					changed={draft.isChanged('acme_email')}
				>
					{#snippet control(f)}
						<Input
							id={f.id}
							describedby={f.describedby}
							type="email"
							width="host"
							autocomplete="email"
							value={draft.values.acme_email}
							oninput={(e) => draft.set('acme_email', e.currentTarget.value)}
						/>
					{/snippet}
				</SettingRow>
				<SettingRow
					id="cert-acme-directory"
					label={t('certs.acme_directory')}
					help={t('certs.acme_directory_help')}
					keyName="NEOPBX_ACME_DIRECTORY"
					changed={draft.isChanged('acme_directory') || draft.isChanged('acme_url')}
					error={directoryError ? t(directoryError) : ''}
				>
					{#snippet control(f)}
						<div class="stack">
							<Select
								id={f.id}
								describedby={f.describedby}
								width="host"
								value={draft.values.acme_directory}
								options={(['letsencrypt', 'letsencrypt-staging', 'custom'] as const).map((d) => ({
									value: d,
									label: t(DIRECTORY_LABEL[d])
								}))}
								onchange={(e) =>
									draft.set('acme_directory', e.currentTarget.value as CertValues['acme_directory'])}
							/>
							{#if draft.values.acme_directory === 'custom'}
								<Input
									id="cert-acme-url"
									aria-label={t('certs.acme_url')}
									invalid={f.invalid}
									type="url"
									width="host"
									value={draft.values.acme_url}
									oninput={(e) => draft.set('acme_url', e.currentTarget.value)}
								/>
							{/if}
						</div>
					{/snippet}
				</SettingRow>
				<SettingRow
					id="cert-acme-challenge"
					label={t('certs.acme_challenge')}
					keyName="NEOPBX_ACME_CHALLENGE"
					changed={draft.isChanged('acme_challenge')}
				>
					{#snippet control(f)}
						<Select
							id={f.id}
							describedby={f.describedby}
							width="host"
							value={draft.values.acme_challenge}
							options={(['auto', 'http-01', 'tls-alpn-01'] as const).map((c) => ({
								value: c,
								label: t(CHALLENGE_LABEL[c])
							}))}
							onchange={(e) =>
								draft.set('acme_challenge', e.currentTarget.value as CertValues['acme_challenge'])}
						/>
					{/snippet}
				</SettingRow>
				<div class="source-actions" id="cert-acme-order">
					{#if line}
						<p class="source-line">
							{t(line.key, {
								date: line.at ? formatDateTime(line.at) : '',
								reason: line.reason ?? ''
							})}
						</p>
					{/if}
					{#if blocker}<p class="source-line">{t(blocker)}</p>{/if}
					<div class="buttons">
						{#if acmeCert?.certificate}
							<Button
								icon="refresh"
								busy={busy === 'order'}
								disabled={!!blocker || current.acme.ordering || draft.changes.length > 0}
								onclick={() => void order(true)}>{t('certs.renew')}</Button
							>
						{:else}
							<Button
								icon="refresh"
								busy={busy === 'order'}
								disabled={!!blocker || current.acme.ordering || draft.changes.length > 0}
								onclick={() => void order(false)}>{t('certs.order')}</Button
							>
						{/if}
					</div>
					{#if draft.changes.length > 0 && !blocker}<p class="source-line">{t('certs.save_first')}</p>{/if}
					{#if action?.where === 'acme'}<FormStatus message={action.text} tone={action.tone} />{/if}
				</div>
			</ShowWhen>

			<ShowWhen id="cert-uploaded-fields" when={draft.values.source === 'uploaded'}>
				<div class="source-actions">
					{@render sourceLine('uploaded')}
					<div class="buttons">
						<Button icon="upload" onclick={() => (uploading = true)}>{t('certs.upload')}</Button>
					</div>
					{#if action?.where === 'upload'}<FormStatus message={action.text} tone={action.tone} />{/if}
				</div>
			</ShowWhen>

			<ShowWhen id="cert-files-fields" when={draft.values.source === 'files'}>
				<SettingRow
					id="cert-cert-file"
					label={t('certs.cert_file')}
					help={t('certs.cert_file_help')}
					keyName="NEOPBX_CERT_FILE"
					changed={draft.isChanged('cert_file')}
					error={certFileError ? t(certFileError) : ''}
				>
					{#snippet control(f)}
						<Input
							id={f.id}
							describedby={f.describedby}
							invalid={f.invalid}
							width="host"
							spellcheck={false}
							value={draft.values.cert_file}
							oninput={(e) => draft.set('cert_file', e.currentTarget.value)}
						/>
					{/snippet}
				</SettingRow>
				<SettingRow
					id="cert-key-file"
					label={t('certs.key_file')}
					help={t('certs.key_file_help')}
					keyName="NEOPBX_CERT_KEY_FILE"
					changed={draft.isChanged('key_file')}
					error={keyFileError ? t(keyFileError) : ''}
				>
					{#snippet control(f)}
						<Input
							id={f.id}
							describedby={f.describedby}
							invalid={f.invalid}
							width="host"
							spellcheck={false}
							value={draft.values.key_file}
							oninput={(e) => draft.set('key_file', e.currentTarget.value)}
						/>
					{/snippet}
				</SettingRow>
				<div class="source-actions">{@render sourceLine('files')}</div>
			</ShowWhen>

			<ShowWhen id="cert-self_signed-fields" when={draft.values.source === 'self_signed'}>
				<div class="source-actions">
					{@render sourceLine('self_signed')}
					<div class="buttons">
						<Button icon="refresh" busy={busy === 'self_signed'} onclick={() => void renewSelfSigned()}
							>{t('certs.self_signed_new_ask')}</Button
						>
					</div>
					{#if action?.where === 'self_signed'}<FormStatus message={action.text} tone={action.tone} />{/if}
				</div>
			</ShowWhen>
		</SettingsGroup>

		<SettingsMore id="certificates-more" title={t('certs.more')}>
			<SettingsGroup
				id="certificate-use"
				title={t('certs.use_title')}
				description={t('certs.use_desc')}
				consequence={t('certs.use_consequence')}
			>
				<SettingRow
					id="cert-sip-tls"
					label={t('certs.sip_tls')}
					help={t('certs.sip_tls_help', { port: formatNumber(current.sip_tls.port, { useGrouping: false }) })}
					keyName="NEOPBX_SIP_TLS"
					checked={draft.values.sip_tls}
					changed={draft.isChanged('sip_tls')}
					onchange={(on) => draft.set('sip_tls', on)}
				/>
				<div class="source-actions">
					<p class="source-line" id="cert-https-state">
						{current.https.enabled
							? t('certs.https_on', { port: formatNumber(current.https.port, { useGrouping: false }) })
							: t('certs.https_off')}
					</p>
				</div>
			</SettingsGroup>
		</SettingsMore>
		{#snippet bar()}<ChangesBar {draft} onsave={save} />{/snippet}
	</SettingsBody>
	{#if uploading}
		<UploadDialog
			onclose={() => (uploading = false)}
			ondone={(s) => {
				uploading = false;
				uploaded(s);
			}}
			{errorText}
		/>
	{/if}
	<StepUpHost />
{/if}

<style>
	/* Blocks between the rows start where the rows' text starts */
	.in-use,
	.source-actions {
		padding: var(--space-2) var(--row-pad-x);
	}
	.in-use {
		display: grid;
		gap: var(--space-3);
		max-width: calc(var(--measure) + 2 * var(--row-pad-x));
	}
	.state {
		margin: 0;
	}
	.stack {
		display: grid;
		gap: var(--space-2);
	}
	.source-actions {
		display: grid;
		gap: var(--space-2);
	}
	.source-line {
		margin: 0;
		color: var(--text-muted);
		max-width: var(--measure);
		overflow-wrap: anywhere;
	}
	.source-line.is-error {
		color: var(--danger);
	}
	.phones {
		list-style: none;
		margin: 0;
		padding: 0 var(--row-pad-x);
	}
	.phones li {
		display: grid;
		grid-template-columns: 2fr 2fr 4fr max-content;
		gap: var(--space-1) var(--space-3);
		padding: var(--space-2) 0;
		color: var(--text-muted);
	}
	.phones li + li {
		border-top: 1px solid var(--rule);
	}
	@media (max-width: 720px) {
		.phones li {
			grid-template-columns: 1fr;
		}
	}
	.buttons {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
</style>
