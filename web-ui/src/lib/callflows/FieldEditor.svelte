<!--
  One setting of a node in the properties panel, edited by its kind (the
  catalogue's Field.kind): text, numbers, switches, choices, keys of the
  keypad, a destination, the flow's variables, and lists of rows for
  prompts, branches, assignments, headers, values taken out of an answer,
  times and dates. The server's findings about the setting show under it.
  Every change goes to onchange with the whole new value.
-->
<script lang="ts">
	import type { Destination } from '#lib/api/trunks.ts';
	import type { Field as CatalogueField, Finding, FlowNode, Variable } from '#lib/api/callflows.ts';
	import DestinationPicker from '#lib/callrules/DestinationPicker.svelte';
	import { formatWeekday, languageName } from '#lib/i18n/format.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import { choiceLabel, DAYS, EXAMPLE, fieldHint, fieldLabel } from './labels.ts';
	import { findingsOfField, KEYS } from './model.ts';
	import { isAttachment } from './restricted.ts';
	import { itemsFromRows, varsText, type ItemRow } from './rows.ts';

	interface Option {
		value: string;
		label: string;
	}

	interface Props {
		node: FlowNode;
		field: CatalogueField;
		value: unknown;
		variables: readonly Variable[];
		providers: readonly string[];
		extensions: readonly Option[];
		schedules: readonly Option[];
		findings: readonly Finding[];
		departmentId: string;
		disabled?: boolean;
		/** Variable settings take a new name too (the story makes the variable) */
		newVariables?: boolean;
		/** The catalogue's prompts by what they say; without them a prompt is typed as its key */
		promptOptions?: Option[];
		/** The queues the flow may check, for queue settings */
		queues?: Option[];
		/** The other flows a sub-flow step may run */
		flows?: Option[];
		onchange: (value: unknown) => void;
	}

	let {
		node,
		field,
		value,
		variables,
		providers,
		extensions,
		schedules,
		findings,
		departmentId,
		disabled = false,
		newVariables = false,
		promptOptions = [],
		queues = [],
		flows = [],
		onchange
	}: Props = $props();

	const listId = $props.id();

	const label = $derived(fieldLabel(field.name));
	const errors = $derived(findingsOfField(findings, node.id, field.name));
	const errorText = $derived(errors.map((f) => f.message).join(' ') || undefined);
	const str = (v: unknown) => (typeof v === 'string' ? v : '');
	const list = <T,>(v: unknown): T[] => (Array.isArray(v) ? (v as T[]) : []);

	/** The message a mail attaches: one of the variables given, none made here */
	const attachment = $derived(isAttachment(node, field.name));
	const variableOptions = $derived([
		{ value: '', label: attachment ? t('recordings.no') : t('callflows.no_variable') },
		...variables.map((v) => ({ value: v.name, label: v.name }))
	]);
	const keyOptions = $derived([
		{ value: '', label: t('callflows.no_key') },
		...KEYS.map((k) => ({ value: k, label: k }))
	]);

	function rowsChange<T>(rows: T[]) {
		onchange(rows);
	}

	function setRow<T extends object>(rows: T[], i: number, change: Partial<T>) {
		rowsChange(rows.map((r, j) => (j === i ? { ...r, ...change } : r)));
	}

	const itemKinds = $derived([
		{ value: 'prompt', label: t('callflows.item_prompt') },
		{ value: 'text', label: t('callflows.item_text') },
		{ value: 'recording', label: t('callflows.item_recording') }
	]);

	function itemRows(v: unknown): ItemRow[] {
		return list<Record<string, unknown>>(v).map((it) => ({
			kind: it.text ? 'text' : it.recording ? 'recording' : 'prompt',
			value: str(it.prompt) || str(it.text) || str(it.recording),
			vars: varsText(it.vars as Record<string, string> | undefined)
		}));
	}

	const prompts = $derived(field.kind === 'prompts' ? itemRows(value) : []);
	/**
	 * Whether a prompt row asks for placeholders: its text has one, or it
	 * has some already; a prompt that says no value has no box for them
	 */
	function hasPlaceholders(row: ItemRow): boolean {
		if (row.vars.trim() || !promptOptions.length) return true;
		const text = promptOptions.find((o) => o.value === row.value)?.label;
		return text === undefined || /\{\w+\}/.test(text);
	}
	const multiline = $derived(['body', 'message', 'numbers', 'text'].includes(field.name));
	// The body's hint is about the request's secrets; a mail's body has none
	const hint = $derived(
		(field.name === 'number' && field.kind === 'expression') ||
			(field.name === 'body' && node.type !== 'http_request')
			? undefined
			: fieldHint(field.name)
	);
</script>

{#snippet removeButton(i: number, what: string)}
	<IconButton
		icon={ICONS.delete}
		label={t('callflows.remove_row', { what, n: String(i + 1) })}
		{disabled}
		onclick={() => rowsChange(list<unknown>(value).filter((_, j) => j !== i))}
	/>
{/snippet}

{#if field.kind === 'boolean'}
	<Checkbox
		{label}
		hint={fieldHint(field.name)}
		error={errorText}
		checked={value === true}
		{disabled}
		onchange={(e) => onchange(e.currentTarget.checked)}
	/>
{:else if field.kind === 'integer'}
	<Field {label} hint={fieldHint(field.name)} error={errorText} width="short">
		{#snippet children(f)}<Input
				{...f}
				type="number"
				min={field.min ?? undefined}
				max={field.max ?? undefined}
				value={typeof value === 'number' ? value : 0}
				{disabled}
				oninput={(e) => onchange(Number(e.currentTarget.value) || 0)}
			/>{/snippet}
	</Field>
{:else if field.kind === 'variable' && newVariables && !attachment}
	<Field {label} hint={fieldHint(field.name)} error={errorText} width="medium" required={field.required}>
		{#snippet children(f)}<Input
				{...f}
				list={`${listId}-vars`}
				autocomplete="off"
				spellcheck={false}
				value={str(value)}
				{disabled}
				onchange={(e) => onchange(e.currentTarget.value.trim())}
			/>{/snippet}
	</Field>
	<datalist id={`${listId}-vars`}>
		{#each variables as v (v.name)}<option value={v.name}></option>{/each}
	</datalist>
{:else if field.kind === 'variable'}
	<Field {label} hint={fieldHint(field.name)} error={errorText} width="medium" required={field.required}>
		{#snippet children(f)}<Select
				{...f}
				options={variableOptions}
				value={str(value)}
				{disabled}
				onchange={(e) => onchange(e.currentTarget.value)}
			/>{/snippet}
	</Field>
{:else if field.kind === 'choice'}
	{@const options = (field.name === 'provider' ? providers : (field.options ?? [])).map((o) => ({
		value: o,
		label: choiceLabel(o)
	}))}
	<Field
		{label}
		hint={fieldHint(field.name)}
		error={errorText}
		width={field.name === 'record' ? 'host' : 'medium'}
		required={field.required}
	>
		{#snippet children(f)}<Select
				{...f}
				{options}
				value={str(value)}
				{disabled}
				onchange={(e) => onchange(e.currentTarget.value)}
			/>{/snippet}
	</Field>
{:else if field.kind === 'language'}
	{@const codes = (session.raw?.lang.available ?? []).map((l) => l.code)}
	{@const options = (codes.includes(str(value)) || !str(value) ? codes : [str(value), ...codes]).map((c) => ({
		value: c,
		label: languageName(c, c)
	}))}
	<Field {label} error={errorText} width="medium" required={field.required}>
		{#snippet children(f)}<Select
				{...f}
				{options}
				value={str(value)}
				{disabled}
				onchange={(e) => onchange(e.currentTarget.value)}
			/>{/snippet}
	</Field>
{:else if field.kind === 'key'}
	<Field {label} hint={fieldHint(field.name)} error={errorText} width="short">
		{#snippet children(f)}<Select
				{...f}
				options={keyOptions}
				value={str(value)}
				{disabled}
				onchange={(e) => onchange(e.currentTarget.value)}
			/>{/snippet}
	</Field>
{:else if field.kind === 'keys'}
	<fieldset class="keys">
		<legend>{label}</legend>
		<div class="keys-grid">
			{#each KEYS as k (k)}
				<Checkbox
					label={t('callflows.port_key', { key: k })}
					inline
					checked={list<string>(value).includes(k)}
					{disabled}
					onchange={(e) => {
						const set = new Set(list<string>(value));
						if (e.currentTarget.checked) set.add(k);
						else set.delete(k);
						onchange(KEYS.filter((x) => set.has(x)));
					}}
				/>
			{/each}
		</div>
		{#if errorText}<p class="row-error">{errorText}</p>{/if}
	</fieldset>
{:else if field.kind === 'variables'}
	<fieldset class="keys">
		<legend>{label}</legend>
		{#if variables.length}
			<div class="keys-grid vars-grid">
				{#each variables as v (v.name)}
					<Checkbox
						label={v.name}
						inline
						checked={list<string>(value).includes(v.name)}
						{disabled}
						onchange={(e) => {
							const set = new Set(list<string>(value));
							if (e.currentTarget.checked) set.add(v.name);
							else set.delete(v.name);
							onchange(variables.map((x) => x.name).filter((x) => set.has(x)));
						}}
					/>
				{/each}
			</div>
		{:else}
			<p class="row-hint">{t('callflows.variables_none')}</p>
		{/if}
		{#if variables.length && fieldHint(field.name)}<p class="row-hint">{fieldHint(field.name)}</p>{/if}
		{#if errorText}<p class="row-error">{errorText}</p>{/if}
	</fieldset>
{:else if field.kind === 'destination'}
	<Field {label} error={errorText} required={field.required}>
		{#snippet children(f)}<DestinationPicker
				id={f.id}
				describedby={f.describedby}
				invalid={f.invalid}
				department={departmentId}
				value={(value as Destination | null) ?? null}
				onchange={(d) => onchange(d)}
			/>{/snippet}
	</Field>
{:else if ['schedule', 'extension', 'queue', 'flow'].includes(field.kind)}
	{@const options = [
		{
			value: '',
			label: field.kind === 'queue' && !field.required ? t('callflows.all_queues') : t('callflows.pick')
		},
		...(field.kind === 'schedule'
			? schedules
			: field.kind === 'queue'
				? queues
				: field.kind === 'flow'
					? flows
					: extensions)
	]}
	<Field {label} error={errorText} width="host" required={field.required}>
		{#snippet children(f)}<Select
				{...f}
				{options}
				value={str(value)}
				{disabled}
				onchange={(e) => onchange(e.currentTarget.value)}
			/>{/snippet}
	</Field>
{:else if field.kind === 'numbers'}
	<Field {label} hint={fieldHint(field.name)} error={errorText}>
		{#snippet children(f)}<Textarea
				{...f}
				rows={3}
				value={list<string>(value).join('\n')}
				{disabled}
				oninput={(e) =>
					onchange(
						e.currentTarget.value
							.split('\n')
							.map((s) => s.trim())
							.filter(Boolean)
					)}
			/>{/snippet}
	</Field>
{:else if field.kind === 'prompts'}
	<fieldset class="rows prompt-list">
		<legend>{label}</legend>
		{#each prompts as row, i (i)}
			<div class="row prompt-row">
				<Select
					aria-label={t('callflows.item_kind_of', { n: String(i + 1) })}
					options={itemKinds}
					value={row.kind}
					{disabled}
					onchange={(e) =>
						onchange(
							itemsFromRows(
								prompts.map((r, j) =>
									j === i ? { ...r, kind: e.currentTarget.value as ItemRow['kind'] } : r
								)
							)
						)}
				/>
				{#if row.kind === 'prompt' && promptOptions.length}
					<Select
						aria-label={t('callflows.item_value_of', { n: String(i + 1) })}
						options={promptOptions.some((o) => o.value === row.value)
							? promptOptions
							: [{ value: row.value, label: row.value || t('callflows.pick') }, ...promptOptions]}
						value={row.value}
						{disabled}
						onchange={(e) =>
							onchange(
								itemsFromRows(prompts.map((r, j) => (j === i ? { ...r, value: e.currentTarget.value } : r)))
							)}
					/>
				{:else}
					<Input
						aria-label={t('callflows.item_value_of', { n: String(i + 1) })}
						placeholder={row.kind === 'prompt'
							? EXAMPLE.prompt
							: row.kind === 'text'
								? ''
								: EXAMPLE.recording}
						value={row.value}
						{disabled}
						oninput={(e) =>
							onchange(
								itemsFromRows(prompts.map((r, j) => (j === i ? { ...r, value: e.currentTarget.value } : r)))
							)}
					/>
				{/if}
				{@render removeButton(i, label)}
				{#if row.kind === 'prompt' && hasPlaceholders(row)}
					<Input
						class="row-wide"
						aria-label={t('callflows.item_vars_of', { n: String(i + 1) })}
						placeholder={t('callflows.item_vars_placeholder')}
						value={row.vars}
						{disabled}
						oninput={(e) =>
							onchange(
								itemsFromRows(prompts.map((r, j) => (j === i ? { ...r, vars: e.currentTarget.value } : r)))
							)}
					/>
				{/if}
			</div>
		{/each}
		{#if errorText}<p class="row-error">{errorText}</p>{/if}
		<Button
			size="sm"
			icon={ICONS.add}
			{disabled}
			onclick={() => onchange(itemsFromRows([...prompts, { kind: 'prompt', value: '', vars: '' }]))}
			>{t('callflows.add_item')}</Button
		>
	</fieldset>
{:else if field.kind === 'branches'}
	{@const rows = list<{ id: string; label: string; when: string }>(value)}
	<fieldset class="rows">
		<legend>{label}</legend>
		{#each rows as row, i (i)}
			<div class="row">
				<Input
					aria-label={t('callflows.branch_label_of', { n: String(i + 1) })}
					placeholder={t('callflows.branch_label_placeholder')}
					value={row.label}
					{disabled}
					oninput={(e) => setRow(rows, i, { label: e.currentTarget.value })}
				/>
				<Input
					aria-label={t('callflows.branch_id_of', { n: String(i + 1) })}
					value={row.id}
					width="short"
					{disabled}
					oninput={(e) => setRow(rows, i, { id: e.currentTarget.value })}
				/>
				{@render removeButton(i, label)}
				<Input
					class="row-wide"
					aria-label={t('callflows.branch_when_of', { n: String(i + 1) })}
					placeholder={EXAMPLE.when}
					value={row.when}
					{disabled}
					oninput={(e) => setRow(rows, i, { when: e.currentTarget.value })}
				/>
			</div>
		{/each}
		{#if errorText}<p class="row-error">{errorText}</p>{/if}
		<Button
			size="sm"
			icon={ICONS.add}
			{disabled}
			onclick={() => {
				const taken = new Set(rows.map((r) => r.id));
				let n = rows.length + 1;
				while (taken.has(`branch_${n}`)) n++;
				rowsChange([...rows, { id: `branch_${n}`, label: '', when: 'true' }]);
			}}>{t('callflows.add_branch')}</Button
		>
	</fieldset>
{:else if field.kind === 'assignments' || field.kind === 'extracts'}
	{@const rows = list<Record<string, string>>(value)}
	{@const second = field.kind === 'assignments' ? 'value' : 'path'}
	<fieldset class="rows">
		<legend>{label}</legend>
		{#each rows as row, i (i)}
			<div class="row">
				<Select
					aria-label={t('callflows.row_variable_of', { n: String(i + 1) })}
					options={variableOptions}
					value={row.variable ?? ''}
					{disabled}
					onchange={(e) => setRow(rows, i, { variable: e.currentTarget.value })}
				/>
				<Input
					aria-label={field.kind === 'assignments'
						? t('callflows.row_value_of', { n: String(i + 1) })
						: t('callflows.row_path_of', { n: String(i + 1) })}
					placeholder={field.kind === 'assignments' ? EXAMPLE.value : EXAMPLE.path}
					value={row[second] ?? ''}
					{disabled}
					oninput={(e) => setRow(rows, i, { [second]: e.currentTarget.value })}
				/>
				{@render removeButton(i, label)}
			</div>
		{/each}
		{#if field.kind === 'extracts'}<p class="row-hint">{t('callflows.hint.extract')}</p>{/if}
		{#if errorText}<p class="row-error">{errorText}</p>{/if}
		<Button
			size="sm"
			icon={ICONS.add}
			{disabled}
			onclick={() => rowsChange([...rows, { variable: '', [second]: '' }])}>{t('callflows.add_row')}</Button
		>
	</fieldset>
{:else if field.kind === 'headers'}
	{@const rows = list<{ name: string; value: string }>(value)}
	<fieldset class="rows">
		<legend>{label}</legend>
		{#each rows as row, i (i)}
			<div class="row">
				<Input
					aria-label={t('callflows.header_name_of', { n: String(i + 1) })}
					placeholder={EXAMPLE.header}
					value={row.name}
					{disabled}
					oninput={(e) => setRow(rows, i, { name: e.currentTarget.value })}
				/>
				<Input
					aria-label={t('callflows.header_value_of', { n: String(i + 1) })}
					placeholder={EXAMPLE.headerValue}
					value={row.value}
					{disabled}
					oninput={(e) => setRow(rows, i, { value: e.currentTarget.value })}
				/>
				{@render removeButton(i, label)}
			</div>
		{/each}
		{#if errorText}<p class="row-error">{errorText}</p>{/if}
		<Button
			size="sm"
			icon={ICONS.add}
			{disabled}
			onclick={() => rowsChange([...rows, { name: '', value: '' }])}>{t('callflows.add_header')}</Button
		>
	</fieldset>
{:else if field.kind === 'times'}
	{@const rows = list<{ days: number[]; from: string; to: string }>(value)}
	<fieldset class="rows">
		<legend>{label}</legend>
		{#each rows as row, i (i)}
			<div class="row row-times">
				<div class="days" role="group" aria-label={t('callflows.days_of', { n: String(i + 1) })}>
					{#each DAYS as d (d)}
						<Checkbox
							label={formatWeekday(d % 7, { short: true, words: true })}
							inline
							checked={(row.days ?? []).includes(d)}
							{disabled}
							onchange={(e) => {
								const set = new Set(row.days ?? []);
								if (e.currentTarget.checked) set.add(d);
								else set.delete(d);
								setRow(rows, i, { days: DAYS.filter((x) => set.has(x)) });
							}}
						/>
					{/each}
				</div>
				<Input
					type="time"
					aria-label={t('callflows.time_from_of', { n: String(i + 1) })}
					value={row.from}
					{disabled}
					oninput={(e) => setRow(rows, i, { from: e.currentTarget.value })}
				/>
				<Input
					type="time"
					aria-label={t('callflows.time_to_of', { n: String(i + 1) })}
					value={row.to}
					{disabled}
					oninput={(e) => setRow(rows, i, { to: e.currentTarget.value })}
				/>
				{@render removeButton(i, label)}
			</div>
		{/each}
		{#if errorText}<p class="row-error">{errorText}</p>{/if}
		<Button
			size="sm"
			icon={ICONS.add}
			{disabled}
			onclick={() => rowsChange([...rows, { days: [1, 2, 3, 4, 5], from: '08:00', to: '17:00' }])}
			>{t('callflows.add_time')}</Button
		>
	</fieldset>
{:else if field.kind === 'dates'}
	{@const rows = list<{ from: string; to: string }>(value)}
	<fieldset class="rows">
		<legend>{label}</legend>
		{#each rows as row, i (i)}
			<div class="row">
				<Input
					type="date"
					aria-label={t('callflows.date_from_of', { n: String(i + 1) })}
					value={row.from}
					{disabled}
					oninput={(e) => setRow(rows, i, { from: e.currentTarget.value })}
				/>
				<Input
					type="date"
					aria-label={t('callflows.date_to_of', { n: String(i + 1) })}
					value={row.to}
					{disabled}
					oninput={(e) => setRow(rows, i, { to: e.currentTarget.value })}
				/>
				{@render removeButton(i, label)}
			</div>
		{/each}
		{#if errorText}<p class="row-error">{errorText}</p>{/if}
		<Button size="sm" icon={ICONS.add} {disabled} onclick={() => rowsChange([...rows, { from: '', to: '' }])}
			>{t('callflows.add_date')}</Button
		>
	</fieldset>
{:else}
	<!-- The number hint is about the transfer's template, not a lookup's expression -->
	<Field {label} {hint} error={errorText} required={field.required}>
		{#snippet children(f)}
			{#if multiline}
				<Textarea
					{...f}
					rows={4}
					value={str(value)}
					{disabled}
					oninput={(e) => onchange(e.currentTarget.value)}
				/>
			{:else}
				<Input {...f} value={str(value)} {disabled} oninput={(e) => onchange(e.currentTarget.value)} />
			{/if}
		{/snippet}
	</Field>
{/if}

<style>
	fieldset {
		border: none;
		margin: 0 0 var(--space-4);
		padding: 0;
		min-inline-size: 0;
	}
	legend {
		font-weight: var(--strong);
		margin-block-end: var(--space-2);
		padding: 0;
	}
	.keys-grid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(5.5rem, 1fr));
		gap: var(--space-1) var(--space-3);
	}
	.vars-grid {
		grid-template-columns: repeat(auto-fill, minmax(min(12rem, 100%), 1fr));
		overflow-wrap: anywhere;
	}
	.row {
		display: grid;
		grid-template-columns: minmax(0, 1fr) minmax(0, 1.4fr) auto;
		gap: var(--space-2);
		align-items: center;
		margin-block-end: var(--space-2);
		padding-block-end: var(--space-2);
		border-block-end: 1px solid var(--rule);
	}
	.row :global(.row-wide) {
		grid-column: 1 / -1;
	}
	/* A narrow panel puts the prompt on a line of its own, below its kind
	   and the remove button, so a long prompt name is not cut off (#1694) */
	.prompt-list {
		container-type: inline-size;
	}
	@container (max-width: 32rem) {
		.prompt-row {
			grid-template-columns: minmax(0, 1fr) auto;
		}
		.prompt-row > :global(:nth-child(2)) {
			grid-column: 1 / -1;
			grid-row: 2;
		}
	}
	.row-times {
		grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) auto;
	}
	.days {
		grid-column: 1 / -1;
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-3);
	}
	.row-error {
		color: var(--danger);
		font-size: var(--text-sm);
		margin: 0 0 var(--space-2);
	}
	.row-hint {
		color: var(--text-muted);
		font-size: var(--text-sm);
		margin: 0 0 var(--space-2);
	}
</style>
