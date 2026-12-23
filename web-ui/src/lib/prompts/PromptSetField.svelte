<!--
  The prompt set a department, an extension, a queue or a menu speaks with
  (#231). Shown once there is a set to choose besides the default one, to
  those who see prompts. `inherits` names the empty choice after the
  department; a department's own empty choice is the default set, in
  multi-company mode the sound packs. Only sets of the record's department
  are offered then, as the server takes no other.
-->
<script lang="ts">
	import { allPromptSets, type PromptSet } from '#lib/api/announcements.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import Field from '#lib/ui/Field.svelte';
	import Select from '#lib/ui/Select.svelte';

	interface Props {
		value: string;
		department: string;
		/** The empty choice takes the department's set */
		inherits?: boolean;
		error?: string;
	}

	let { value = $bindable(), department, inherits = false, error }: Props = $props();

	let sets = $state.raw<PromptSet[]>([]);
	/** The list was read: without the right to see it, or when it fails, the choice stays away */
	let read = $state(false);
	$effect(() => {
		if (!can('prompt.view')) return;
		const ctrl = new AbortController();
		allPromptSets(ctrl.signal).then(
			(list) => {
				sets = list;
				read = true;
			},
			() => undefined
		);
		return () => ctrl.abort();
	});

	const standard = $derived(sets.find((s) => s.plays_unnamed));
	const companies = $derived(sets.some((s) => s.is_default && !s.plays_unnamed));
	const offered = $derived(
		sets.filter((s) => !companies || s.department_id === department || s.id === value)
	);
	const options = $derived.by(() => {
		const named = inherits || (!!standard && value === standard.id);
		return [
			{
				value: '',
				label: inherits ? t('prompt_sets.of_department') : (standard?.name ?? t('ivr.prompt_set_none'))
			},
			...offered.filter((s) => named || s !== standard).map((s) => ({ value: s.id, label: s.name })),
			// A set of a department the person does not see stays chosen until they pick another
			...(value !== '' && !sets.some((s) => s.id === value)
				? [{ value, label: t('announcements.used_elsewhere') }]
				: [])
		];
	});
	const shown = $derived(value !== '' || offered.some((s) => s !== standard));
</script>

{#if read && shown}
	<Field label={t('audit.target_prompt_set')} width="medium" {error}>
		{#snippet children(f)}<Select {...f} class="prompt-set" {options} bind:value />{/snippet}
	</Field>
{/if}
