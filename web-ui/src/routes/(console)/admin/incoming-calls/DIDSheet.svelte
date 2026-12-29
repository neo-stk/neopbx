<!--
  Add numbers from outside (number.edit): one number, or a range from
  first to last as a provider hands them out (POST /api/dids/range, all
  or none, at most 1000). Or change one: its trunk, department, name and
  where its calls go. In multi-company mode the server refuses a
  destination of another company (destination_invalid). A department
  role may only put numbers on trunks its department may use; the server
  says so (trunk_not_assigned).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import type { Department } from '#lib/api/departments.ts';
	import {
		createDID,
		createDIDRange,
		updateDID,
		type DID,
		type Destination,
		type Trunk
	} from '#lib/api/trunks.ts';
	import DestinationPicker from '#lib/callrules/DestinationPicker.svelte';
	import { showNameOptions, type ShowName } from '#lib/callrules/show-name.ts';
	import { formatNumber, formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { startDepartments } from '#lib/people/start-department.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import { StepUpCancelled, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { MAX_RANGE, rangeSize, toE164 } from '#lib/trunks/trunks.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import SegmentedFilter from '#lib/ui/SegmentedFilter.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		/** null adds numbers */
		did: DID | null;
		trunks: Trunk[];
		departments: Department[];
		/** The trunk a new number goes on, when the list shows one */
		trunkId?: string;
		onclose: () => void;
		onsaved: () => void;
	}

	let { did, trunks, departments, trunkId = '', onclose, onsaved }: Props = $props();

	const adding = untrack(() => did === null);
	let mode = $state<'single' | 'range'>('single');

	const RANGE_TEXT: Record<string, string> = {
		invalid: 'numbers.range_invalid',
		length: 'numbers.range_length',
		order: 'numbers.range_order',
		size: 'numbers.range_size'
	};

	interface Values {
		number: string;
		first: string;
		last: string;
		trunk_id: string;
		department_id: string;
		name: string;
		show_name: ShowName;
		destination: Destination | null;
	}

	/** A new number goes where the person may add one */
	const mine = $derived(startDepartments('number.edit', departments));
	const start = $derived(adding ? mine.start : '');

	const form = createForm<Values>({
		initial: untrack(() => ({
			number: did ? formatPhone(did.number) : '',
			first: '',
			last: '',
			trunk_id: did?.trunk_id ?? (trunkId || trunks[0]?.id || ''),
			department_id: did?.department_id ?? '',
			name: did?.name ?? '',
			show_name: did?.show_name ?? 'off',
			destination: did?.destination ?? null
		})),
		validate: (v) => {
			const range = rangeSize(v.first, v.last);
			return {
				number: mode === 'single' && !toE164(v.number) ? t('numbers.number_invalid') : undefined,
				last:
					mode === 'range' && adding && range.problem
						? t(RANGE_TEXT[range.problem] ?? 'numbers.range_invalid', { max: formatNumber(MAX_RANGE) })
						: undefined,
				trunk_id: v.trunk_id ? undefined : t('numbers.trunk_required')
			};
		},
		submit: async (v) => {
			const department = v.department_id || start;
			const common = {
				trunk_id: v.trunk_id,
				name: v.name.trim(),
				show_name: v.show_name,
				destination: v.destination,
				...(department ? { department_id: department } : {})
			};
			if (did) {
				let saved: DID;
				try {
					// A move that keeps recordings for less needs a step-up (#2891)
					saved = await withStepUp(() =>
						updateDID(did.id, { ...common, number: toE164(v.number) ?? v.number })
					);
				} catch (err) {
					if (err instanceof StepUpCancelled) return;
					throw err;
				}
				toast.success(t('numbers.saved_done', { number: phoneText(saved.number) }));
			} else if (mode === 'range') {
				const made = await createDIDRange({
					...common,
					first: toE164(v.first) ?? '',
					last: toE164(v.last) ?? ''
				});
				toast.success(t('numbers.range_done', { count: formatNumber(made.length) }));
			} else {
				const saved = await createDID({ ...common, number: toE164(v.number) ?? '' });
				toast.success(t('numbers.added_done', { number: phoneText(saved.number) }));
			}
			onsaved();
			onclose();
		}
	});

	const count = $derived(rangeSize(form.values.first, form.values.last));
	const trunkOptions = $derived(trunks.map((tr) => ({ value: tr.id, label: tr.name })));
	const departmentOptions = $derived([
		...(adding && !start ? [{ value: '', label: t('numbers.department_default') }] : []),
		...(adding ? mine.list : departments).map((d) => ({ value: d.id, label: d.name }))
	]);
