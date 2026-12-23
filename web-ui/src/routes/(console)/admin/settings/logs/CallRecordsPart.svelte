<!--
  The call record output (docs/call-records.md): whether a record of each
  ended call goes out, to one file, a file per call or a TCP address, in
  which format and with which fields in which order, and how it does. All
  of it needs server.config, saving and testing a step-up.
-->
<script lang="ts">
	import { ApiError } from '#lib/api/client.ts';
	import { getCallingSettings } from '#lib/api/callrules.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import {
		getCallRecordOutput,
		resendCallRecords,
		saveCallRecordOutput,
		testCallRecordOutput,
		type CallRecordOutput,
		type CallRecordSettings
	} from '#lib/api/logs.ts';
	import { spelledUnit } from '#lib/home/home.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { CALL_RECORD_ERROR_KEY, moveField, settingsOf } from '#lib/logs/call-records.ts';
	import { StepUpCancelled, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Skeleton from '#lib/ui/Skeleton.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import Time from '#lib/ui/Time.svelte';

	const HOST_EXAMPLE = 'billing.example.com';
	const PEM_EXAMPLE = '-----BEGIN CERTIFICATE-----';

	let output = $state.raw<CallRecordOutput | null>(null);
	let form = $state<CallRecordSettings | null>(null);
	let loadError = $state<string | null>(null);
	let departments = $state.raw<Department[]>([]);
	/** How many days the journal keeps a call: 0 for ever, null while not known */
	let journalDays = $state<number | null>(null);
	const writable = $derived(canWrite('server.config'));

	const messageOf = (err: unknown, fallback: string) =>
		err instanceof ApiError && err.status !== 500 ? err.message : t(fallback);

	function take(o: CallRecordOutput) {
		output = o;
		form = settingsOf(o);
	}

	async function load() {
		try {
			take(await getCallRecordOutput());
			loadError = null;
		} catch (err) {
			loadError = messageOf(err, 'recordings.action_failed');
		}
	}

	$effect(() => {
		void load();
		allDepartments().then(
			(d) => (departments = d),
			() => (departments = [])
		);
		getCallingSettings().then(
			(s) => (journalDays = s.journal_retention_days),
			() => (journalDays = null)
		);
	});

	/** Names the journal's days too, so a time that is shorter than it shows */
	const keepHint = $derived(
		journalDays
			? `${t('call_records.keep_hint')} ${t('settings.calling.journal_title')}: ${spelledUnit(journalDays, 'day')}`
			: t('call_records.keep_hint')
	);

	const unused = $derived((output?.available_fields ?? []).filter((f) => !form?.fields.includes(f)));

	let working = $state<'' | 'save' | 'test' | 'resend'>('');
	let message = $state('');
	let tone = $state<'ok' | 'error'>('ok');

	/** Runs one of the page's actions after the step-up and shows what came of it */
	async function act(what: 'save' | 'test' | 'resend', work: () => Promise<string>) {
		if (working) return;
		working = what;
		message = '';
		tone = 'ok';
		try {
			message = await withStepUp(work);
		} catch (err) {
			if (err instanceof StepUpCancelled) return;
			tone = 'error';
			message = messageOf(err, 'recordings.action_failed');
		} finally {
			working = '';
		}
	}

	const save = (e: SubmitEvent) => {
		e.preventDefault();
		const body = form && $state.snapshot(form);
		if (!body) return;
		void act('save', async () => {
			take(await saveCallRecordOutput(body));
			return t('meetings.settings_saved');
		});
	};

	const test = () => {
		const body = form && $state.snapshot(form);
		if (!body) return;
		void act('test', async () => {
			const r = await testCallRecordOutput(body);
			if (!r.ok) tone = 'error';
			return t(
				r.ok ? 'call_records.test_ok' : (CALL_RECORD_ERROR_KEY[r.error] ?? 'recordings.action_failed')
			);
		});
	};

	const resend = () =>
		act('resend', async () => {
			output = await resendCallRecords();
			return '';
		});
</script>

<section class="section" aria-labelledby="call-records-title">
	<h4 id="call-records-title" class="sr-only">{t('call_records.title')}</h4>
	<ReadOnlyHint writes={['server.config']} />
	{#if loadError}
		<Notice tone="danger" role="alert" message={loadError} />
		<Button onclick={() => void load()}>{t('errors.try_again')}</Button>
	{:else if !form || !output}
		<Skeleton lines={3} />
	{:else}
		{@const status = output.status}
		{#if output.enabled || status.dropped > 0}
			<div class="state">
				{#if status.last_error}
					<Status
						tone="warning"
						label={t(CALL_RECORD_ERROR_KEY[status.last_error] ?? 'recordings.action_failed')}
					/>
				{/if}
				{#if status.waiting > 0}<span>{t('call_records.waiting', { count: status.waiting })}</span>{/if}
				{#if status.last_written_at}
					<span>{t('call_records.last_written')} <Time value={status.last_written_at} /></span>
				{/if}
				{#if status.dropped > 0 && writable}
					<Button icon="send" busy={working === 'resend'} onclick={() => void resend()}
						>{t('call_records.resend', { count: status.dropped })}</Button
					>
				{/if}
			</div>
		{/if}
		<form onsubmit={save} novalidate>
			<fieldset disabled={!writable}>
				<Checkbox label={t('call_records.enabled')} bind:checked={form.enabled} />
				<div class="row">
					<Field label={t('call_records.mode')} width="medium">
						{#snippet children(f)}<Select
								{...f}
								options={[
									{ value: 'file', label: t('call_records.mode_file') },
									{ value: 'file_per_call', label: t('call_records.mode_file_per_call') },
									{ value: 'socket', label: t('call_records.mode_socket') }
								]}
								value={form?.mode}
								onchange={(e) => form && (form.mode = e.currentTarget.value as 'file')}
							/>{/snippet}
					</Field>
					<Field label={t('call_records.format')} width="short">
						{#snippet children(f)}<Select
								{...f}
								options={[
									{ value: 'csv', label: t('reports.format_csv') },
									{ value: 'json', label: 'JSON' }
								]}
								value={form?.format}
								onchange={(e) => form && (form.format = e.currentTarget.value as 'csv')}
							/>{/snippet}
					</Field>
					{#if departments.length > 1}
						<Field label={t('calls.department')} width="medium">
							{#snippet children(f)}<Select
									{...f}
									options={[
										{ value: '', label: t('calls.department_any') },
										...departments.map((d) => ({ value: d.id, label: d.name }))
									]}
									value={form?.department_id}
									onchange={(e) => form && (form.department_id = e.currentTarget.value)}
								/>{/snippet}
						</Field>
					{/if}
				</div>
				{#if form.mode === 'socket'}
					<div class="row">
						<Field label={t('identity.host')} width="medium">
							{#snippet children(f)}<Input
									{...f}
									placeholder={HOST_EXAMPLE}
									value={form?.host}
									oninput={(e) => form && (form.host = e.currentTarget.value.trim())}
								/>{/snippet}
						</Field>
						<Field label={t('identity.port')} width="short">
							{#snippet children(f)}<Input
									{...f}
									type="number"
									min={1}
									max={65535}
									placeholder="6514"
									value={form?.port || ''}
									oninput={(e) => form && (form.port = Number(e.currentTarget.value))}
								/>{/snippet}
						</Field>
					</div>
					<Checkbox label={t('call_records.tls')} bind:checked={form.tls} />
					{#if form.tls}
						<div class="ca">
							<Field label={t('call_records.ca')} hint={t('call_records.ca_hint')}>
								{#snippet children(f)}<Textarea
										{...f}
										rows={3}
										placeholder={PEM_EXAMPLE}
										value={form?.ca_certificate}
										oninput={(e) => form && (form.ca_certificate = e.currentTarget.value)}
									/>{/snippet}
							</Field>
						</div>
					{:else}
						<Checkbox label={t('call_records.allow_plain')} bind:checked={form.allow_plain} />
					{/if}
				{:else}
					<div class="row">
						{#if form.mode === 'file'}
							<Field label={t('call_records.file_name')} width="medium">
								{#snippet children(f)}<Input
										{...f}
										maxlength={64}
										value={form?.file_name}
										oninput={(e) => form && (form.file_name = e.currentTarget.value.trim())}
									/>{/snippet}
							</Field>
							<Field label={t('call_records.max_file')} width="short">
								{#snippet children(f)}<Input
										{...f}
										type="number"
										min={1}
										max={1024}
										value={form?.max_file_mb}
										oninput={(e) => form && (form.max_file_mb = Number(e.currentTarget.value))}
									/>{/snippet}
							</Field>
						{/if}
						<Field label={t('call_records.max_total')} hint={t('call_records.max_total_hint')} width="medium">
							{#snippet children(f)}<Input
									{...f}
									type="number"
									min={10}
									max={102400}
									value={form?.max_total_mb}
									oninput={(e) => form && (form.max_total_mb = Number(e.currentTarget.value))}
								/>{/snippet}
						</Field>
						<Field label={t('call_records.keep')} hint={keepHint} width="medium">
							{#snippet children(f)}<Input
									{...f}
									type="number"
									min={0}
									max={36500}
									value={form?.keep_days}
									oninput={(e) => form && (form.keep_days = Number(e.currentTarget.value))}
								/>{/snippet}
						</Field>
					</div>
					<p class="folder">{t('call_records.folder')} <code>{output.folder}</code></p>
				{/if}
				<div class="fields" role="group" aria-labelledby="call-record-fields">
					<span id="call-record-fields" class="fields-title">{t('call_records.fields')}</span>
					<ol>
						{#each form.fields as name, i (name)}
							<li>
								<code>{name}</code>
								{#if writable}
									<IconButton
										icon="expand_less"
										label={t('callrules.move_up', { name })}
										disabled={i === 0}
										onclick={() => form && (form.fields = moveField(form.fields, i, -1))}
									/>
									<IconButton
										icon="expand_more"
										label={t('callrules.move_down', { name })}
										disabled={i === form.fields.length - 1}
										onclick={() => form && (form.fields = moveField(form.fields, i, 1))}
									/>
									<IconButton
										icon="close"
										label={t('queues.remove_agent', { name })}
										disabled={form.fields.length === 1}
										onclick={() => form && (form.fields = form.fields.filter((f) => f !== name))}
									/>
								{/if}
							</li>
						{/each}
					</ol>
					{#if unused.length > 0 && writable}
						<Select
							aria-label={t('call_records.add_field')}
							width="medium"
							options={[
								{ value: '', label: t('call_records.add_field') },
								...unused.map((f) => ({ value: f, label: f }))
							]}
							value=""
							onchange={(e) => {
								const name = e.currentTarget.value;
								if (form && name) form.fields = [...form.fields, name];
								e.currentTarget.value = '';
							}}
						/>
					{/if}
				</div>
			</fieldset>
			{#if writable}
				<div class="save-row">
					<Button variant="primary" type="submit" busy={working === 'save'}>{t('logs.retention_save')}</Button
					>
					<Button busy={working === 'test'} onclick={test}>{t('backups.target_test')}</Button>
					<FormStatus {message} {tone} />
				</div>
			{/if}
		</form>
	{/if}
</section>

<style>
	fieldset {
		margin: 0;
		padding: 0;
		border: 0;
		min-inline-size: 0;
	}
	.state,
	.save-row {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-3);
		align-items: center;
	}
	.state {
		margin-block-end: var(--space-3);
		color: var(--text-muted);
	}
	.row {
		display: flex;
		flex-wrap: wrap;
		gap: 0 var(--space-4);
		align-items: flex-start;
		margin-block-start: var(--space-3);
	}
	.ca {
		margin-block-start: var(--space-3);
	}
	.folder {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		overflow-wrap: anywhere;
	}
	.fields {
		margin-block: var(--space-3);
	}
	.fields-title {
		font-weight: 600;
	}
	.fields ol {
		list-style: none;
		margin: var(--space-2) 0;
		padding: 0;
		max-width: 26rem;
	}
	.fields li {
		display: flex;
		align-items: center;
		border-block-end: 1px solid var(--rule);
	}
	.fields code {
		flex: 1;
		min-width: 0;
		overflow-wrap: anywhere;
	}
</style>
