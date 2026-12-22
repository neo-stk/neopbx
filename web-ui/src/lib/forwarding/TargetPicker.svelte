<!--
  Where a forward sends a call: nowhere, an extension, a mailbox, my
  mobile, an outside number or busy. The extension, the mailbox and the
  number get their own control next to the kind. Used for status rules
  and exceptions, and with `keep` for several extensions at once: a first
  choice that changes nothing, and Voicemail is each one's own box.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import { TARGET_KEY, TARGET_KINDS, type TargetForm, type TargetKind } from './forwarding.ts';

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
		selfId,
		ruleKinds = true,
		keep = '',
		error,
		class: cls = ''
	}: Props = $props();

	const kinds = $derived(TARGET_KINDS.filter((k) => ruleKinds || (k !== '' && k !== 'busy')));
	const kindOptions = $derived([
		...(keep ? [{ value: 'keep', label: keep }] : []),
		...kinds.map((k) => ({ value: k, label: t(TARGET_KEY[k]) }))
	]);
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
			bind:value={value.kind as TargetKind}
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
