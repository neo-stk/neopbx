<!--
  Change the intercom settings (ringgroup.edit from a system role): the
  code dialled before an extension's number, and who may call whom.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		INTERCOM_SCOPES,
		setIntercom,
		type IntercomScope,
		type IntercomSettings
	} from '#lib/api/ringgroups.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { INTERCOM_SCOPE_KEY } from '#lib/ringgroups/groups.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		settings: IntercomSettings;
		onclose: () => void;
		onsaved: (s: IntercomSettings) => void;
	}

	let { settings, onclose, onsaved }: Props = $props();

	const scopeOptions = $derived(INTERCOM_SCOPES.map((s) => ({ value: s, label: t(INTERCOM_SCOPE_KEY[s]) })));

	const form = createForm({
		initial: untrack(() => ({ code: settings.code, scope: settings.scope as IntercomScope })),
		validate: (v) => ({
			// The saved code stays as it is, also one from the Dial codes page
			// that this field would not take as new.
			code:
				v.code.trim() === settings.code || /^[*#][0-9]{1,3}$/.test(v.code.trim())
					? undefined
					: t('api_errors.intercom_code_invalid')
		}),
		submit: async (v) => {
			const saved = await setIntercom({ code: v.code.trim(), scope: v.scope });
			toast.success(t('paging.intercom_saved'));
			onsaved(saved);
			onclose();
		}
	});
</script>

<Dialog
	open
	class="intercom-dialog"
	title={t('paging.intercom_title')}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field
			label={t('paging.intercom_code')}
			hint={t('paging.intercom_code_hint')}
			error={form.errors.code}
			width="short"
		>
			{#snippet children(f)}<Input
					{...f}
					class="intercom-code"
					data-autofocus
					bind:value={form.values.code}
				/>{/snippet}
		</Field>
		<Field label={t('paging.intercom_scope')} width="medium">
			{#snippet children(f)}<Select
					{...f}
					class="intercom-scope"
					options={scopeOptions}
					bind:value={form.values.scope}
				/>{/snippet}
		</Field>
		<FormStatus status={form.status} />
	</form>
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}>{t('ring_groups.save')}</Button>
	{/snippet}
</Dialog>
