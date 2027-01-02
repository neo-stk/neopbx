<!--
  One setting of a node in the properties panel, edited by its kind (the
  catalogue's Field.kind): text, numbers, switches, choices, keys of the
  keypad, a destination, the flow's variables, and lists of rows for
  assignments, headers, values taken out of an answer, times and dates;
  what a step says is SayField, a condition's branches ConditionField. The server's findings about the setting show under it.
  Every change goes to onchange with the whole new value.
-->
<script lang="ts">
	import type { Destination } from '#lib/api/trunks.ts';
	import type { Field as CatalogueField, Finding, FlowNode, Variable } from '#lib/api/callflows.ts';
	import AnnouncementPicker from '#lib/announcements/AnnouncementPicker.svelte';
	import DestinationPicker from '#lib/callrules/DestinationPicker.svelte';
	import MusicClassPicker from '#lib/media/MusicClassPicker.svelte';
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
	import { choiceLabel, DAYS, EXAMPLE, fieldHint, fieldLabel, SOUND_CHOICE_KEY, textOf } from './labels.ts';
	import { soundPath, type DiscordSound } from '#lib/api/discord.ts';
	import { findingsOfField, KEYS } from './model.ts';
	import { isAttachment } from './restricted.ts';
	import SayField from './SayField.svelte';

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
		/** The variables that hold a message, and the built-in values, for what a step says */
		recordings?: readonly string[];
		builtins?: readonly string[];
		/** The catalogue's prompts by what they say; without them a prompt is typed as its key */
		promptOptions?: Option[];
		/** The queues the flow may check, for queue settings */
		queues?: Option[];
		/** The Discord channels the flow may connect a call to */
		discordChannels?: Option[];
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
		recordings = [],
		builtins = [],
		promptOptions = [],
		queues = [],
		discordChannels = [],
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

{#if ['variable', 'assignments', 'extracts'].includes(field.kind)}
	<datalist id={`${listId}-vars`}>
		{#each variables as v (v.name)}<option value={v.name}></option>{/each}
	</datalist>
{/if}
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
{:else if field.kind === 'variable' && !attachment}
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
	<!-- A call that rings in Discord sounds like one, whatever a caller of the channel hears otherwise -->
	{@const rings = node.type === 'discord' && field.name === 'waiting' && node.config.enter === 'ring'}
	<!-- A step from before the setting has none until somebody chooses -->
	{@const unset = field.name === 'reach' && !value ? [{ value: '', label: t('callflows.pick') }] : []}
	{@const options = [
		...unset,
		...(field.name === 'provider' ? providers : (field.options ?? []))
			.filter((o) => o || !rings)
			.map((o) => ({ value: o, label: choiceLabel(o) }))
	]}
	<Field
		{label}
		hint={field.name === 'reach' && value !== 'outside' ? undefined : fieldHint(field.name)}
		error={errorText}
		width={node.type === 'discord' ? undefined : field.name === 'record' ? 'host' : 'medium'}
		required={field.required}
	>
		{#snippet children(f)}<Select
				{...f}
				{options}
				value={str(value) || (rings ? 'ringing' : '')}
				{disabled}
				onchange={(e) => onchange(e.currentTarget.value)}
			/>{/snippet}
	</Field>
{:else if field.kind === 'welcome'}
	<Field {label} error={errorText}>
		{#snippet children(f)}<AnnouncementPicker
				{...f}
				choices={(field.options ?? []).map((o) => ({ value: o, label: choiceLabel(o) }))}
				department={departmentId}
				value={str(value)}
				{disabled}
				{onchange}
			/>{/snippet}
	</Field>
{:else if field.kind === 'sound'}
	<Field {label} error={errorText}>
		{#snippet children(f)}<AnnouncementPicker
				{...f}
				choices={(field.options ?? []).map((o) => ({
					value: o,
					label: textOf(SOUND_CHOICE_KEY, o),
					sound: o === 'standard' ? soundPath(field.name.replace('sound_', '') as DiscordSound) : undefined
				}))}
				department={departmentId}
				value={str(value)}
				{disabled}
				{onchange}
			/>{/snippet}
	</Field>
{:else if field.kind === 'music_class'}
	<Field {label} error={errorText}>
		{#snippet children(f)}<MusicClassPicker
				{...f}
				none={t('callflows.choice.as_channel')}
				value={str(value)}
				{disabled}
				{onchange}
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
				{disabled}
				department={departmentId}
				without={node.type === 'transfer' ? 'discord_channel' : undefined}
				value={(value as Destination | null) ?? null}
				onchange={(d) => onchange(d)}
			/>{/snippet}
	</Field>
{:else if ['schedule', 'extension', 'queue', 'discord_channel', 'flow'].includes(field.kind)}
	{@const options = [
		{
			value: '',
			label: field.kind === 'queue' && !field.required ? t('callflows.all_queues') : t('callflows.pick')
		},
		...(field.kind === 'schedule'
			? schedules
			: field.kind === 'queue'
				? queues
				: field.kind === 'discord_channel'
					? discordChannels
					: field.kind === 'flow'
						? flows
						: extensions)
	]}
	<Field
		{label}
		error={errorText}
		width={field.kind === 'discord_channel' ? undefined : 'host'}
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
	<SayField
		{label}
		{value}
		{promptOptions}
		{recordings}
		values={[...variables.map((v) => v.name), ...builtins]}
		error={errorText}
		missing={errors.flatMap((f) =>
			f.code === 'prompt_placeholder_invalid' && f.params.name
				? [{ line: Number(f.field.split('.')[1]) || 0, name: f.params.name }]
				: []
		)}
		{disabled}
		{onchange}
	/>
{:else if field.kind === 'assignments' || field.kind === 'extracts'}
	{@const rows = list<Record<string, string>>(value)}
	{@const second = field.kind === 'assignments' ? 'value' : 'path'}
	<fieldset class="rows">
		<legend>{label}</legend>
		{#each rows as row, i (i)}
			<div class="row">
				<Input
					aria-label={t('callflows.row_variable_of', { n: String(i + 1) })}
					placeholder={t('callflows.row_variable')}
					list={`${listId}-vars`}
					autocomplete="off"
					spellcheck={false}
					value={row.variable ?? ''}
					{disabled}
					onchange={(e) => setRow(rows, i, { variable: e.currentTarget.value.trim() })}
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
