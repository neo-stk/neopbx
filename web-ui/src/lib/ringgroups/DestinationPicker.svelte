<!--
  Where a call goes: a kind (end the call, an extension, a ring group, a
  voicemail box)
  and, for a kind, which one. `exclude` leaves a ring group out of the
  choices (the group being edited). A destination that no longer exists
  shows as such, so saving does not change it without notice.
-->
<script lang="ts">
	import type { ExtensionChoice, RingGroup } from '#lib/api/ringgroups.ts';
	import type { DestinationOption } from '#lib/api/trunks.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import {
		DESTINATION_KINDS,
		DESTINATION_KIND_KEY,
		label as nameOf,
		type DestinationKind,
		type DestinationValue
	} from '#lib/ringgroups/groups.ts';
	import Field from '#lib/ui/Field.svelte';
	import Select from '#lib/ui/Select.svelte';

	interface Props {
		value: DestinationValue;
		extensions: readonly ExtensionChoice[];
		ringGroups: readonly RingGroup[];
		boxes: readonly DestinationOption[];
		/** A ring group to leave out */
		exclude?: string;
		label: string;
		hint?: string;
		error?: string | undefined;
	}

	let {
		value = $bindable(),
		extensions,
		ringGroups,
		boxes,
		exclude = '',
		label,
		hint,
		error
	}: Props = $props();

	const kindOptions = DESTINATION_KINDS.map((k) => ({
		value: k as string,
		label: t(DESTINATION_KIND_KEY[k])
	}));

	const targets = $derived.by(() => {
		const list =
			value.kind === 'extension'
				? extensions.map((x) => ({ value: x.id, label: nameOf(x) }))
				: value.kind === 'ring_group'
					? ringGroups.filter((g) => g.id !== exclude).map((g) => ({ value: g.id, label: nameOf(g) }))
					: value.kind === 'voicemail'
						? boxes.map((b) => ({ value: b.id, label: nameOf(b).trim() }))
						: [];
		const known = !value.id || list.some((o) => o.value === value.id);
		return [
			{ value: '', label: t('destinations.pick') },
			...(known ? [] : [{ value: value.id, label: t('destinations.missing') }]),
			...list
		];
	});

	function setKind(kind: string) {
		value = { kind, id: '' };
	}
</script>

<div class="destination">
	<Field {label} {hint} width="medium">
		{#snippet children(f)}<Select
				{...f}
				class="destination-kind"
				options={kindOptions}
				value={value.kind}
				onchange={(e) => setKind(e.currentTarget.value)}
			/>{/snippet}
	</Field>
	{#if value.kind}
		<Field
			label={t(DESTINATION_KIND_KEY[value.kind as DestinationKind] ?? 'destinations.extension')}
			{error}
			width="medium"
			required
		>
			{#snippet children(f)}<Select
					{...f}
					class="destination-target"
					options={targets}
					value={value.id}
					onchange={(e) => (value = { kind: value.kind, id: e.currentTarget.value })}
				/>{/snippet}
		</Field>
	{/if}
</div>
