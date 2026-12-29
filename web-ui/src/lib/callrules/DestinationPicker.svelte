<!--
  Where a call goes: a select of every destination the person may see
  (GET /api/destinations), the number space's internal numbers with their
  owner's name. It knows no kind by itself, so a destination kind a later
  feature adds (ring group, queue, voicemail) appears here once it takes
  numbers; KIND_KEY gives the kinds the console has words for. Inside a
  Field: <DestinationPicker {...f} bind:value />. With none, the first
  choice is "Nowhere" (the trunk's default destination takes the call).
  department narrows the choice to one department's destinations; usedBy to
  what a record of that department may point at, which only multi-company
  mode limits.
-->
<script lang="ts">
	import { listDestinations, type Destination, type DestinationOption } from '#lib/api/trunks.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Select from '#lib/ui/Select.svelte';
	import { KIND_KEY, destinationParts } from './callrules.ts';

	interface Props {
		value: Destination | null;
		/** The label of the empty choice; without it a destination must be picked */
		none?: string;
		department?: string;
		usedBy?: string;
		id?: string;
		'aria-label'?: string;
		describedby?: string | undefined;
		invalid?: boolean;
		disabled?: boolean;
		/** A kind that is picked elsewhere; a value of it stays shown */
		without?: string | undefined;
		/** The record itself, which cannot send a call to itself */
		self?: Destination | null;
		/** The destinations to pick from, when the page loaded them once for several pickers */
		choices?: DestinationOption[];
		onchange?: (value: Destination | null) => void;
	}

	let {
		value = $bindable(),
		none,
		department,
		usedBy,
		id,
		'aria-label': ariaLabel,
		describedby,
		invalid = false,
		disabled = false,
		without,
		self = null,
		choices: given,
		onchange
	}: Props = $props();

	let options = $state.raw<DestinationOption[]>([]);
	let failed = $state(false);

	$effect(() => {
		if (given) return;
		const ctrl = new AbortController();
		const query = {
			...(department && { department_id: department }),
			...(usedBy && { for_department: usedBy })
		};
		listDestinations(query, ctrl.signal).then(
			(list) => {
				options = list;
				failed = false;
			},
			(err: unknown) => {
				if (!(err instanceof DOMException)) failed = true;
			}
		);
		return () => ctrl.abort();
	});

	const key = (d: Destination | null) => (d ? `${d.kind}:${d.id}` : '');

	function label(o: DestinationOption): string {
		const p = destinationParts(o);
		const kind = p.kindKey ? t(p.kindKey) : p.kind;
		if (!p.name || p.name === p.number) return `${kind} ${p.number}`.trim();
		if (!p.number) return `${kind} ${p.name}`;
		return t('callrules.dest_option', {
			kind,
			number: p.number,
			name: p.name
		});
	}

	const from = $derived(
		(given ?? options).filter(
			(o) =>
				(value?.kind === o.kind && value.id === o.id) ||
				(o.kind !== without && !(self?.kind === o.kind && self.id === o.id))
		)
	);

	const items = $derived.by(() => {
		const list: { value: string; label: string }[] = [];
		if (none !== undefined || !value) list.push({ value: '', label: none ?? t('callrules.dest_pick') });
		for (const o of from) list.push({ value: `${o.kind}:${o.id}`, label: label(o) });
		// A destination the person cannot see stays shown as it is
		const v = value;
		if (v && !from.some((o) => o.kind === v.kind && o.id === v.id)) {
			const kindKey = KIND_KEY[v.kind];
			list.push({
				value: key(v),
				label: t('callrules.dest_hidden', { kind: kindKey ? t(kindKey) : v.kind, id: v.id })
			});
		}
		return list;
	});

	function pick(raw: string) {
		if (!raw) value = null;
		else {
			const at = raw.indexOf(':');
			value = { kind: raw.slice(0, at), id: raw.slice(at + 1) };
		}
		onchange?.(value);
	}
</script>

<Select
	{id}
	aria-label={ariaLabel}
	{describedby}
	invalid={invalid || failed}
	{disabled}
	options={items}
	value={key(value)}
	onchange={(e) => pick(e.currentTarget.value)}
/>
{#if failed}<p class="picker-failed">{t('callrules.dest_load_failed')}</p>{/if}

<style>
	.picker-failed {
		margin: var(--space-1) 0 0;
		color: var(--danger);
		font-size: var(--text-sm);
	}
</style>
