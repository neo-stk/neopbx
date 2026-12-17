<!--
  SMS: the provider and its keys (written only, never shown), the webhook
  address to give the provider for incoming messages and delivery reports,
  and the numbers that take SMS with where their messages go, after how
  many minutes a conversation nobody takes is mailed to the supervisors,
  and the office hours that send new conversations elsewhere while they
  are not open, with an auto reply (docs/chat.md). The provider
  is the server's (a system role, after the password again); the numbers
  belong to departments (chat.edit there).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		createSMSNumber,
		deleteSMSNumber,
		getSMSSettings,
		listSMSNumbers,
		saveSMSSettings,
		updateSMSNumber,
		type ChatSMSNumber,
		type ChatSMSSettings
	} from '#lib/api/chat.ts';
	import { allSchedules, type Schedule } from '#lib/api/schedules.ts';
	import { listDIDs, type Destination } from '#lib/api/trunks.ts';
	import DestinationPicker from '#lib/callrules/DestinationPicker.svelte';
	import { NOTICE_BOUNDS, noticeMinutesValue } from '#lib/chat/logic.ts';
	import { formatDuration, formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import States from '#lib/ui/States.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import Table from '#lib/ui/Table.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';

	let sms = $state.raw<ChatSMSSettings | null>(null);
	let loading = $state(true);
	let loadError = $state('');
	let provider = $state('');
	let apiKey = $state('');
	let signingKey = $state('');
	let busy = $state(false);
	let status = $state('');
	let tone = $state<'ok' | 'error'>('ok');

	let numbers = $state.raw<ChatSMSNumber[]>([]);
	let numbersLoading = $state(true);
	let numbersError = $state('');
	let adding = $state(false);
	let dids = $state.raw<{ value: string; label: string }[]>([]);
	let addDid = $state('');
	let addDest = $state.raw<Destination | null>(null);
	let addBusy = $state(false);
	let addError = $state('');
	let addNotice = $state('0');
	let noticeOf = $state.raw<ChatSMSNumber | null>(null);
	let notice = $state('0');
	let noticeBusy = $state(false);
	let noticeError = $state('');
	const noticeBad = $derived(t('chat.sms.notice_bad', { min: NOTICE_BOUNDS[0], max: NOTICE_BOUNDS[1] }));
	let addSchedule = $state('');
	let addClosed = $state.raw<Destination | null>(null);
	let addReply = $state('');
	let schedules = $state.raw<Schedule[]>([]);
	let hoursOf = $state.raw<ChatSMSNumber | null>(null);
	let hoursSchedule = $state('');
	let hoursClosed = $state.raw<Destination | null>(null);
	let hoursReply = $state('');
	let hoursBusy = $state(false);
	let hoursError = $state('');
	const scheduleOptions = $derived([
		{ value: '', label: t('chat.sms.hours_always') },
		...schedules.map((s) => ({ value: s.id, label: s.name }))
	]);

	const providerOptions = $derived(
		['', ...(sms?.providers ?? [])].map((p) => ({ value: p, label: t(PROVIDER_KEY[p] ?? p) }))
	);
	const webhookUrl = $derived(sms?.webhook_url ?? '');
	const PROVIDER_KEY: Record<string, string> = {
		'': 'chat.sms.provider_none',
		seven: 'chat.sms.provider_seven',
		test: 'chat.sms.provider_test'
	};

	async function load() {
		try {
			sms = await getSMSSettings();
			provider = sms.provider;
			loadError = '';
		} catch (err) {
			loadError = err instanceof Error && err.message ? err.message : t('chat.sms.load_failed');
		} finally {
			loading = false;
		}
	}
	async function loadNumbers() {
		try {
			numbers = (await listSMSNumbers()).items;
			numbersError = '';
		} catch (err) {
			numbersError = err instanceof Error && err.message ? err.message : t('chat.sms.numbers_failed');
		} finally {
			numbersLoading = false;
		}
	}
	$effect(() =>
		untrack(() => {
			void load();
			void loadNumbers();
			// Without officehours.view there are none to pick: numbers stay always open.
			allSchedules().then(
				(list) => (schedules = list),
				() => (schedules = [])
			);
		})
	);

	async function save(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		status = '';
		try {
			sms = await withStepUp(() =>
				saveSMSSettings({
					provider,
					...(apiKey.trim() ? { api_key: apiKey.trim() } : {}),
					...(signingKey.trim() ? { signing_key: signingKey.trim() } : {})
				})
			);
			apiKey = '';
			signingKey = '';
			status = t('chat.sms.saved');
			tone = 'ok';
		} catch (err) {
			const text = failureText(err, t('chat.sms.save_failed'));
			if (text) {
				status = text;
				tone = 'error';
			}
		} finally {
			busy = false;
		}
	}

	async function newAddress() {
		const ok = await confirm({
			title: t('chat.sms.new_address_title'),
			message: t('chat.sms.new_address_text'),
			confirmLabel: t('chat.sms.new_address'),
			danger: true
		});
		if (!ok) return;
		try {
			sms = await withStepUp(() => saveSMSSettings({ new_webhook_token: true }));
			toast.success(t('chat.sms.new_address_done'));
		} catch (err) {
			const text = failureText(err, t('chat.sms.save_failed'));
			if (text) toast.error(text);
		}
	}

	async function openAdd() {
		adding = true;
		addError = '';
		addDid = '';
		addDest = null;
		addNotice = '0';
		addSchedule = '';
		addClosed = null;
		addReply = '';
		try {
			const page = await listDIDs({ limit: 500, offset: 0 });
			const taken = new Set(numbers.map((n) => n.did_id));
			dids = page.items
				.filter((d) => !taken.has(d.id))
				.map((d) => ({
					value: d.id,
					label: d.name ? `${formatPhone(d.number)} ${d.name}` : formatPhone(d.number)
				}));
			addDid = dids[0]?.value ?? '';
		} catch (err) {
			addError = err instanceof Error && err.message ? err.message : t('chat.sms.dids_failed');
		}
	}

	async function add() {
		if (!addDid) return;
		const minutes = noticeMinutesValue(addNotice);
		if (minutes === null) {
			addError = noticeBad;
			return;
		}
		addBusy = true;
		addError = '';
		try {
			const n = await createSMSNumber({
				did_id: addDid,
				destination: addDest ?? undefined,
				supervisor_notice_minutes: minutes,
				...(addSchedule
					? { schedule_id: addSchedule, closed_destination: addClosed, closed_reply: addReply }
					: {})
			});
			numbers = [...numbers, n];
			adding = false;
			toast.success(t('chat.sms.number_added', { number: n.number }));
		} catch (err) {
			addError = err instanceof Error && err.message ? err.message : t('chat.sms.number_failed');
		} finally {
			addBusy = false;
		}
	}

	async function setEnabled(n: ChatSMSNumber, enabled: boolean) {
		try {
			const out = await updateSMSNumber(n.id, { enabled });
			numbers = numbers.map((x) => (x.id === n.id ? out : x));
			toast.success(t(enabled ? 'chat.sms.number_on' : 'chat.sms.number_off', { number: n.number }));
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('chat.sms.number_failed'));
		}
	}

	async function setDestination(n: ChatSMSNumber, destination: Destination | null) {
		if (!destination) return;
		try {
			const out = await updateSMSNumber(n.id, { destination });
			numbers = numbers.map((x) => (x.id === n.id ? out : x));
			toast.success(t('chat.sms.number_saved', { number: n.number }));
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('chat.sms.number_failed'));
		}
	}

	function openNotice(n: ChatSMSNumber) {
		noticeOf = n;
		notice = String(n.supervisor_notice_minutes);
		noticeError = '';
	}

	async function saveNotice() {
		if (!noticeOf) return;
		const minutes = noticeMinutesValue(notice);
		if (minutes === null) {
			noticeError = noticeBad;
			return;
		}
		const n = noticeOf;
		noticeBusy = true;
		noticeError = '';
		try {
			const out = await updateSMSNumber(n.id, { supervisor_notice_minutes: minutes });
			numbers = numbers.map((x) => (x.id === n.id ? out : x));
			noticeOf = null;
			toast.success(t('chat.sms.number_saved', { number: n.number }));
		} catch (err) {
			noticeError = err instanceof Error && err.message ? err.message : t('chat.sms.number_failed');
		} finally {
			noticeBusy = false;
		}
	}

	function openHours(n: ChatSMSNumber) {
		hoursOf = n;
		hoursSchedule = n.schedule_id;
		hoursClosed = n.closed_destination;
		hoursReply = n.closed_reply;
		hoursError = '';
	}

	async function saveHours() {
		if (!hoursOf) return;
		const n = hoursOf;
		hoursBusy = true;
		hoursError = '';
		try {
			const out = await updateSMSNumber(n.id, {
				schedule_id: hoursSchedule,
				closed_destination: hoursSchedule ? hoursClosed : null,
				closed_reply: hoursSchedule ? hoursReply : ''
			});
			numbers = numbers.map((x) => (x.id === n.id ? out : x));
			hoursOf = null;
			toast.success(t('chat.sms.number_saved', { number: n.number }));
		} catch (err) {
			hoursError = err instanceof Error && err.message ? err.message : t('chat.sms.number_failed');
		} finally {
			hoursBusy = false;
		}
	}

	function scheduleName(n: ChatSMSNumber): string {
		if (!n.schedule_id) return t('chat.sms.hours_always');
		return schedules.find((s) => s.id === n.schedule_id)?.name ?? t('chat.sms.hours_set');
	}

	async function remove(n: ChatSMSNumber) {
		const ok = await confirm({
			title: t('chat.sms.remove_title', { number: n.number }),
			message: t('chat.sms.remove_text'),
			confirmLabel: t('chat.sms.remove'),
			danger: true
		});
		if (!ok) return;
		try {
			await deleteSMSNumber(n.id);
			numbers = numbers.filter((x) => x.id !== n.id);
			toast.success(t('chat.sms.removed', { number: n.number }));
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('chat.sms.number_failed'));
		}
	}

	const columns = $derived<Column<ChatSMSNumber>[]>([
		{ id: 'number', label: t('chat.sms.number'), cell: numberCell, primary: true },
		{ id: 'destination', label: t('chat.sms.destination'), cell: destinationCell },
		{ id: 'hours', label: t('chat.sms.hours'), cell: hoursCell },
		{ id: 'notice', label: t('chat.sms.notice_column'), cell: noticeCell },
		{ id: 'enabled', label: t('chat.sms.enabled'), cell: enabledCell },
		{
			id: 'actions',
			label: t('chat.sms.actions'),
			labelHidden: true,
			cell: actionsCell,
			align: 'actions' as const
		}
	]);
