<!--
  The settings of the whole flow, part of the draft: its variables (name,
  type, starting value), the time zone of its date and time conditions,
  the language of its prompts, where the call goes when the flow fails or
  reaches a limit, and the limits of one call. Apply puts them into the
  draft; Save draft keeps them.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import type { Catalogue, FlowDocument, Limits, Variable } from '#lib/api/callflows.ts';
	import type { Destination } from '#lib/api/trunks.ts';
	import DestinationPicker from '#lib/callrules/DestinationPicker.svelte';
	import { freeVariable } from './edits.ts';
	import { formatNumber, formatWords } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { ICONS } from '#lib/util/display.ts';

	interface Props {
		doc: FlowDocument;
		catalogue: Catalogue | null;
		departmentId: string;
		readonly?: boolean;
		onclose: () => void;
		onapply: (doc: FlowDocument) => void;
	}

	let { doc, catalogue, departmentId, readonly = false, onclose, onapply }: Props = $props();

	// The sheet edits a copy; Apply hands it back.
	const start = untrack(() => doc);
	let variables = $state<Variable[]>(structuredClone($state.snapshot(start.variables)));
	let timeZone = $state(start.time_zone);
	let language = $state(start.language);
	let fallback = $state<Destination | null>(start.fallback);
	let limits = $state<Limits>({ ...start.limits });
	let problem = $state('');

	const typeOptions = $derived([
		{ value: 'string', label: t('callflows.var_type_string') },
		{ value: 'number', label: t('callflows.var_type_number') },
		{ value: 'boolean', label: t('callflows.var_type_boolean') }
	]);
	const languageOptions = $derived([
		{ value: '', label: t('callflows.language_department') },
		...(session.raw?.lang.available ?? []).map((l) => ({ value: l.code, label: l.native }))
	]);

	const LIMITS: { name: keyof Limits; key: string }[] = [
		{ name: 'max_steps', key: 'callflows.limit_steps' },
		{ name: 'max_seconds', key: 'callflows.limit_seconds' },
		{ name: 'max_requests', key: 'callflows.limit_requests' },
		{ name: 'max_mails', key: 'callflows.limit_mails' },
		{ name: 'max_calls', key: 'callflows.limit_calls' }
	];

	function apply() {
		const names = variables.map((v) => v.name.trim());
		if (names.some((n) => !/^[a-z][a-z0-9_]{0,39}$/.test(n)) || new Set(names).size !== names.length) {
			problem = t('callflows.var_names_invalid');
			return;
		}
		onapply({
			...doc,
			variables: variables.map((v) => ({ ...v, name: v.name.trim() })),
			time_zone: timeZone.trim(),
			language,
			fallback,
			limits: { ...limits }
		});
		onclose();
	}
</script>

<Sheet class="document-sheet" title={t('callflows.document_title')} {onclose}>
	<h3 class="sub">{t('callflows.variables')}</h3>
	<p class="about">{t('callflows.variables_about')}</p>
	{#each variables as v, i (i)}
		<div class="var-row">
			<Input
				aria-label={t('callflows.var_name_of', { n: String(i + 1) })}
				bind:value={v.name}
				disabled={readonly}
			/>
			<Select
				aria-label={t('callflows.var_type_of', { n: String(i + 1) })}
				options={typeOptions}
				bind:value={v.type}
				disabled={readonly}
			/>
			<Input
				aria-label={t('callflows.var_default_of', { n: String(i + 1) })}
				placeholder={t('callflows.var_default')}
				bind:value={v.default}
				disabled={readonly}
			/>
			<IconButton
				icon={ICONS.delete}
				label={t('callflows.remove_row', { what: t('callflows.variables'), n: String(i + 1) })}
				disabled={readonly}
				onclick={() => (variables = variables.filter((_, j) => j !== i))}
			/>
		</div>
	{/each}
	{#if !readonly}
		<Button
			size="sm"
			icon={ICONS.add}
			onclick={() =>
				(variables = [
					...variables,
					{ name: freeVariable({ ...doc, variables }, 'var'), type: 'string', default: '' }
				])}>{t('callflows.add_variable')}</Button
		>
	{/if}
	{#if catalogue?.builtins.length}
		<p class="about builtins">
			{t('callflows.builtins', { names: formatWords(catalogue.builtins.map((b) => b.name)) })}
		</p>
	{/if}

	<h3 class="sub">{t('callflows.behaviour')}</h3>
	<Field label={t('callflows.time_zone')} hint={t('callflows.time_zone_hint')} width="medium">
		{#snippet children(f)}<Input {...f} bind:value={timeZone} disabled={readonly} />{/snippet}
	</Field>
	<Field label={t('callflows.language')} width="medium">
		{#snippet children(f)}<Select
				{...f}
				options={languageOptions}
				bind:value={language}
				disabled={readonly}
			/>{/snippet}
	</Field>
	<Field label={t('callflows.fallback')} hint={t('callflows.fallback_hint')}>
		{#snippet children(f)}<DestinationPicker
				id={f.id}
				describedby={f.describedby}
				department={departmentId}
				none={t('callflows.fallback_none')}
				value={fallback}
				onchange={(d) => (fallback = d)}
			/>{/snippet}
	</Field>

	<h3 class="sub">{t('callflows.limits')}</h3>
	<p class="about">{t('callflows.limits_about')}</p>
	{#each LIMITS as l (l.name)}
		<Field
			label={t(l.key)}
			hint={t('callflows.limit_hint', {
				default: formatNumber(catalogue?.default_limits[l.name] ?? 0),
				max: formatNumber(catalogue?.max_limits[l.name] ?? 0)
			})}
			width="short"
		>
			{#snippet children(f)}<Input
					{...f}
					type="number"
					min={0}
					max={catalogue?.max_limits[l.name]}
					bind:value={limits[l.name]}
					disabled={readonly}
				/>{/snippet}
		</Field>
	{/each}
	{#if problem}<p class="problem" role="alert">{problem}</p>{/if}
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		{#if !readonly}<Button variant="primary" onclick={apply}>{t('callflows.apply')}</Button>{/if}
	{/snippet}
</Sheet>

<style>
	.sub {
		margin: var(--space-5) 0 var(--space-2);
		font-size: var(--text-md);
	}
	.sub:first-child {
		margin-block-start: 0;
	}
	.about {
		color: var(--text-muted);
		margin: 0 0 var(--space-3);
	}
	.builtins {
		margin-block-start: var(--space-3);
		font-size: var(--text-sm);
	}
	.var-row {
		display: grid;
		grid-template-columns: minmax(0, 1.2fr) minmax(0, 1fr) minmax(0, 1fr) auto;
		gap: var(--space-2);
		align-items: center;
		margin-block-end: var(--space-2);
	}
	.problem {
		color: var(--danger);
	}
</style>
