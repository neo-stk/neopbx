<!--
  The music on hold class of a queue or a parking slot (#447): a select of
  the classes that have music, "The default class" first. Without the
  right to read the classes, or when they cannot load, it is the text box
  it was before.
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import { listMusicClasses, type MusicClass } from '#lib/api/media.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import type { FieldControl } from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import { musicClassOptions } from './music.ts';

	interface Props extends Partial<FieldControl> {
		value: string;
		/** The label of no class, "The default class" when left out */
		none?: string;
		disabled?: boolean;
		onchange?: (value: string) => void;
	}

	let { value = $bindable(), none, onchange, ...field }: Props = $props();

	let classes = $state.raw<MusicClass[] | null>(null);
	onMount(() => {
		if (!can('prompt.view')) return;
		const ac = new AbortController();
		listMusicClasses(ac.signal)
			.then((list) => (classes = list))
			.catch(() => undefined);
		return () => ac.abort();
	});

	const options = $derived(
		classes ? musicClassOptions(classes, value, none ?? t('music.server_default')) : []
	);
</script>

{#if classes}
	<Select {...field} {options} bind:value onchange={() => onchange?.(value)} />
{:else}
	<Input {...field} bind:value onchange={() => onchange?.(value)} />
{/if}
