<!--
  Where a forward sends a call: nowhere, an extension, a mailbox, a queue
  or another place of the phone system, my mobile, an outside number or
  busy. What a kind needs gets its own control next to the kind. Used for
  status rules and exceptions, and with `keep` for several extensions at
  once: a first choice that changes nothing, and Voicemail is each one's
  own box.
-->
<script lang="ts">
	import { KIND_KEY } from '#lib/callrules/callrules.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import type { DestinationOption } from '#lib/api/trunks.ts';
	import { PLACE_KINDS, TARGET_KEY, TARGET_KINDS, type TargetForm } from './forwarding.ts';

	export interface ExtensionChoice {
		id: string;
		number: string;
		name: string;
	}

	/** A voicemail box a rule may send calls to */
	export interface BoxChoice {
		id: string;
		number: string;
		name: string;
	}

	interface Props {
		/** What the picker is for, such as "No answer, callers from outside" */
		label: string;
		value: TargetForm;
		extensions: readonly ExtensionChoice[];
		/** The mailboxes the account may name; a box the list lacks stays selectable as it is */
		boxes?: readonly BoxChoice[];
		/** The queues, ring groups, menus and other places the account may name; a kind without any is left out */
		places?: readonly DestinationOption[];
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
		extensions,
		boxes = [],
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
				(!PLACE_KINDS.includes(k) || k === value.kind || places.some((p) => p.kind === k))
		)
	);
	const kindOptions = $derived([
		...(keep ? [{ value: 'keep', label: keep }] : []),
		...kinds.map((k) => ({ value: k as string, label: t(TARGET_KEY[k]) })),
		...(value.kind === 'keep' || TARGET_KINDS.some((k) => k === value.kind)
			? []
			: [{ value: value.kind, label: t(KIND_KEY[value.kind] ?? 'ivr.target_unknown') }])
	]);
	const placeOptions = $derived([
		{ value: '', label: t('callrules.dest_pick') },
		...places
			.filter((p) => p.kind === value.kind)
			.map((p) => ({
				value: p.id,
				label: p.number ? t('forwarding.extension_option', { number: p.number, name: p.name }) : p.name
			})),
		...(value.place && !places.some((p) => p.kind === value.kind && p.id === value.place)
			? [{ value: value.place, label: t('ivr.target_unknown') }]
			: [])
	]);
	/** A new kind starts without the place of the one before */
	function setKind(kind: string) {
		value.kind = kind;
		value.place = '';
	}
	const extensionOptions = $derived([
		{ value: '', label: t('forwarding.choose_extension') },
		...extensions
			.filter((x) => x.id !== selfId)
			.map((x) => ({
				value: x.id,
				label: t('forwarding.extension_option', { number: x.number, name: x.name })
			}))
	]);
	const boxOptions = $derived([
		{ value: '', label: t('forwarding.choose_box') },
		...boxes.map((b) => ({
			value: b.id,
			label: t('forwarding.extension_option', { number: b.number, name: b.name })
		})),
		...(value.box && !boxes.some((b) => b.id === value.box)
			? [{ value: value.box, label: t('forwarding.box_unknown') }]
			: [])
	]);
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
		{#if value.kind === 'extension'}
			<Select
				class="target-extension"
				aria-label={t('forwarding.target_extension_label', { what: label })}
				options={extensionOptions}
				invalid={!!error}
				bind:value={value.extension}
			/>
		{:else if value.kind === 'voicemail' && !keep}
			<Select
				class="target-box"
				aria-label={t('forwarding.target_box_label', { what: label })}
				options={boxOptions}
				invalid={!!error}
				bind:value={() => value.box ?? '', (v) => (value.box = v)}
			/>
		{:else if PLACE_KINDS.includes(value.kind)}
			<Select
				class="target-place"
				aria-label={t('forwarding.target_place_label', { what: label })}
				options={placeOptions}
				invalid={!!error}
				bind:value={() => value.place ?? '', (v) => (value.place = v)}
			/>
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
	.target-controls :global(.target-extension),
	.target-controls :global(.target-box),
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
