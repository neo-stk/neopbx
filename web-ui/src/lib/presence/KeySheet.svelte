<!--
  Add or change one key of a device: its kind, the extension a BLF or
  intercom key shows (only extensions the device's person may see; one the
  reader may not see stays as "Hidden extension"), the
  number, tones, slot or status other kinds take, its label and its line.
  onsave saves the whole list; a refusal stays in the sheet.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { KEY_KINDS, type KeyInput, type KeyKind, type KeyTarget } from '#lib/api/presence.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { KIND_KEY, MAX_LABEL, VALUE_HINT_KEY, clean, keyProblem, needsTarget, needsValue } from './keys.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { FormError, createForm } from '#lib/ui/form.svelte.ts';

	interface Props {
		/** null adds a key */
		key: KeyInput | null;
		/** The extensions a key may show; null while they load */
		targets: KeyTarget[] | null;
		onclose: () => void;
		onsave: (key: KeyInput) => Promise<void>;
	}

	let { key, targets, onclose, onsave }: Props = $props();

	const adding = untrack(() => key === null);

	const kindOptions = $derived(KEY_KINDS.map((k) => ({ value: k, label: t(KIND_KEY[k]) })));
	// A target the reader may not see is not among the targets: the key
	// keeps it as "Hidden extension" until another one is picked
	const hiddenTarget = $derived(
		key?.extension_id && targets !== null && !targets.some((x) => x.extension_id === key.extension_id)
			? key.extension_id
			: null
	);
	const targetOptions = $derived([
		{ value: '', label: targets === null ? t('presence.targets_loading') : t('presence.target_pick') },
		...(hiddenTarget ? [{ value: hiddenTarget, label: t('presence.target_hidden') }] : []),
		...(targets ?? []).map((x) => ({
			value: x.extension_id,
			label: t('presence.target_extension', { number: x.number, name: x.name })
		}))
	]);

	const FIELD_OF: Record<string, 'label' | 'extension_id' | 'value' | 'line'> = {
		'api_errors.key_label_invalid': 'label',
		'api_errors.key_target_missing': 'extension_id',
		'api_errors.key_value_invalid': 'value',
		'api_errors.key_line_invalid': 'line'
	};

	const form = createForm({
		initial: untrack(() => ({
			kind: (key?.kind ?? 'blf') as KeyKind,
			extension_id: key?.extension_id ?? '',
			value: key?.value ?? '',
			label: key?.label ?? '',
			line: String(key?.line ?? 1)
		})),
		validate: (v) => {
			const problem = keyProblem(input(v));
			return problem ? { [FIELD_OF[problem] ?? 'value']: t(problem) } : undefined;
		},
		submit: async (v) => {
			try {
				await onsave(clean(input(v)));
			} catch (err) {
				if (err instanceof Error && 'code' in err && err.code === 'key_target_hidden')
					throw new FormError(err.message, 'extension_id');
				throw err;
			}
			onclose();
		}
	});

	function input(v: typeof form.values): KeyInput {
		return {
			kind: v.kind,
			extension_id: v.extension_id || null,
			value: v.value,
			label: v.label,
			line: Number(v.line)
		};
	}
</script>

<Sheet
	class="key-sheet"
	title={adding ? t('presence.add_key_title') : t('presence.edit_key_title')}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('presence.kind')} hint={t('presence.kind_hint')} width="medium">
			{#snippet children(f)}<Select
					{...f}
					data-autofocus
					options={kindOptions}
					bind:value={form.values.kind}
				/>{/snippet}
		</Field>
		{#if needsTarget(form.values.kind)}
			<Field
				label={t('presence.target')}
				hint={t('presence.target_hint')}
				error={form.errors.extension_id}
				width="host"
				required
			>
				{#snippet children(f)}<Select
						{...f}
						class="key-target"
						options={targetOptions}
						bind:value={form.values.extension_id}
					/>{/snippet}
			</Field>
		{/if}
		{#if needsValue(form.values.kind)}
			<Field
				label={t('presence.value')}
				hint={t(VALUE_HINT_KEY[form.values.kind] ?? 'presence.value_hint_speed_dial')}
				error={form.errors.value}
				width="medium"
				required={form.values.kind !== 'queue_login'}
			>
				{#snippet children(f)}<Input {...f} class="key-value" bind:value={form.values.value} />{/snippet}
			</Field>
		{/if}
		{#if form.values.kind === 'line'}
			<Field label={t('presence.line')} error={form.errors.line} width="short">
				{#snippet children(f)}<Input {...f} inputmode="numeric" bind:value={form.values.line} />{/snippet}
			</Field>
		{/if}
		<Field
			label={t('presence.label')}
			hint={t('presence.label_hint', { max: MAX_LABEL })}
			error={form.errors.label}
			width="medium"
		>
			{#snippet children(f)}<Input
					{...f}
					class="key-label"
					maxlength={MAX_LABEL}
					bind:value={form.values.label}
				/>{/snippet}
		</Field>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{adding ? t('presence.add_key') : t('presence.save_key')}</Button
		>
	{/snippet}
</Sheet>