</script>

{#snippet numberCell(n: ChatSMSNumber)}{formatPhone(n.number)}{#if n.did_name}<span class="cell-sub"
			>{n.did_name}</span
		>{/if}{/snippet}
{#snippet destinationCell(n: ChatSMSNumber)}<DestinationPicker
		aria-label={`${t('chat.sms.destination')}: ${formatPhone(n.number)}`}
		value={n.destination}
		none={t('chat.sms.no_destination')}
		onchange={(d) => void setDestination(n, d)}
	/>{/snippet}
{#snippet hoursCell(n: ChatSMSNumber)}{scheduleName(n)}{/snippet}
{#snippet noticeCell(n: ChatSMSNumber)}{n.supervisor_notice_minutes
		? formatDuration(n.supervisor_notice_minutes * 60)
		: t('common.off')}{/snippet}
{#snippet enabledCell(n: ChatSMSNumber)}<Switch
		inline
		label={t('chat.sms.enabled')}
		aria-label={t('chat.sms.enabled_for', { number: n.number })}
		checked={n.enabled}
		onchange={(e) => void setEnabled(n, e.currentTarget.checked)}
	/>{/snippet}
{#snippet actionsCell(n: ChatSMSNumber)}<MenuButton
		label={t('chat.sms.number_actions', { number: n.number })}
		kebab
		align="end"
	>
		<MenuItem icon="edit" haspopup="dialog" onselect={() => openHours(n)}
			>{t('chat.sms.hours_ellipsis')}</MenuItem
		>
		<MenuItem icon="notifications" haspopup="dialog" onselect={() => openNotice(n)}
			>{t('chat.sms.notice_ellipsis')}</MenuItem
		>
		<MenuItem icon="delete" danger haspopup="dialog" onselect={() => void remove(n)}
			>{t('chat.sms.remove_ellipsis')}</MenuItem
		>
	</MenuButton>{/snippet}

<div class="sms-tab">
	<FormSection title={t('chat.sms.provider_section')}>
		{#if loading && !sms}
			<States kind="loading" message={t('chat.sms.loading')} />
		{:else if loadError}
			<States kind="error" message={loadError} onretry={() => void load()} />
		{:else if sms}
			{#if !sms.can_edit}<Notice message={t('chat.sms.read_only')} />{/if}
			<form class="settings-form" onsubmit={save} novalidate>
				<fieldset disabled={!sms.can_edit}>
					<Field label={t('chat.sms.provider')} hint={t('chat.sms.provider_hint')} width="medium">
						{#snippet children(f)}<Select {...f} options={providerOptions} bind:value={provider} />{/snippet}
					</Field>
					{#if provider === 'seven'}
						<Field
							label={t('chat.sms.api_key')}
							hint={sms.api_key_set ? t('chat.sms.key_saved') : t('chat.sms.api_key_hint')}
							width="medium"
						>
							{#snippet children(f)}<Input
									{...f}
									type="password"
									autocomplete="off"
									bind:value={apiKey}
								/>{/snippet}
						</Field>
						<Field
							label={t('chat.sms.signing_key')}
							hint={sms.signing_key_set ? t('chat.sms.key_saved') : t('chat.sms.signing_key_hint')}
							width="medium"
						>
							{#snippet children(f)}<Input
									{...f}
									type="password"
									autocomplete="off"
									bind:value={signingKey}
								/>{/snippet}
						</Field>
						{#if !sms.signing_key_set}<Notice tone="warning" message={t('chat.sms.unsigned_warning')} />{/if}
					{/if}
				</fieldset>
				{#if sms.can_edit}
					<div class="webhook">
						<ValueCopy value={webhookUrl} copy mono label={t('chat.sms.webhook')} />
						<p class="webhook-hint">{t('chat.sms.webhook_hint')}</p>
					</div>
					<div class="form-actions">
						<Button type="submit" variant="primary" {busy}>{t('chat.sms.save')}</Button>
						<Button variant="danger-quiet" onclick={() => void newAddress()}
							>{t('chat.sms.new_address_ellipsis')}</Button
						>
						{#if status}<FormStatus {tone} message={status} />{/if}
					</div>
				{/if}
			</form>
		{/if}
	</FormSection>

	<FormSection title={t('chat.sms.numbers_section')}>
		<p class="section-text">{t('chat.sms.numbers_text')}</p>
		<div class="section-actions">
			<Button icon="add" onclick={() => void openAdd()}>{t('chat.sms.add_number')}</Button>
		</div>
		<Table
			label={t('chat.sms.numbers_section')}
			{columns}
			rows={numbers}
			key={(n) => n.id}
			loading={numbersLoading}
			error={numbersError || null}
			onretry={() => void loadNumbers()}
			emptyText={t('chat.sms.no_numbers')}
		/>
	</FormSection>
</div>

{#if adding}
	<Dialog open title={t('chat.sms.add_title')} onclose={() => (adding = false)}>
		<div class="add">
			{#if dids.length}
				<Field label={t('chat.sms.did')} width="medium">
					{#snippet children(f)}<Select {...f} options={dids} bind:value={addDid} />{/snippet}
				</Field>
				<Field label={t('chat.sms.destination')} hint={t('chat.sms.destination_hint')}>
					{#snippet children(f)}<DestinationPicker
							id={f.id}
							describedby={f.describedby}
							none={t('chat.sms.no_destination')}
							bind:value={addDest}
						/>{/snippet}
				</Field>
				{@render hoursFields(
					addSchedule,
					(v) => (addSchedule = v),
					addClosed,
					(d) => (addClosed = d),
					addReply,
					(v) => (addReply = v)
				)}
				<Field label={t('chat.sms.notice')} hint={t('chat.sms.notice_hint')} width="short">
					{#snippet children(f)}<Input {...f} inputmode="numeric" bind:value={addNotice} />{/snippet}
				</Field>
			{:else if !addError}
				<States kind="empty" message={t('chat.sms.no_free_dids')} />
			{/if}
			{#if addError}<FormStatus tone="error" message={addError} />{/if}
		</div>
		{#snippet footer()}
			<Button onclick={() => (adding = false)}>{t('common.cancel')}</Button>
			<Button variant="primary" busy={addBusy} disabled={!addDid} onclick={() => void add()}
				>{t('chat.sms.add')}</Button
			>
		{/snippet}
	</Dialog>
{/if}

{#if noticeOf}
	<Dialog
		open
		title={t('chat.sms.notice_title', { number: formatPhone(noticeOf.number) })}
		onclose={() => (noticeOf = null)}
	>
		<form
			class="add"
			id="sms-notice"
			novalidate
			onsubmit={(e) => {
				e.preventDefault();
				void saveNotice();
			}}
		>
			<Field label={t('chat.sms.notice')} hint={t('chat.sms.notice_hint')} error={noticeError} width="short">
				{#snippet children(f)}<Input {...f} inputmode="numeric" bind:value={notice} />{/snippet}
			</Field>
		</form>
		{#snippet footer()}
			<Button onclick={() => (noticeOf = null)}>{t('common.cancel')}</Button>
			<Button variant="primary" type="submit" form="sms-notice" busy={noticeBusy}
				>{t('chat.sms.notice_save')}</Button
			>
		{/snippet}
	</Dialog>
{/if}

{#snippet hoursFields(
	schedule: string,
	setSchedule: (v: string) => void,
	closed: Destination | null,
	setClosed: (d: Destination | null) => void,
	reply: string,
	setReply: (v: string) => void
)}
	<Field label={t('chat.sms.hours')} hint={t('chat.sms.hours_hint')} width="medium">
		{#snippet children(f)}<Select
				{...f}
				options={scheduleOptions}
				bind:value={() => schedule, setSchedule}
			/>{/snippet}
	</Field>
	{#if schedule}
		<Field label={t('chat.sms.closed')}>
			{#snippet children(f)}<DestinationPicker
					id={f.id}
					describedby={f.describedby}
					none={t('chat.sms.closed_none')}
					bind:value={() => closed, setClosed}
				/>{/snippet}
		</Field>
		<Field label={t('chat.sms.closed_reply')} hint={t('chat.sms.closed_reply_hint')}>
			{#snippet children(f)}<Textarea
					{...f}
					rows={3}
					maxlength={1530}
					placeholder={t('common.none')}
					bind:value={() => reply, setReply}
				/>{/snippet}
		</Field>
	{/if}
{/snippet}

{#if hoursOf}
	<Dialog
		open
		title={t('chat.sms.hours_title', { number: formatPhone(hoursOf.number) })}
		onclose={() => (hoursOf = null)}
	>
		<form
			class="add"
			id="sms-hours"
			novalidate
			onsubmit={(e) => {
				e.preventDefault();
				void saveHours();
			}}
		>
			{@render hoursFields(
				hoursSchedule,
				(v) => (hoursSchedule = v),
				hoursClosed,
				(d) => (hoursClosed = d),
				hoursReply,
				(v) => (hoursReply = v)
			)}
			{#if hoursError}<FormStatus tone="error" message={hoursError} />{/if}
		</form>
		{#snippet footer()}
			<Button onclick={() => (hoursOf = null)}>{t('common.cancel')}</Button>
			<Button variant="primary" type="submit" form="sms-hours" busy={hoursBusy}
				>{t('chat.sms.hours_save')}</Button
			>
		{/snippet}
	</Dialog>
{/if}

<style>
	.sms-tab {
		display: flex;
		flex-direction: column;
		gap: var(--space-6);
	}
	.settings-form,
	fieldset,
	.add {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		max-width: var(--measure);
	}
	fieldset {
		margin: 0;
		padding: 0;
		border: 0;
	}
	.form-actions,
	.section-actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
	}
	.webhook {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		max-width: var(--measure);
	}
	.webhook-hint {
		margin: 0;
		font-size: var(--text-sm);
		color: var(--text-muted);
	}
	.section-text {
		margin: 0 0 var(--space-3);
		max-width: var(--measure);
		color: var(--text-muted);
	}
</style>
