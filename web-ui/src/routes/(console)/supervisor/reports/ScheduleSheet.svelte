<!--
  Schedule a report or change a scheduled one (report.schedule): its name,
  the report with the filters it was scheduled with, the file, how often
  and when it goes out, and who gets it. Each run covers the hour, day, week
  or month before it in each recipient's time zone and language. A schedule
  that exists shows its runs, can be sent now, and deleted after asking.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import { allItems } from '#lib/api/pages.ts';
	import {
		FREQUENCIES,
		createSchedule,
		deleteSchedule,
		listRuns,
		sendSchedule,
		updateSchedule,
		type ReportDefinition,
		type ReportRun,
		type ReportSchedule
	} from '#lib/api/reports.ts';
	import { listUsers } from '#lib/api/users.ts';
	import { formatNumber, formatWeekday, timeZones, formatWords } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import {
		FREQUENCY_KEY,
		RUN_ERROR_KEY,
		RUN_STATUS_KEY,
		runTone,
		scheduleBodyFrom,
		scheduleFormFrom,
		scheduleProblems
	} from '#lib/reports/schedule.ts';
	import { hourText } from '#lib/reports/view.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import DangerZone from '#lib/ui/DangerZone.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		/** null schedules a new report */
		schedule: ReportSchedule | null;
		defs: ReportDefinition[];
		/** For a new schedule: the report and filters the reports tab shows */
		start: { report_id: string; params: Record<string, string> } | null;
		onclose: () => void;
		onsaved: (s: ReportSchedule | null) => void;
	}

	let { schedule, defs, start, onclose, onsaved }: Props = $props();

	const adding = untrack(() => schedule === null);
	const meId = session.user?.id ?? '';
	const first = untrack(() => start ?? { report_id: defs[0]?.id ?? '', params: {} });

	const form = createForm({
		initial: untrack(() =>
			scheduleFormFrom(schedule, {
				...first,
				recipient: meId,
				name: defs.find((d) => d.id === first.report_id)?.name ?? ''
			})
		),
		validate: (v) => {
			const out: Record<string, string> = {};
			for (const [k, key] of Object.entries(scheduleProblems(v))) out[k] = t(key);
			return out;
		},
		submit: async (v) => {
			const saved = schedule
				? await updateSchedule(schedule.id, scheduleBodyFrom(v, schedule))
				: await createSchedule(scheduleBodyFrom(v, null));
			toast.success(t(adding ? 'reports.schedule_added' : 'reports.schedule_saved', { name: saved.name }));
			onsaved(saved);
		}
	});

	/* ── Recipients: the active accounts the reader may see, else the reader ── */

	let people = $state.raw<{ id: string; name: string; email: string }[]>([]);
	$effect(() => {
		allItems((limit, offset) => listUsers({ status: 'active', limit, offset })).then(
			(list) => (people = list.map((u) => ({ id: u.id, name: u.display_name, email: u.email }))),
			() => (people = session.user ? [{ id: meId, name: session.user.display_name ?? '', email: '' }] : [])
		);
	});
	const recipientChoices = $derived.by(() => {
		const list = [...people];
		for (const r of schedule?.recipients ?? []) {
			if (!list.some((p) => p.id === r.account_id))
				list.push({ id: r.account_id, name: r.name, email: r.email });
		}
		return list.map((p) => ({ value: p.id, title: p.name, description: p.email || t('reports.no_email') }));
	});

	/* ── Choices ── */

	const reportOptions = $derived(defs.map((d) => ({ value: d.id, label: d.name })));
	const frequencyOptions = $derived(
		FREQUENCIES.map((f) => ({ value: f as string, label: t(FREQUENCY_KEY[f]) }))
	);
	const weekdayOptions = $derived(
		[1, 2, 3, 4, 5, 6, 7].map((d) => ({ value: d, label: formatWeekday(d % 7, { words: true }) }))
	);
	const hourOptions = $derived(Array.from({ length: 24 }, (_, h) => ({ value: h, label: hourText(h) })));
	const zoneOptions = $derived(timeZones({ none: t('reports.zone_server'), current: form.values.time_zone }));
	const formatChoices = $derived([
		{ value: 'pdf' as const, title: t('reports.format_pdf'), description: t('reports.format_pdf_hint') },
		{ value: 'csv' as const, title: t('reports.format_csv'), description: t('reports.format_csv_hint') }
	]);
	const def = $derived(defs.find((d) => d.id === form.values.report_id));
	const filterLines = $derived(
		Object.entries(form.values.params)
			.filter(([, v]) => v)
			.map(([k, v]) => {
				const p = def?.params.find((x) => x.name === k);
				const choice = p?.choices.find((c) => c.value === v);
				return `${p?.label ?? k}: ${choice?.label ?? v}`;
			})
	);

	/* ── Runs, send now, delete ── */

	let runs = $state.raw<ReportRun[]>([]);
	let runsLoading = $state(false);
	let runsError = $state<string | null>(null);
	async function loadRuns() {
		if (!schedule) return;
		runsLoading = true;
		try {
			runs = (await listRuns(schedule.id)).items;
			runsError = null;
		} catch (err) {
			runsError = err instanceof ApiError && err.status !== 500 ? err.message : t('reports.runs_failed');
		} finally {
			runsLoading = false;
		}
	}
	$effect(() => {
		untrack(() => void loadRuns());
	});

	let sending = $state(false);
	let sendMessage = $state('');
	let sendTone = $state<'ok' | 'error'>('ok');
	async function sendNow() {
		if (!schedule || sending || form.dirty) return;
		sending = true;
		try {
			const run = await sendSchedule(schedule.id);
			sendTone = run.status === 'sent' ? 'ok' : 'error';
			sendMessage =
				run.status === 'sent'
					? t('reports.send_done', { count: formatNumber(run.recipient_count) })
					: t(RUN_ERROR_KEY[run.error] ?? 'reports.send_failed');
			void loadRuns();
		} catch (err) {
			sendTone = 'error';
			sendMessage = err instanceof ApiError && err.status !== 500 ? err.message : t('reports.send_failed');
		} finally {
			sending = false;
		}
	}

	async function remove() {
		if (!schedule) return;
		const yes = await confirm({
			title: t('reports.delete_title'),
			message: t('reports.delete_message', { name: schedule.name }),
			confirmLabel: t('reports.delete_confirm'),
			danger: true
		});
		if (!yes) return;
		try {
			await deleteSchedule(schedule.id);
			toast.success(t('reports.deleted', { name: schedule.name }));
			onsaved(null);
		} catch (err) {
			toast.error(err instanceof ApiError && err.status !== 500 ? err.message : t('reports.delete_failed'));
		}
	}

	const runColumns = $derived<Column<ReportRun>[]>([
		{ id: 'started', label: t('reports.col_run_started'), cell: runStarted, primary: true },
		{ id: 'status', label: t('reports.col_run_status'), cell: runStatus },
		{ id: 'rows', label: t('reports.col_run_rows'), text: (r) => formatNumber(r.row_count), align: 'num' },
		{
			id: 'recipients',
			label: t('reports.col_recipients'),
			text: (r) => formatNumber(r.recipient_count),
			align: 'num'
		}
	]);
