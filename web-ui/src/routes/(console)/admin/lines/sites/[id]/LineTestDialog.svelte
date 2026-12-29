<!--
  A test call over a site's own line for emergency calls (trunk.edit, a
  step-up): the gateway calls an ordinary number and plays a tone. The
  site's page shows how it went.
-->
<script lang="ts">
	import { testSiteLine } from '#lib/api/sites.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';

	let { id, onclose, ontested }: { id: string; onclose: () => void; ontested: () => void } = $props();

	const form = createForm({
		initial: { number: '' },
		validate: (v) => ({
			number: /^\+?[\d\s()/-]{3,30}$/.test(v.number.trim())
				? undefined
				: t('api_errors.site_line_test_number')
		}),
		submit: async (v) => {
			await withStepUp(() => testSiteLine(id, v.number.trim()));
			ontested();
			onclose();
		}
	});
</script>

<Dialog title={t('sites.line_test')} {onclose} beforeclose={() => !form.busy}>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field
			label={t('sites.line_test_number')}
			hint={t('sites.line_test_hint')}
			error={form.errors.number}
			width="medium"
			required
		>
			{#snippet children(f)}<Input
					{...f}
					data-autofocus
					inputmode="tel"
					maxlength={30}
					placeholder="+49 30 23125000"
					bind:value={form.values.number}
				/>{/snippet}
		</Field>
		<FormStatus message={form.status.state === 'error' ? form.status.message : ''} tone="error" />
	</form>
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{t('webcaller.call_button')}</Button
		>
	{/snippet}
</Dialog>
