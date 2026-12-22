<!--
  Call someone into a room (a moderator): an extension, whose devices ring
  with the room's name and number and join when answered, or a phone
  number, called with the moderator's own outbound rules, caller ID and
  limits; whoever answers there presses 1 to join.
-->
<script lang="ts">
	import { inviteToRoom } from '#lib/api/conferences.ts';
	import type { ExtensionChoice } from '#lib/api/hotdesk.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Select from '#lib/ui/Select.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';

	interface Props {
		roomId: string;
		extensions: ExtensionChoice[];
		onclose: () => void;
		ondone: (name: string) => void;
	}

	let { roomId, extensions, onclose, ondone }: Props = $props();

	const options = $derived([
		{ value: '', label: t('conferences.invite_pick') },
		...extensions.map((x) => ({
			value: x.id,
			label: t('parking.extension_option', { number: x.number, name: x.name })
		}))
	]);
	const roles = $derived([
		{ value: 'participant' as const, title: t('conferences.role_participant') },
		{
			value: 'moderator' as const,
			title: t('conferences.role_moderator'),
			description: t('conferences.role_moderator_hint')
		}
	]);

	const form = createForm({
		initial: { extension_id: '', number: '', name: '', role: 'participant' as 'participant' | 'moderator' },
		validate: (v) => ({
			extension_id: v.extension_id || v.number.trim() ? undefined : t('conferences.invite_required')
		}),
		submit: async (v) => {
			const number = v.number.trim();
			const name = v.name.trim();
			await inviteToRoom(roomId, number ? { number, name } : { extension_id: v.extension_id }, v.role);
			const x = extensions.find((e) => e.id === v.extension_id);
			ondone(number ? name || number : x ? x.name || x.number : '');
			onclose();
		}
	});
</script>

<Dialog title={t('conferences.invite_title')} {onclose} beforeclose={() => !form.busy}>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('conferences.invite_who')} error={form.errors.extension_id} width="medium">
			{#snippet children(f)}<Select
					{...f}
					data-autofocus
					{options}
					disabled={!!form.values.number.trim()}
					bind:value={form.values.extension_id}
				/>{/snippet}
		</Field>
		<Field label={t('conferences.invite_number')} hint={t('conferences.invite_number_hint')} width="medium">
			{#snippet children(f)}<Input
					{...f}
					type="tel"
					autocomplete="off"
					disabled={!!form.values.extension_id}
					bind:value={form.values.number}
				/>{/snippet}
		</Field>
		{#if form.values.number.trim()}
			<Field label={t('conferences.invite_name')} width="medium">
				{#snippet children(f)}<Input {...f} maxlength={100} bind:value={form.values.name} />{/snippet}
			</Field>
		{/if}
		<ChoiceList label={t('conferences.role')} choices={roles} bind:value={form.values.role} />
		<FormStatus message={form.status.state === 'error' ? form.status.message : ''} tone="error" />
	</form>
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy} icon="group_add"
			>{t('conferences.invite')}</Button
		>
	{/snippet}
</Dialog>