</script>

{#snippet runStarted(r: ReportRun)}<Time value={r.started_at} />{/snippet}
{#snippet runStatus(r: ReportRun)}<Status
		tone={runTone(r.status)}
		label={t(RUN_STATUS_KEY[r.status] ?? r.status)}
	/>{#if r.error}<span class="cell-sub"
			>{t(RUN_ERROR_KEY[r.error] ?? 'reports.send_failed', {
				people: formatWords(r.failed_recipients)
			})}</span
		>{/if}{/snippet}

<Sheet
	class="schedule-sheet"
	wide
	title={adding
		? t('reports.schedule_add_title')
		: t('reports.schedule_edit_title', { name: schedule?.name ?? '' })}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('reports.schedule_name')} error={form.errors.name} required>
			{#snippet children(f)}<Input
					{...f}
					data-autofocus
					maxlength={120}
					bind:value={form.values.name}
				/>{/snippet}
		</Field>
		<Field label={t('reports.report')} error={form.errors.report_id} width="medium">
			{#snippet children(f)}<Select
					{...f}
					options={reportOptions}
					value={form.values.report_id}
					onchange={(e) => {
						form.values.report_id = e.currentTarget.value;
						form.values.params = {};
					}}
				/>{/snippet}
		</Field>
		{#if filterLines.length > 0}
			<p class="note">{t('reports.schedule_filters', { filters: formatWords(filterLines) })}</p>
		{/if}
		<FormSection title={t('reports.schedule_when')}>
			<div class="row">
				<Field label={t('reports.frequency')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={frequencyOptions}
							value={form.values.frequency}
							onchange={(e) => (form.values.frequency = e.currentTarget.value as 'daily')}
						/>{/snippet}
				</Field>
				{#if form.values.frequency === 'weekly'}
					<Field label={t('reports.weekday')} width="short">
						{#snippet children(f)}<Select
								{...f}
								options={weekdayOptions}
								value={form.values.weekday}
								onchange={(e) => (form.values.weekday = Number(e.currentTarget.value))}
							/>{/snippet}
					</Field>
				{:else if form.values.frequency === 'monthly'}
					<Field label={t('reports.month_day')} error={form.errors.month_day} width="short">
						{#snippet children(f)}<Input
								{...f}
								type="number"
								min={1}
								max={28}
								value={form.values.month_day}
								oninput={(e) => (form.values.month_day = Number(e.currentTarget.value))}
							/>{/snippet}
					</Field>
				{/if}
				{#if form.values.frequency !== 'hourly'}
					<Field label={t('reports.hour')} error={form.errors.hour} width="short">
						{#snippet children(f)}<Select
								{...f}
								options={hourOptions}
								value={form.values.hour}
								onchange={(e) => (form.values.hour = Number(e.currentTarget.value))}
							/>{/snippet}
					</Field>
				{/if}
			</div>
			{#if form.values.frequency === 'hourly'}
				<p class="note">{t('reports.hourly_hint')}</p>
			{:else}
				<Field label={t('reports.time_zone')} hint={t('reports.time_zone_hint')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={zoneOptions}
							value={form.values.time_zone}
							onchange={(e) => (form.values.time_zone = e.currentTarget.value)}
						/>{/snippet}
				</Field>
			{/if}
			<Checkbox label={t('reports.schedule_enabled')} bind:checked={form.values.enabled} />
		</FormSection>
		<FormSection title={t('reports.format')}>
			<ChoiceList choices={formatChoices} label={t('reports.format')} bind:value={form.values.format} />
		</FormSection>
		<FormSection title={t('reports.recipients')}>
			<p class="note">{t('reports.recipients_hint')}</p>
			<ChoiceList
				type="checkbox"
				choices={recipientChoices}
				label={t('reports.recipients')}
				bind:selected={form.values.recipient_ids}
			/>
			{#if form.errors.recipient_ids}<p class="field-error" role="alert">{form.errors.recipient_ids}</p>{/if}
		</FormSection>
	</form>

	{#if schedule}
		<FormSection title={t('reports.runs')}>
			<div class="send-row">
				<!-- It sends what is saved, not what the form shows -->
				<Button icon="send" busy={sending} disabled={form.dirty} onclick={() => void sendNow()}
					>{t('reports.send_now')}</Button
				>
				{#if form.dirty}<span class="note">{t('reports.send_save_first')}</span>
				{:else}<FormStatus message={sendMessage} tone={sendTone} />{/if}
			</div>
			<div class="runs">
				<Table
					rows={runs}
					columns={runColumns}
					key={(r) => r.id}
					label={t('reports.runs')}
					loading={runsLoading && runs.length === 0}
					loadingText={t('reports.runs_loading')}
					error={runsError}
					onretry={() => void loadRuns()}
					emptyText={t('reports.runs_empty')}
				/>
			</div>
		</FormSection>
		<DangerZone
			title={t('reports.danger_title')}
			level={3}
			rows={[
				{
					title: t('reports.delete_row'),
					consequence: t('reports.delete_consequence'),
					action: t('reports.delete'),
					onclick: () => void remove()
				}
			]}
		/>
	{/if}

	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{adding ? t('reports.schedule_add') : t('reports.schedule_save')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.row {
		display: flex;
		flex-wrap: wrap;
		gap: 0 var(--space-4);
		align-items: flex-start;
	}
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
	.field-error {
		margin: var(--space-2) 0 0;
		color: var(--danger);
		font-size: var(--text-sm);
	}
	.send-row {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-3);
		align-items: center;
		margin-block-end: var(--space-3);
	}
	.runs :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
