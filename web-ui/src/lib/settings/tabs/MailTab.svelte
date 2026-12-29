<!--
  Settings › Mail (server.config, docs/mail.md): the mail server the
  console sends through, the sender, which security notices go out, a test
  mail and the outbox of the mail queue.

  - The password never comes back from the server: the field stays empty
    and says whether one is stored; typing one replaces it.
  - One save for the settings; it asks for the password again (step-up),
    because the settings hold a password. An empty server turns mail off.
  - The test mail goes out at once and the line under it says what the
    mail server answered.
  - The outbox lists the newest mails with their status; a failed one
    says why.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		NOTICES,
		SECURITY,
		getMailSettings,
		listOutbox,
		saveMailSettings,
		sendTestMail,
		type MailSettings,
		type OutboxEntry
	} from '#lib/api/mail.ts';
	import { getAccountSettings } from '#lib/api/accountSettings.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { placeHref } from '#lib/settings/tabs.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import ChangesBar from '#lib/ui/settings/ChangesBar.svelte';
	import SettingRow from '#lib/ui/settings/SettingRow.svelte';
	import SettingsBody from '#lib/ui/settings/SettingsBody.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import SettingsMore from '#lib/settings/SettingsMore.svelte';
	import { SettingsDraft, saveAndConfirm } from '#lib/ui/settings/draft.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import {
		DEFAULT_PORT,
		NOTICE_KEY,
		SECURITY_KEY,
		checkAddress,
		checkPort,
		kindText,
		outboxStatus,
		toChange,
		toValues,
		type MailValues
	} from './mail.ts';

	const draft = new SettingsDraft<MailValues>(toValues(null), {
		host: { label: t('settings.mail.host') },
		port: { label: t('settings.mail.port') },
		security: {
			label: t('settings.mail.security'),
			format: (v) => t(SECURITY_KEY[v as MailValues['security']])
		},
		username: { label: t('settings.mail.username') },
		password: { label: t('settings.mail.password'), format: () => t('settings.mail.password_new') },
		from_address: { label: t('settings.mail.from_address') },
		from_name: { label: t('settings.mail.from_name') },
		new_sign_in: { label: t('settings.mail.notice_new_sign_in') },
		password_changed: { label: t('settings.mail.notice_password_changed') },
		second_factor_changed: { label: t('settings.mail.notice_second_factor_changed') },
		token_created: { label: t('settings.mail.notice_token_created') }
	});
	$effect(() => draft.track());

	/** Password mails go through the mail server, so only an owner changes it */
	const locked = $derived(!session.isOwner);
	let current = $state.raw<MailSettings | null>(null);
	let error = $state<string | null>(null);
	/** Without the console's address, mail holds no links, and the sign-in page offers no new password */
	let noAddress = $state(false);

	async function load() {
		getAccountSettings().then(
			(s) => (noAddress = !s.public_url),
			() => (noAddress = false)
		);
		try {
			current = await getMailSettings();
			draft.load(toValues(current));
			error = null;
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('settings.load_failed');
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	const portError = $derived(checkPort(draft.values.port));
	const fromError = $derived(checkAddress(draft.values.from_address));

	async function save() {
		if (portError || fromError) return;
		await saveAndConfirm(draft, async () => {
			current = await withStepUp(() => saveMailSettings(toChange(draft.values)));
			draft.load(toValues(current));
			void loadOutbox();
		});
	}

	const securityOptions = $derived(SECURITY.map((s) => ({ value: s, label: t(SECURITY_KEY[s]) })));

	// The test mail
	let testTo = $state('');
	let testBusy = $state(false);
	let testLine = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({
		message: '',
		tone: 'neutral'
	});

	async function sendTest(e: SubmitEvent) {
		e.preventDefault();
		if (testBusy) return;
		testBusy = true;
		testLine = { message: '', tone: 'neutral' };
		try {
			const to = await sendTestMail(testTo.trim());
			testLine = { message: t('settings.mail.test_sent', { to }), tone: 'ok' };
			void loadOutbox();
		} catch (err) {
			testLine = { message: failureText(err, t('settings.mail.test_failed')) ?? '', tone: 'error' };
		} finally {
			testBusy = false;
		}
	}

	// The outbox
	const PAGE_SIZE = 20;
	let outbox = $state.raw<OutboxEntry[]>([]);
	let outboxTotal = $state(0);
	let outboxPage = $state(1);
	let outboxLoading = $state(true);
	let outboxError = $state<string | null>(null);
	let generation = 0;

	async function loadOutbox() {
		const mine = ++generation;
		outboxLoading = true;
		try {
			const page = await listOutbox({ limit: PAGE_SIZE, offset: (outboxPage - 1) * PAGE_SIZE });
			if (mine !== generation) return;
			outbox = page.items;
			outboxTotal = page.total;
			outboxError = null;
		} catch (err) {
			if (mine !== generation) return;
			outboxError = err instanceof Error && err.message ? err.message : t('settings.mail.outbox_failed');
		} finally {
			if (mine === generation) outboxLoading = false;
		}
	}

	$effect(() => {
		untrack(() => void loadOutbox());
	});

	const columns = $derived<Column<OutboxEntry>[]>([
		{ id: 'at', label: t('settings.mail.col_time'), cell: atCell, primary: true, class: 'col-nowrap' },
		{ id: 'kind', label: t('settings.mail.col_kind'), cell: kindCell },
		{ id: 'to', label: t('settings.mail.col_to'), cell: toCell },
		{ id: 'status', label: t('settings.mail.col_status'), cell: statusCell, minWidth: '12rem' }
	]);
</script>

{#snippet atCell(e: OutboxEntry)}<Time value={e.created_at} />{/snippet}
{#snippet kindCell(e: OutboxEntry)}{kindText(e.kind, t)}{/snippet}
{#snippet toCell(e: OutboxEntry)}{e.recipient}{/snippet}
{#snippet statusCell(e: OutboxEntry)}
	{@const s = outboxStatus(e)}
	<Status tone={s.tone} label={t(s.key)} />
	{#if e.status !== 'sent' && e.last_error}<span class="cell-sub" dir="auto">{e.last_error}</span>{/if}
{/snippet}

{#if error}
	<States kind="error" message={error} onretry={() => void load()} />
{:else if !current}
	<States kind="loading" />
{:else}
	<SettingsBody>
		{#if current.sink}
			<Notice message={t('settings.mail.sink_note')} />
		{:else if !current.configured}
			<Notice message={t('settings.mail.off_note')} />
		{/if}
		{#if noAddress}
			<p class="no-address">
				{t('settings.public_url_missing', { label: t('auth.forgot_password') })}
				<a href={link(placeHref('general', 'public-url'))}>{t('settings.public_url')}</a>
			</p>
		{/if}
		<SettingsGroup
			id="mail-server-group"
			title={t('settings.mail.server_title')}
			description={t('settings.mail.server_desc')}
			consequence={t('settings.applies_now')}
		>
			{#snippet note()}{#if locked}<Notice message={t('api_errors.owner_only_setting')} />{/if}{/snippet}
			<SettingRow
				id="mail-host"
				label={t('settings.mail.host')}
				help={t('settings.mail.host_help')}
				keyName="mail.smtp.host"
				changed={draft.isChanged('host')}
			>
				{#snippet control(f)}<Input
						id={f.id}
						describedby={f.describedby}
						disabled={locked}
						autocomplete="off"
						spellcheck={false}
						value={draft.values.host}
						oninput={(e) => draft.set('host', e.currentTarget.value)}
					/>{/snippet}
			</SettingRow>
			<SettingRow
				id="mail-security"
				label={t('settings.mail.security')}
				help={t('settings.mail.security_help')}
				keyName="mail.smtp.security"
				changed={draft.isChanged('security')}
			>
				{#snippet control(f)}<Select
						id={f.id}
						describedby={f.describedby}
						disabled={locked}
						options={securityOptions}
						value={draft.values.security}
						onchange={(e) => draft.set('security', e.currentTarget.value as MailValues['security'])}
					/>{/snippet}
			</SettingRow>
			<SettingRow
				id="mail-port"
				label={t('settings.mail.port')}
				help={t('settings.mail.port_help', { port: String(DEFAULT_PORT[draft.values.security]) })}
				keyName="mail.smtp.port"
				changed={draft.isChanged('port')}
				error={portError ? t(portError) : undefined}
			>
				{#snippet control(f)}<Input
						id={f.id}
						describedby={f.describedby}
						disabled={locked}
						inputmode="numeric"
						width="short"
						placeholder={String(DEFAULT_PORT[draft.values.security])}
						invalid={!!portError}
						value={draft.values.port}
						oninput={(e) => draft.set('port', e.currentTarget.value)}
					/>{/snippet}
			</SettingRow>
			<SettingRow
				id="mail-username"
				label={t('settings.mail.username')}
				help={t('settings.mail.username_help')}
				keyName="mail.smtp.username"
				changed={draft.isChanged('username')}
			>
				{#snippet control(f)}<Input
						id={f.id}
						describedby={f.describedby}
						disabled={locked}
						autocomplete="off"
						spellcheck={false}
						value={draft.values.username}
						oninput={(e) => draft.set('username', e.currentTarget.value)}
					/>{/snippet}
			</SettingRow>
			<SettingRow
				id="mail-password"
				label={t('settings.mail.password')}
				help={current.password_set ? t('settings.mail.password_stored') : t('settings.mail.password_help')}
				keyName="mail.smtp.password"
				changed={draft.isChanged('password')}
			>
				{#snippet control(f)}<Input
						id={f.id}
						describedby={f.describedby}
						disabled={locked}
						type="password"
						autocomplete="new-password"
						value={draft.values.password}
						oninput={(e) => draft.set('password', e.currentTarget.value)}
					/>{/snippet}
			</SettingRow>
		</SettingsGroup>

		<SettingsGroup
			id="mail-sender-group"
			title={t('settings.mail.sender_title')}
			description={t('settings.mail.sender_desc')}
		>
			<SettingRow
				id="mail-from-address"
				label={t('settings.mail.from_address')}
				help={t('settings.mail.from_address_help')}
				keyName="mail.smtp.from_address"
				changed={draft.isChanged('from_address')}
				error={fromError ? t(fromError) : undefined}
			>
				{#snippet control(f)}<Input
						id={f.id}
						describedby={f.describedby}
						type="email"
						autocomplete="off"
						invalid={!!fromError}
						value={draft.values.from_address}
						oninput={(e) => draft.set('from_address', e.currentTarget.value)}
					/>{/snippet}
			</SettingRow>
			<SettingRow
				id="mail-from-name"
				label={t('settings.mail.from_name')}
				help={t('settings.mail.from_name_help')}
				keyName="mail.smtp.from_name"
				changed={draft.isChanged('from_name')}
			>
				{#snippet control(f)}<Input
						id={f.id}
						describedby={f.describedby}
						autocomplete="off"
						value={draft.values.from_name}
						oninput={(e) => draft.set('from_name', e.currentTarget.value)}
					/>{/snippet}
			</SettingRow>
		</SettingsGroup>

		<section class="section mail-test" id="mail-test" aria-labelledby="mail-test-title">
			<h3 id="mail-test-title">{t('settings.mail.test_title')}</h3>
			<p class="note">{t('settings.mail.test_desc')}</p>
			<form class="test-form" onsubmit={sendTest} novalidate>
				<Field id="mail-test-to" label={t('settings.mail.test_to')} hint={t('settings.mail.test_to_hint')}>
					{#snippet children(f)}<Input
							{...f}
							type="email"
							autocomplete="email"
							bind:value={testTo}
						/>{/snippet}
				</Field>
				<div class="controls">
					<Button type="submit" icon="send" busy={testBusy} disabled={!current.configured}
						>{t('settings.mail.test_send')}</Button
					>
				</div>
			</form>
			<FormStatus message={testLine.message} tone={testLine.tone} />
		</section>

		<SettingsMore id="mail-more" title={t('settings.mail.more')}>
			<SettingsGroup
				id="mail-notices-group"
				title={t('settings.mail.notices_title')}
				description={t('settings.mail.notices_desc')}
				consequence={t('settings.applies_now')}
			>
				{#each NOTICES as n (n)}
					<SettingRow
						id={`mail-notice-${n}`}
						label={t(NOTICE_KEY[n].label)}
						help={t(NOTICE_KEY[n].help)}
						keyName={`mail.notice.${n}`}
						checked={draft.values[n]}
						changed={draft.isChanged(n)}
						onchange={(on) => draft.set(n, on)}
					/>
				{/each}
			</SettingsGroup>

			<section class="section mail-outbox" id="mail-outbox" aria-labelledby="mail-outbox-title">
				<h3 id="mail-outbox-title">{t('settings.mail.outbox_title')}</h3>
				<p class="note">{t('settings.mail.outbox_desc')}</p>
				<Table
					rows={outbox}
					{columns}
					key={(e) => e.id}
					label={t('settings.mail.outbox_title')}
					loading={outboxLoading && !outbox.length}
					loadingText={t('settings.mail.outbox_loading')}
					error={outboxError}
					onretry={() => void loadOutbox()}
					emptyText={t('settings.mail.outbox_empty')}
				/>
				{#if outboxTotal > PAGE_SIZE}
					<Pagination
						page={outboxPage}
						total={outboxTotal}
						pageSize={PAGE_SIZE}
						label={t('settings.mail.outbox_pages')}
						onchange={(p) => {
							outboxPage = p;
							void loadOutbox();
						}}
					/>
				{/if}
			</section>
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
	.no-address {
		margin: 0;
		max-width: var(--measure);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.mail-test,
	.mail-outbox {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.test-form {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: var(--space-3);
		max-width: var(--measure);
	}
	.test-form :global(.form-group) {
		align-self: stretch;
		margin-bottom: 0;
	}
	.controls {
		display: flex;
		gap: var(--space-2);
	}
	.mail-outbox :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
		white-space: normal;
	}
</style>
