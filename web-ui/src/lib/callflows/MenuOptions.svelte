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
	import type { Designer } from './designer.svelte.ts';
	import {
		addOption,
		freeKeys,
		menuOptions,
		OPTION_PROMPT,
		removeOption,
		saidWith,
		setOptionKey,
		setOptionSays
	} from './menu.ts';
	import WaySelect from './WaySelect.svelte';

	let { d, node }: { d: Designer; node: FlowNode } = $props();

	const editor = $derived(d.editor);
	const readonly = $derived(d.readonly);
	const promptOptions = $derived(d.promptOptions);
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
			<Field label={t('callflows.story.option_says')}>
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
			{#if !readonly}
				<IconButton
					icon={ICONS.delete}
					class="option-remove"
					label={t('callflows.story.option_remove', { key: o.key })}
					onclick={() => editor.apply(removeOption(editor.doc, node, o.key))}
				/>
			{/if}
			<div class="goes"><WaySelect {d} {node} port={o.key} label={t('callflows.story.option_goes')} /></div>
		</div>
	{/each}
	{#if !readonly}
		<div>
			<Button
				size="sm"
				flush
				icon={ICONS.add}
				disabled={!free.length}
				onclick={() => editor.apply(addOption(editor.doc, node, nextSaying))}
				>{t('callflows.story.option_add')}</Button
			>
		</div>
	{/if}
	<WaySelect {d} {node} port="timeout" label={t('callflows.port.timeout')} />
	<WaySelect {d} {node} port="invalid" label={t('callflows.port.invalid')} />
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
		display: grid;
		grid-template-columns: 4.5rem minmax(0, 1fr) auto;
		gap: var(--space-2);
		align-items: end;
		padding-block-end: var(--space-3);
		border-block-end: 1px solid var(--rule);
	}
	.goes {
		grid-column: 2 / 3;
	}
	/* The gaps space the fields; the remove button stands level with them */
	.menu-options :global(.form-group) {
		margin-bottom: 0;
	}
</style>
