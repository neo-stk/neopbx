<!--
  The keys of a device (/admin/devices/<id>/keys for admins, /phone/devices/<id>/keys
  for a person's own phone): its BLF, speed dial and other programmable keys in order,
  as the phone and its expansion modules show them. The device's own person and people
  with device.edit change them; people with device.view read them. Every change saves
  the whole list at once, and provisioning writes it to the phone.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { ApiError } from '#lib/api/client.ts';
	import {
		allKeyTargets,
		getDeviceKeys,
		setDeviceKeys,
		type DeviceKey,
		type DeviceKeys,
		type KeyInput,
		type KeyTarget
	} from '#lib/api/presence.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import KeySheet from '#lib/presence/KeySheet.svelte';
	import { KIND_KEY, find, move, put, targetText, toInput, without } from '#lib/presence/keys.ts';
	import { failureText } from '#lib/people/step-up.svelte.ts';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import States from '#lib/ui/States.svelte';
	import Table from '#lib/ui/Table.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { FormError } from '#lib/ui/form.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { ICONS } from '#lib/util/display.ts';
	import { isChangedMeanwhile } from '#lib/util/edits.ts';

	const id = $derived(page.params.id ?? '');

	let data = $state.raw<DeviceKeys | null>(null);
	let loadError = $state<string | null>(null);
	let notFound = $state(false);
	let targets = $state.raw<KeyTarget[] | null>(null);
	let line = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({ message: '', tone: 'neutral' });
	let busy = $state(false);
	/** The key the sheet edits: -1 adds one, null closes it */
	let editing = $state<number | null>(null);

	async function load() {
		try {
			data = await getDeviceKeys(id);
			loadError = null;
			notFound = false;
		} catch (err) {
			if (err instanceof ApiError && err.status === 404) notFound = true;
			else loadError = err instanceof Error && err.message ? err.message : t('presence.keys_failed');
		}
	}

	$effect(() => {
		void id;
		untrack(() => {
			data = null;
			targets = null;
			void load();
		});
	});

	$effect(() => setPageTitle(data ? t('presence.keys_title', { name: data.device_name }) : null));

	/** The targets load when a sheet first needs them */
	$effect(() => {
		if (editing === null || targets !== null || !data?.can_edit) return;
		const ctrl = new AbortController();
		allKeyTargets(id, ctrl.signal).then(
			(list) => (targets = list),
			() => (targets = [])
		);
		return () => ctrl.abort();
	});

	const inputs = $derived((data?.keys ?? []).map(toInput));

	/**
	 * Saves the list with one change: to the key at index, or at the end for
	 * -1. When somebody else changed the list meanwhile, the change goes on
	 * the list that holds now, unless they changed the same key: then the page
	 * shows it, and a second try replaces it. On a refusal the page keeps what
	 * it had. `done` gets the place the key had.
	 */
	async function save(
		index: number,
		change: (list: KeyInput[], index: number) => KeyInput[],
		done: (index: number) => string
	) {
		if (!data) return;
		busy = true;
		try {
			const key = inputs[index];
			let at = index;
			try {
				data = await setDeviceKeys(id, change(inputs, at), data.revision);
			} catch (err) {
				if (!isChangedMeanwhile(err)) throw err;
				data = await getDeviceKeys(id);
				if (key) at = find(inputs, key, index);
				if (key && at < 0) throw new FormError(t('errors.changed_meanwhile'));
				data = await setDeviceKeys(id, change(inputs, at), data.revision);
			}
			line = { message: done(at), tone: 'ok' };
		} finally {
			busy = false;
		}
	}

	async function act(...what: Parameters<typeof save>) {
		try {
			await save(...what);
		} catch (err) {
			line = { message: failureText(err, t('presence.save_failed')) ?? '', tone: 'error' };
		}
	}

	async function remove(index: number, k: DeviceKey) {
		const ok = await confirm({
			title: t('presence.remove_key_title'),
			message: t('presence.remove_key_confirm', { position: k.position }),
			confirmLabel: t('presence.remove_key'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (ok) await act(index, without, (at) => t('presence.key_removed', { position: at + 1 }));
	}

	const columns = $derived<Column<DeviceKey>[]>([
		{ id: 'position', label: t('presence.position'), cell: positionCell, align: 'num' },
		{ id: 'kind', label: t('presence.kind'), cell: kindCell, primary: true, class: 'col-nowrap' },
		{ id: 'target', label: t('presence.target_col'), cell: targetCell, minWidth: '12rem' },
		{ id: 'label', label: t('presence.label'), cell: labelCell, minWidth: '10rem' },
		...(data?.can_edit
			? [
					{
						id: 'actions',
						label: t('presence.actions'),
						labelHidden: true,
						cell: actionsCell,
						align: 'actions' as const
					}
				]
			: [])
	]);
</script>

{#snippet positionCell(k: DeviceKey)}{k.position}{/snippet}
{#snippet kindCell(k: DeviceKey)}{t(KIND_KEY[k.kind])}{/snippet}
{#snippet targetCell(k: DeviceKey)}{#if targetText(k, t)}{targetText(k, t)}{:else}<Empty />{/if}{/snippet}
{#snippet labelCell(k: DeviceKey)}{#if k.label}{k.label}{:else}<Empty
			word={t('presence.label_phone')}
		/>{/if}{/snippet}
{#snippet actionsCell(k: DeviceKey)}
	{@const index = k.position - 1}
	<MenuButton kebab label={t('presence.key_actions', { position: k.position })}>
		<MenuItem icon={ICONS.edit} onselect={() => (editing = index)}>{t('presence.edit_key')}</MenuItem>
		<MenuItem
			icon="expand_less"
			disabled={busy || index === 0}
			onselect={() =>
				void act(
					index,
					(list, at) => move(list, at, -1),
					(at) => t('presence.key_moved', { position: at })
				)}>{t('presence.move_up')}</MenuItem
		>
		<MenuItem
			icon="expand_more"
			disabled={busy || index === inputs.length - 1}
			onselect={() =>
				void act(
					index,
					(list, at) => move(list, at, 1),
					(at) => t('presence.key_moved', { position: at + 2 })
				)}>{t('presence.move_down')}</MenuItem
		>
		<MenuItem class="act-remove" icon={ICONS.delete} danger onselect={() => void remove(index, k)}
			>{t('presence.remove_key_menu')}</MenuItem
		>
	</MenuButton>
{/snippet}

{#if notFound}
	<div class="page">
		<div class="page-head"><h1>{t('presence.device_not_found_title')}</h1></div>
		<p>{t('presence.device_not_found')}</p>
	</div>
{:else if loadError}
	<div class="page"><States kind="error" message={loadError} onretry={() => void load()} /></div>
{:else if !data}
	<div class="page"><States kind="loading" message={t('presence.keys_loading')} /></div>
{:else}
	<div class="page device-keys-page">
		<div class="page-head">
			<h1>{t('presence.keys_title', { name: data.device_name })}</h1>
			{#if data.can_edit}
				<div class="page-actions">
					<Button
						class="add-key"
						variant="primary"
						icon={ICONS.add}
						disabled={busy || data.keys.length >= data.max_keys}
						onclick={() => (editing = -1)}>{t('presence.add_key')}</Button
					>
				</div>
			{/if}
			<p class="page-description">
				{t('presence.keys_description', { number: data.extension_number, name: data.extension_name })}
			</p>
		</div>

		<section class="section" aria-labelledby="keys-title">
			<h2 id="keys-title" class="sr-only">{t('presence.keys')}</h2>
			<div class="list-count">
				<CountLine
					text={t(pluralKey('presence.keys_count_one', 'presence.keys_count_other', data.keys.length))}
					values={{ count: data.keys.length }}
				/>
			</div>
			<Table
				rows={data.keys}
				{columns}
				key={(k) => String(k.position)}
				label={t('presence.keys')}
				emptyText={data.can_edit ? t('presence.keys_empty') : t('presence.keys_empty_read')}
			/>
			<FormStatus message={line.message} tone={line.tone} />
		</section>
	</div>

	{#if editing !== null}
		<KeySheet
			key={editing >= 0 ? (inputs[editing] ?? null) : null}
			{targets}
			onclose={() => (editing = null)}
			onsave={(k) => {
				// A key somebody else removed meanwhile comes back at the end
				const index = editing !== null && editing < inputs.length ? editing : -1;
				return save(
					index,
					(list, at) => put(list, at, k),
					(at) =>
						at < 0
							? t('presence.key_added', { position: data?.keys.length ?? 0 })
							: t('presence.key_saved', { position: at + 1 })
				);
			}}
		/>
	{/if}
{/if}

<style>
	.list-count,
	.page > p {
		margin: 0;
	}
	.device-keys-page :global(td.col-nowrap),
	.device-keys-page :global(th.col-nowrap) {
		white-space: nowrap;
	}
</style>
