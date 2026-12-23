<!-- Adds a prompt set or renames one (prompt.edit in its department) -->
<script lang="ts">
	import { untrack } from 'svelte';
	import type { PromptSet } from '#lib/api/announcements.ts';
	import type { MusicDepartment } from '#lib/api/media.ts';
	import { createPromptSet, renamePromptSet } from '#lib/api/prompts.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { holdsIn } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';

	interface Props {
		/** null adds one */
		set: PromptSet | null;
		departments: readonly MusicDepartment[];
		onclose: () => void;
		onsaved: (s: PromptSet) => void;
	}

	let { set, departments, onclose, onsaved }: Props = $props();

	const own = $derived(departments.filter((d) => holdsIn('prompt.edit', d.department_id)));
	const form = createForm({
		initial: untrack(() => ({
			name: set?.name ?? '',
			department_id: departments.find((d) => holdsIn('prompt.edit', d.department_id))?.department_id ?? ''
		})),
		submit: async (v) => {
			onsaved(
				set
					? await renamePromptSet(set.id, v.name)
					: await createPromptSet({ name: v.name, department_id: v.department_id || undefined })
			);
		}
	});
</script>

<Dialog title={set ? t('roles.rename') : t('prompt_sets.add')} {onclose}>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('music.name')} error={form.errors.name} required>
			{#snippet children(f)}<Input
					{...f}
					data-autofocus
					maxlength={60}
					placeholder={t('prompt_sets.name_placeholder')}
					bind:value={form.values.name}
				/>{/snippet}
		</Field>
		{#if !set && own.length > 1}
			<Field label={t('music.department')}>
				{#snippet children(f)}<Select
						{...f}
						options={own.map((d) => ({ value: d.department_id, label: d.name }))}
						bind:value={form.values.department_id}
					/>{/snippet}
			</Field>
		{/if}
		<FormStatus tone={form.status.state === 'error' ? 'error' : 'neutral'} message={form.status.message} />
	</form>
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{set ? t('chat.save_edit') : t('prompt_sets.add')}</Button
		>
	{/snippet}
</Dialog>
