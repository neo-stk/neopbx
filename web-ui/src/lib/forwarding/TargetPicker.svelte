<!--
  Where a forward sends a call: nowhere, an extension, a mailbox, a queue
  or another place of the phone system, my mobile, an outside number or
  busy. What a kind needs gets its own control next to the kind. Used for
  status rules and exceptions, and with `keep` for several extensions at
  once: a first choice that changes nothing, and Voicemail is each one's
  own box.
-->
<script lang="ts">
	import DestinationPicker from '#lib/callrules/DestinationPicker.svelte';
	import { KIND_KEY } from '#lib/callrules/callrules.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import type { DestinationSource } from '#lib/api/trunks.ts';
	import { PLACE_KINDS, TARGET_KEY, TARGET_KINDS, type TargetForm } from './forwarding.ts';

	interface Props {
		/** What the picker is for, such as "No answer, callers from outside" */
		label: string;
		value: TargetForm;
		/** Where the people, mailboxes and other places come from (forwardTargets); every destination without it */
		source?: DestinationSource | undefined;
		/** The kinds of places there are any of (placeKinds); the others are left out */
		places?: readonly string[];
		/** The extension being edited: it is no target of its own rules */
		selfId: string;
		/** Offer "nowhere" and "busy" (status rules); exceptions always send the call somewhere */
		ruleKinds?: boolean;
		/** The label of a first choice that leaves the rule as it is (kind 'keep') */
		keep?: string;
		error?: string;
		class?: string;
	}

	let {
		label,
		value = $bindable(),
		source,
		places = [],
		selfId,
		ruleKinds = true,
		keep = '',
		error,
		class: cls = ''
	}: Props = $props();

	const kinds = $derived(
		TARGET_KINDS.filter(
			(k) =>
				(ruleKinds || (k !== '' && k !== 'busy')) &&
				(!PLACE_KINDS.includes(k) || k === value.kind || places.includes(k))
		)
	);
	const kindOptions = $derived([
		...(keep ? [{ value: 'keep', label: keep }] : []),
		...kinds.map((k) => ({ value: k as string, label: t(TARGET_KEY[k]) })),
		...(value.kind === 'keep' || TARGET_KINDS.some((k) => k === value.kind)
			? []
			: [{ value: value.kind, label: t(KIND_KEY[value.kind] ?? 'ivr.target_unknown') }])
	]);
	/** A new kind starts without the place of the one before */
	function setKind(kind: string) {
		value.kind = kind;
		value.place = '';
	}
	/** Which value of the form holds the id of a kind, and the words of its field; null for a kind without one */
	const place = $derived.by(() => {
		if (value.kind === 'extension')
			return {
				id: value.extension,
				label: 'forwarding.target_extension_label',
				pick: 'forwarding.choose_extension',
				unseen: undefined
			};
		if (value.kind === 'voicemail' && !keep)
			return {
				id: value.box ?? '',
				label: 'forwarding.target_box_label',
				pick: 'forwarding.choose_box',
				unseen: 'forwarding.box_unknown'
			};
		if (PLACE_KINDS.includes(value.kind))
			return {
				id: value.place ?? '',
				label: 'forwarding.target_place_label',
				pick: 'callrules.dest_pick',
				unseen: 'ivr.target_unknown'
			};
		return null;
	});
	function setPlace(id: string) {
		if (value.kind === 'extension') value.extension = id;
		else if (value.kind === 'voicemail') value.box = id;
		else value.place = id;
	}
	const uid = $props.id();
</script>

<fieldset class="target-picker {cls}" aria-describedby={error ? `${uid}-error` : undefined}>
	<legend class="target-label">{label}</legend>
	<div class="target-controls">
		<Select
			class="target-kind"
			aria-label={t('forwarding.target_kind_label', { what: label })}
			options={kindOptions}
			bind:value={() => value.kind, setKind}
		/>
		{#if place}
			{#key value.kind}
				<DestinationPicker
					class="target-place"
					aria-label={t(place.label, { what: label })}
					kinds={[value.kind]}
					{...source && { source }}
					placeholder={t(place.pick)}
					{...place.unseen && { unseen: t(place.unseen) }}
					skip={(o) => o.kind === 'extension' && o.id === selfId}
					invalid={!!error}
					bind:value={
						() => (place.id ? { kind: value.kind, id: place.id } : null), (d) => setPlace(d?.id ?? '')
					}
				/>
			{/key}
		{:else if value.kind === 'external_number'}
			<Input
				class="target-number"
				type="tel"
				inputmode="tel"
				autocomplete="off"
				aria-label={t('forwarding.target_number_label', { what: label })}
				invalid={!!error}
				bind:value={value.number}
			/>
		{/if}
	</div>
	{#if error}<p id="{uid}-error" class="target-error" role="alert">{error}</p>{/if}
</fieldset>

<style>
	.target-picker {
		margin: 0;
		padding: 0;
		border: 0;
		min-width: 0;
	}
	.target-label {
		padding: 0;
		margin-block-end: var(--space-1);
		font-weight: var(--strong);
		font-size: var(--text-sm);
	}
	.target-controls {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.target-controls :global(.target-kind) {
		flex: 0 1 14rem;
	}
	.target-controls :global(.target-place),
	.target-controls :global(.target-number) {
		flex: 1 1 12rem;
		min-width: 0;
	}
	.target-error {
		margin: var(--space-1) 0 0;
		color: var(--danger);
		font-size: var(--text-sm);
	}
</style>
