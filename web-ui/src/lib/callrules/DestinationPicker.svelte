<!--
  Where a call goes: a field that searches the destinations the person may
  see (GET /api/destinations) by number and name and loads them page by
  page, the number space's internal numbers with their owner's name. It
  knows no kind by itself, so a destination kind a later
  feature adds (ring group, queue, voicemail) appears here once it takes
  numbers; KIND_KEY gives the kinds the console has words for. Inside a
  Field: <DestinationPicker {...f} bind:value />. With none, the first
  choice is "Nowhere" (the trunk's default destination takes the call).
  department narrows the choice to one department's destinations; usedBy to
  what a record of that department may point at, which only multi-company
  mode limits.
-->
<script lang="ts">
	import {
		destinationPage,
		listDestinations,
		type Destination,
		type DestinationOption
	} from '#lib/api/trunks.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Combobox, { type ComboboxOption, type ComboboxPage } from '#lib/ui/Combobox.svelte';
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
		onchange
	}: Props = $props();

	const PAGE = 50;

	const scope = $derived({
		...(department && { department_id: department }),
		...(usedBy && { for_department: usedBy })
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

	const is = (o: DestinationOption, d: Destination | null) => d?.kind === o.kind && d.id === o.id;
	/** Not to be picked here; one that is set stays shown */
	const leftOut = (o: DestinationOption) => !is(o, value) && (o.kind === without || is(o, self));
	const option = (o: DestinationOption): ComboboxOption => ({ value: `${o.kind}:${o.id}`, label: label(o) });

	// The name of the destination that is set, which no page of the list may have yet
	const ref = $derived(key(value));
	let named = $state.raw<DestinationOption | null>(null);
	/** The one that is set, when the server shows the person no such destination */
	let hidden = $state('');
	let failed = $state(false);
	/** What the open list went through, for the name of the one that is picked */
	let seen: DestinationOption[] = [];
	$effect(() => {
		const wanted = ref;
		if (!wanted || (named && key(named) === wanted)) return;
		const ctrl = new AbortController();
		listDestinations({ ...scope, ref: wanted, limit: 1 }, ctrl.signal).then(
			(list) => {
				named = list[0] ?? null;
				hidden = named ? '' : wanted;
				failed = false;
			},
			() => (failed = !ctrl.signal.aborted)
		);
		return () => ctrl.abort();
	});

	const selected = $derived.by((): ComboboxOption | null => {
		if (!value) return none === undefined ? null : { value: '', label: none };
		const v = value;
		if (named && is(named, v)) return option(named);
		if (hidden !== ref) return null;
		// One the person cannot see stays shown as it is
		const kindKey = KIND_KEY[v.kind];
		return {
			value: key(v),
			label: t('callrules.dest_hidden', { kind: kindKey ? t(kindKey) : v.kind, id: v.id })
		};
	});

	async function load(q: string, offset: number, signal: AbortSignal): Promise<ComboboxPage> {
		const first = !q && !offset && none !== undefined ? [{ value: '', label: none }] : [];
		const page = await destinationPage({ ...scope, q, limit: PAGE, offset }, signal);
		seen = offset ? [...seen, ...page.items] : page.items;
		return {
			items: [...first, ...page.items.filter((o) => !leftOut(o)).map(option)],
			total: page.total,
			read: page.items.length
		};
	}

	function pick(raw: string) {
		if (!raw) value = null;
		else {
			named = seen.find((o) => `${o.kind}:${o.id}` === raw) ?? null;
			const at = raw.indexOf(':');
			value = { kind: raw.slice(0, at), id: raw.slice(at + 1) };
		}
		onchange?.(value);
	}
</script>

<Combobox
	{id}
	aria-label={ariaLabel}
	{describedby}
	invalid={invalid || failed}
	{disabled}
	placeholder={t('callrules.dest_pick')}
	value={ref}
	{selected}
	{load}
	onchange={(o) => pick(o.value)}
/>
{#if failed}<p class="picker-failed">{t('callrules.dest_load_failed')}</p>{/if}

<style>
	.picker-failed {
		margin: var(--space-1) 0 0;
		color: var(--danger);
		font-size: var(--text-sm);
	}
</style>
