<!--
  Where a call goes: a kind (end the call, an extension, a ring group, a
  voicemail box)
  and, for a kind, which one. `exclude` leaves a ring group out of the
  choices (the group being edited). A destination that no longer exists
  shows as such, so saving does not change it without notice.
-->
<script lang="ts">
	import Places from '#lib/callrules/DestinationPicker.svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import {
		DESTINATION_KINDS,
		DESTINATION_KIND_KEY,
		type DestinationKind,
		type DestinationValue
	} from '#lib/ringgroups/groups.ts';
	import Field from '#lib/ui/Field.svelte';
	import Select from '#lib/ui/Select.svelte';

	interface Props {
		value: DestinationValue;
		/** A ring group to leave out */
		exclude?: string;
		label: string;
		hint?: string;
		error?: string | undefined;
	}

	let { value = $bindable(), exclude = '', label, hint, error }: Props = $props();

	const kindOptions = DESTINATION_KINDS.map((k) => ({
		value: k as string,
		label: t(DESTINATION_KIND_KEY[k])
	}));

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
			{#snippet children(f)}{#key value.kind}<Places
						{...f}
						class="destination-target"
						kinds={[value.kind]}
						placeholder={t('destinations.pick')}
						unseen={t('destinations.missing')}
						skip={(o) => o.kind === 'ring_group' && o.id === exclude}
						bind:value={
							() => (value.id ? { kind: value.kind, id: value.id } : null),
							(d) => (value = { kind: value.kind, id: d?.id ?? '' })
						}
					/>{/key}{/snippet}
		</Field>
	{/if}
</div>
