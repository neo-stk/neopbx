<!--
  Change a dial code or switch it off (server.config, a step-up for
  browser sessions). The server refuses what neopbx dial-codes set
  refuses, and the sheet says why.
-->
<script lang="ts">
	import { updateFeatureCode, type FeatureCode } from '#lib/api/forwarding.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';

	let {
		code,
		name,
		others,
		onclose,
		onsaved
	}: {
		code: FeatureCode;
		name: string;
		/** The codes of the other features */
		others: string[];
		onclose: () => void;
		onsaved: (c: FeatureCode) => void;
	} = $props();

	// The sheet is made for one code and closed after a save.
	// svelte-ignore state_referenced_locally
	const initial = code;

	const form = createForm({
		initial: { code: initial.code, enabled: initial.enabled },
		validate: (v) => ({
			code: /^[*#][0-9*#]{1,7}$/.test(v.code.trim()) ? undefined : t('dialcodes.code_invalid')
		}),
		submit: async (v) => {
			onsaved(
				await withStepUp(() => updateFeatureCode(initial.id, { code: v.code.trim(), enabled: v.enabled }))
			);
		}
	});

	/** A code of another feature that this one starts, or that starts it (*21 beside *21*) */
	const alike = $derived.by(() => {
		const typed = form.values.code.trim();
		return typed.length < 2
			? undefined
			: others.find((o) => o !== typed && (o.startsWith(typed) || typed.startsWith(o)));
	});
</script>

<Sheet
	class="dial-code-sheet"
	title={t('dialcodes.edit_title')}
	subtitle={name}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field
			label={t('dialcodes.col_code')}
			hint={alike ? t('dialcodes.starts_alike', { code: alike }) : t('dialcodes.code_hint')}
			error={form.errors.code}
			width="short"
			required
		>
			{#snippet children(f)}<Input
					{...f}
					data-autofocus
					maxlength={8}
					inputmode="tel"
					placeholder="*30"
					bind:value={form.values.code}
				/>{/snippet}
		</Field>
		<Switch label={t('dialcodes.on')} hint={t('dialcodes.enabled_hint')} bind:checked={form.values.enabled} />
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}>{t('dialcodes.save')}</Button>
	{/snippet}
</Sheet>
