<!--
  The door of an extension without a person (/admin/devices/rooms/<id>):
  who may open it and its camera, or one button that makes the extension a
  door station.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { getDoor, removeDoor, type Door } from '#lib/api/doors.ts';
	import type { Extension } from '#lib/api/extensions.ts';
	import { extensionChoices, type ExtensionChoice } from '#lib/api/hotdesk.ts';
	import { formatDateTime } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import DoorSheet from './DoorSheet.svelte';

	let { extension }: { extension: Extension } = $props();

	const canEdit = canWrite('door.edit');
	/** undefined while it loads or could not be read */
	let door = $state.raw<Door | null | undefined>(undefined);
	let extensions = $state.raw<ExtensionChoice[]>([]);
	let editing = $state(false);

	$effect(() => {
		const id = extension.id;
		const ctrl = new AbortController();
		untrack(() => (door = undefined));
		getDoor(id, ctrl.signal).then(
			(d) => (door = d),
			() => {}
		);
		return () => ctrl.abort();
	});

	async function edit() {
		try {
			extensions = (await extensionChoices()).filter((x) => x.id !== extension.id);
			editing = true;
		} catch (err) {
			toast.error(failureText(err, t('extensions.action_failed')) ?? '');
		}
	}

	async function remove() {
		const ok = await confirm({
			title: t('doors.remove_title'),
			message: t('doors.remove_confirm', { name: extension.name }),
			confirmLabel: t('doors.remove'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await withStepUp(() => removeDoor(extension.id));
			door = null;
			toast.success(t('doors.removed_done', { name: extension.name }));
		} catch (err) {
			const text = failureText(err, t('extensions.action_failed'));
			if (text) toast.error(text);
		}
	}
</script>

{#snippet peopleFact()}
	{#each door?.people ?? [] as p (p.extension_id)}<span class="person"
			>{t('parking.extension_option', {
				number: p.number,
				name: p.name
			})}{#if p.holder && p.holder !== p.name}<span class="holder">{p.holder}</span>{/if}{#if p.blocked}<span
					class="holder">{t(p.blocked === 'off' ? 'common.off' : 'doors.shut')}</span
				>{/if}</span
		>{/each}
	{#if door?.other_people}<span class="person">{t('doors.other_people', { count: door.other_people })}</span
		>{/if}
	{#if door && !door.people.length && !door.other_people}<Empty word={t('doors.nobody')} />{/if}
{/snippet}

{#if door || (door === null && canEdit)}
	<section class="section" id="door" aria-labelledby="ext-door-title">
		<div class="section-head">
			<h2 id="ext-door-title">{t('doors.title')}</h2>
			{#if canEdit}
				<Button class="edit-door" size="sm" icon={door ? ICONS.edit : ICONS.add} onclick={() => void edit()}
					>{t(door ? 'extensions.edit' : 'doors.add')}</Button
				>
				{#if door}
					<Button class="remove-door" size="sm" onclick={() => void remove()}>{t('doors.remove')}</Button>
				{/if}
			{/if}
		</div>
		{#if door}
			<Facts
				items={[
					{ label: t('doors.key'), value: door.has_code ? door.open_key : '', empty: t('doors.no_code') },
					{ label: t('doors.people'), value: peopleFact },
					{
						label: t('doors.camera'),
						value: door.camera_changed_at
							? t('doors.camera_changed', { time: formatDateTime(door.camera_changed_at) })
							: door.has_camera
								? t('doors.camera_set')
								: ''
					}
				]}
			/>
			<p class="note">{t('doors.server_down')}</p>
		{/if}
	</section>
{/if}

{#if editing}
	<DoorSheet
		{extension}
		door={door ?? null}
		{extensions}
		onclose={() => (editing = false)}
		onsaved={(d) => {
			door = d;
			toast.success(t('doors.saved_done', { name: extension.name }));
		}}
	/>
{/if}

<style>
	.note {
		margin: var(--space-3) 0 0;
		max-width: var(--measure);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.person {
		display: block;
	}
	/* Who has the extension now, when its name does not say it, and why it opens nothing */
	.holder {
		margin-inline-start: var(--space-2);
		color: var(--text-muted);
	}
</style>
