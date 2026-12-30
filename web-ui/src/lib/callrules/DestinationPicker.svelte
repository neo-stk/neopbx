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
  mode limits; kinds to some kinds, and with one kind the names go without it.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		destinationPage,
		type Destination,
		type DestinationOption,
		type DestinationSource
	} from '#lib/api/trunks.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Combobox, { type ComboboxOption, type ComboboxPage } from '#lib/ui/Combobox.svelte';
	import type { FieldWidth } from '#lib/ui/Field.svelte';
	import { KIND_KEY, destinationParts } from './callrules.ts';

	interface Props {
		value: Destination | null;
		/** The label of the empty choice; without it a destination must be picked */
		none?: string | undefined;
		/** The kinds to pick from; every kind without it */
		kinds?: readonly string[] | undefined;
		/** Where the destinations come from, when the server has a list for this place */
		source?: DestinationSource;
		department?: string;
		usedBy?: string;
		id?: string | undefined;
		'aria-label'?: string | undefined;
		placeholder?: string;
		/** What stands for a destination the server shows the person nothing of */
		unseen?: string;
		describedby?: string | undefined;
		invalid?: boolean;
		disabled?: boolean;
		small?: boolean;
		width?: FieldWidth | undefined;
		class?: string;
		/** A kind that is picked elsewhere; a value of it stays shown */
		without?: string | undefined;
		/** Not to be picked here, such as the record itself; one that is set stays shown */
		skip?: (o: Destination) => boolean;
		onchange?: (value: Destination | null, option: DestinationOption | null) => void;
	}

	let {
		value = $bindable(),
		none,
		kinds,
		source = destinationPage,
		department,
		usedBy,
		id,
		'aria-label': ariaLabel,
		placeholder,
		unseen,
		describedby,
		invalid = false,
		disabled = false,
		small = false,
		width,
		class: cls = '',
		without,
		skip,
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
		if (kinds?.length === 1)
			return [p.number, p.name !== p.number && p.name].filter(Boolean).join(' ') || kind;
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
	const leftOut = (o: DestinationOption) => !is(o, value) && (o.kind === without || !!skip?.(o));
	const option = (o: DestinationOption): ComboboxOption => ({ value: `${o.kind}:${o.id}`, label: label(o) });

	// The name of the destination that is set, which no page of the list may have yet
	const ref = $derived(key(value));
	let named = $state.raw<DestinationOption | null>(null);
	/** The one that is set, when the server shows the person no such destination */
	let hidden = $state('');
	let failed = $state(false);
	/** What the open list went through, for the name of the one that is picked */
	let seen: DestinationOption[] = [];
	/** Text, so that only another value or department asks again, not a page that hands in the same anew */
	const lookup = $derived([ref, department, usedBy].join('|'));
	$effect(() => {
		void lookup;
		return untrack(nameIt);
	});
	function nameIt() {
		const wanted = ref;
		const kind = wanted.slice(0, wanted.indexOf(':'));
		if (!wanted || (named && key(named) === wanted)) return;
		const ctrl = new AbortController();
		source({ ...scope, kind, ref: wanted, limit: 1, offset: 0 }, ctrl.signal).then(
			(page) => {
				named = page.items[0] ?? null;
				hidden = named ? '' : wanted;
				failed = false;
			},
			(err: unknown) => {
				if (ctrl.signal.aborted) return;
				// Whoever may not see the kind still sees that something is set
				if (err instanceof ApiError && err.status === 403) hidden = wanted;
				else failed = true;
			}
		);
		return () => ctrl.abort();
	}

	const selected = $derived.by((): ComboboxOption | null => {
		if (!value) return none === undefined ? null : { value: '', label: none };
		const v = value;
		if (named && is(named, v)) return option(named);
		if (hidden !== ref) return null;
		// One the person cannot see stays shown as it is
		const kindKey = KIND_KEY[v.kind];
		return {
			value: key(v),
			label: unseen ?? t('callrules.dest_hidden', { kind: kindKey ? t(kindKey) : v.kind, id: v.id })
		};
	});

	async function load(q: string, offset: number, signal: AbortSignal): Promise<ComboboxPage> {
		const first = !q && !offset && none !== undefined ? [{ value: '', label: none }] : [];
		const page = await source({ ...scope, ...(kinds && { kind: kinds }), q, limit: PAGE, offset }, signal);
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
		onchange?.(value, raw ? named : null);
	}
</script>

<Combobox
	{id}
	class={cls}
	aria-label={ariaLabel}
	{describedby}
	invalid={invalid || failed}
	{disabled}
	{small}
	{width}
	placeholder={placeholder ?? t('callrules.dest_pick')}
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
