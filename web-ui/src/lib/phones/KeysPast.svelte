<!--
  One sentence when a model cannot hold all of a device's keys: the keys
  that will not show on the phone, by position and label (#1151).
-->
<script lang="ts">
	import type { DeviceKey } from '#lib/api/presence.ts';
	import type { PhoneModel } from '#lib/api/phones.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { KIND_KEY } from '#lib/presence/keys.ts';
	import { keysPastCapacity } from './phones.ts';

	interface Props {
		keys: readonly DeviceKey[];
		model: PhoneModel | null;
	}

	let { keys, model }: Props = $props();

	const past = $derived(keysPastCapacity(keys, model));
	const list = $derived(
		joinParts(
			past.map((k) =>
				t('phones.key_line', {
					position: formatNumber(k.position),
					label: k.label || k.number || k.value || t(KIND_KEY[k.kind])
				})
			)
		)
	);
</script>

{#if model && past.length}
	<p class="keys-past" role="status">
		{t('phones.keys_past_model', {
			model: model.name,
			count: formatNumber(model.key_capacity),
			keys: list
		})}
	</p>
{/if}

<style>
	.keys-past {
		margin: 0;
		max-width: var(--measure);
		color: var(--np-amber);
		font-weight: 500;
	}
</style>