</script>

<Sheet
	class="did-sheet"
	title={adding
		? t('numbers.add_title')
		: t('numbers.edit_title', { number: did ? phoneText(did.number) : '' })}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		{#if adding}
			<SegmentedFilter
				label={t('numbers.add_how')}
				options={[
					{ value: 'single', label: t('numbers.single') },
					{ value: 'range', label: t('numbers.range') }
				]}
				bind:value={mode}
			/>
		{/if}
		{#if mode === 'single'}
			<Field label={t('numbers.number')} hint={t('numbers.number_hint')} error={form.errors.number} required>
				{#snippet children(f)}<Input
						{...f}
						data-autofocus
						inputmode="tel"
						placeholder="+49 30 23125 000"
						bind:value={form.values.number}
					/>{/snippet}
			</Field>
		{:else}
			<div class="range">
				<Field label={t('numbers.first')} required>
					{#snippet children(f)}<Input
							{...f}
							inputmode="tel"
							placeholder="+49 30 23125 100"
							bind:value={form.values.first}
						/>{/snippet}
				</Field>
				<Field label={t('numbers.last')} error={form.errors.last} required>
					{#snippet children(f)}<Input
							{...f}
							inputmode="tel"
							placeholder="+49 30 23125 199"
							bind:value={form.values.last}
						/>{/snippet}
				</Field>
			</div>
			{#if count.count}<p class="note" aria-live="polite">
					{t('numbers.range_count', { count: formatNumber(count.count) })}
				</p>{/if}
		{/if}
		<Field label={t('numbers.trunk')} error={form.errors.trunk_id} required width="host">
			{#snippet children(f)}<Select
					{...f}
					options={trunkOptions}
					bind:value={form.values.trunk_id}
				/>{/snippet}
		</Field>
		{#if (adding ? mine.list : departments).length > 1}
			<Field label={t('numbers.department')} hint={t('numbers.department_hint')} width="host">
				{#snippet children(f)}<Select
						{...f}
						options={departmentOptions}
						bind:value={() => form.values.department_id || start, (id) => (form.values.department_id = id)}
					/>{/snippet}
			</Field>
		{/if}
		<Field label={t('numbers.name')} hint={t('numbers.name_hint')}>
			{#snippet children(f)}<Input {...f} bind:value={form.values.name} />{/snippet}
		</Field>
		{#if form.values.name.trim()}
			<Field label={t('numbers.show_name')} hint={t('numbers.show_name_hint')} width="host">
				{#snippet children(f)}<Select
						{...f}
						options={showNameOptions(t)}
						bind:value={form.values.show_name}
					/>{/snippet}
			</Field>
		{/if}
		<Field label={t('numbers.destination')} hint={t('numbers.destination_hint')}>
			{#snippet children(f)}<DestinationPicker
					{...f}
					none={t('numbers.destination_trunk')}
					bind:value={form.values.destination}
				/>{/snippet}
		</Field>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{adding ? t('numbers.add') : t('numbers.save')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.range {
		display: flex;
		flex-wrap: wrap;
		gap: 0 var(--space-4);
		margin-block-start: var(--space-3);
	}
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
