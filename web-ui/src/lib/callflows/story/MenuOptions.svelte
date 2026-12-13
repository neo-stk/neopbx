<!--
  A menu's options (#1017): one row per key with what the caller hears and
  where the key goes. The key is picked from the keys still free, the
  prompt says that key, and the way leaves from it; nobody types an
  expression.
-->
<script lang="ts">
	import type { FlowNode } from '#lib/api/callflows.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Select from '#lib/ui/Select.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import type { FlowEditor } from '../editor.svelte.ts';
	import {
		addOption,
		freeKeys,
		menuOptions,
		OPTION_PROMPT,
		removeOption,
		saidWith,
		setOptionKey,
		setOptionSays
	} from '../menu.ts';
	import { targetOf } from '../model.ts';

	interface Option {
		value: string;
		label: string;
	}

	interface Props {
		editor: FlowEditor;
		node: FlowNode;
		promptOptions: readonly Option[];
		/** The steps a way can lead to */
		targets: readonly Option[];
		readonly?: boolean;
		onsend?: (port: string, to: string) => void;
	}

	let { editor, node, promptOptions, targets, readonly = false, onsend }: Props = $props();

	const options = $derived(menuOptions(node));
	const free = $derived(freeKeys(node));
	const sayings = $derived(promptOptions.filter((p) => OPTION_PROMPT.test(p.value)));
	/** The first option prompt no key says yet, for a new option */
	const nextSaying = $derived(
		sayings.find((p) => p.value !== 'recording.ask_key' && !options.some((o) => o.says === p.value))?.value ??
			''
	);
</script>

<fieldset class="menu-options">
	<legend>{t('callflows.story.options_title')}</legend>
	<!-- By place, so a row keeps its focus when its key changes -->
	{#each options as o, i (i)}
		<div class="option-row">
			<Field label={t('callflows.story.option_key')} width="short">
				{#snippet children(f)}<Select
						{...f}
						options={[o.key, ...free].map((k) => ({ value: k, label: k }))}
						value={o.key}
						disabled={readonly}
						onchange={(e) =>
							editor.apply(setOptionKey(editor.doc, node, o.key, e.currentTarget.value), `opt:${node.id}`)}
					/>{/snippet}
			</Field>
			<Field label={t('callflows.story.option_says')} width="host">
				{#snippet children(f)}<Select
						{...f}
						options={[
							{ value: '', label: t('callflows.story.option_says_none') },
							...sayings.map((p) => ({ value: p.value, label: saidWith(p.label, o.key) }))
						]}
						value={o.says}
						disabled={readonly}
						onchange={(e) =>
							editor.apply(setOptionSays(editor.doc, node, o.key, e.currentTarget.value), `opt:${node.id}`)}
					/>{/snippet}
			</Field>
			<Field label={t('callflows.story.option_goes')} width="host">
				{#snippet children(f)}<Select
						{...f}
						options={[{ value: '', label: t('callflows.story.nothing_yet') }, ...targets]}
						value={targetOf(editor.doc, node.id, o.key)}
						disabled={readonly}
						onchange={(e) => onsend?.(o.key, e.currentTarget.value)}
					/>{/snippet}
			</Field>
			{#if !readonly}
				<IconButton
					icon={ICONS.delete}
					class="option-remove"
					label={t('callflows.story.option_remove', { key: o.key })}
					onclick={() => editor.apply(removeOption(editor.doc, node, o.key))}
				/>
			{/if}
		</div>
	{/each}
	{#if !readonly}
		<div>
			<Button
				size="sm"
				icon={ICONS.add}
				disabled={!free.length}
				onclick={() => editor.apply(addOption(editor.doc, node, nextSaying))}
				>{t('callflows.story.option_add')}</Button
			>
		</div>
	{/if}
</fieldset>

<style>
	.menu-options {
		display: grid;
		gap: var(--space-3);
		margin: 0;
		padding: 0;
		border: 0;
		min-inline-size: 0;
	}
	legend {
		padding: 0;
		margin-block-end: var(--space-2);
		font-size: var(--text-md);
		font-weight: 600;
	}
	.option-row {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2) var(--space-3);
		align-items: flex-end;
	}
	/* The row's gap spaces the fields; the remove button stands level with them */
	.option-row :global(.form-group) {
		margin-bottom: 0;
	}
</style>
