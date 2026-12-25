<!--
  Hot desking (/hot-desking, device.view): the shared desk phones, who is
  logged in at each since when, and their logout time, live. People with
  device.edit share phones, log people in and out and change a phone's settings;
  people with extension.edit say who may log in and set PINs; people with
  server.config change the dial code. docs/hot-desking.md describes the
  feature.
-->
<script lang="ts">
	import EntryTabs from '#lib/shell/EntryTabs.svelte';
	import { entryTitle } from '#lib/shell/nav-model.ts';
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		deviceChoices,
		extensionChoices,
		getDeskSettings,
		listDesks,
		logoutDesk,
		unshareDevice,
		type DeviceChoice,
		type ExtensionChoice,
		type HotDeskDevice
	} from '#lib/api/hotdesk.ts';
	import { allItems } from '#lib/api/pages.ts';
	import { loggedInText, shareable } from '#lib/callfeatures/hotdesk.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText } from '#lib/people/step-up.svelte.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { poll } from '#lib/state/live.ts';
	import { reloadOnPush } from '#lib/callfeatures/live.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { ICONS } from '#lib/util/display.ts';
	import CodeDialog from './CodeDialog.svelte';
	import LoginDialog from './LoginDialog.svelte';
	import PersonDialog from './PersonDialog.svelte';
	import ShareDialog from './ShareDialog.svelte';

	const allowed = can('device.view');
	const canEdit = canWrite('device.edit');
	const canPeople = canWrite('extension.edit');
	const canConfig = canWrite('server.config');

	let rows = $state.raw<HotDeskDevice[]>([]);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let code = $state<string | null>(null);
	let line = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({ message: '', tone: 'neutral' });
	let generation = 0;

	async function load() {
		const gen = ++generation;
		try {
			const list = await allItems((limit, offset) => listDesks({ limit, offset }));
			if (gen !== generation) return;
			rows = list;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('hotdesk.list_failed');
			throw err;
		} finally {
			if (gen === generation) loading = false;
		}
	}

	// People log in and out at the phones themselves: the server says
	// when, and the list loads again every 30 s in case a message was lost.
	$effect(() => {
		if (!allowed) return;
		return untrack(() => {
			const stop = poll(load, { every: 30_000 });
			const off = reloadOnPush('hotdesk', load);
			return () => {
				stop();
				off();
			};
		});
	});

	$effect(() => {
		if (!allowed) return;
		const ctrl = new AbortController();
		getDeskSettings(ctrl.signal).then(
			(s) => (code = s.dial_code),
			() => (code = null)
		);
		return () => ctrl.abort();
	});

	/** What the dialogs need, read when one first opens */
	let sharing = $state<HotDeskDevice | null | undefined>(undefined);
	let loggingIn = $state<HotDeskDevice | null>(null);
	let people = $state(false);
	let changingCode = $state(false);
	let devices = $state.raw<DeviceChoice[]>([]);
	let extensions = $state.raw<ExtensionChoice[]>([]);
	$effect(() => {
		if (sharing === null && !devices.length) {
			const ctrl = new AbortController();
			deviceChoices(ctrl.signal).then(
				(list) => (devices = list),
				() => (devices = [])
			);
			return () => ctrl.abort();
		}
	});
	$effect(() => {
		if ((loggingIn || people) && !extensions.length) {
			const ctrl = new AbortController();
			extensionChoices(ctrl.signal).then(
				(list) => (extensions = list),
				() => (extensions = [])
			);
			return () => ctrl.abort();
		}
	});

	function said(message: string, tone: 'ok' | 'error' = 'ok') {
		line = { message, tone };
	}

	async function logout(d: HotDeskDevice) {
		try {
			await logoutDesk(d.device_id);
			said(t('hotdesk.logged_out_done', { name: d.name }));
			void load().catch(() => {});
		} catch (err) {
			said(failureText(err, t('hotdesk.action_failed')) ?? '', 'error');
		}
	}

	async function unshare(d: HotDeskDevice) {
		const ok = await confirm({
			title: t('hotdesk.unshare_title'),
			message: t('hotdesk.unshare_confirm', { name: d.name, extension: d.home_extension }),
			confirmLabel: t('hotdesk.unshare'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await unshareDevice(d.device_id);
			said(t('hotdesk.unshared_done', { name: d.name }));
			void load().catch(() => {});
		} catch (err) {
			said(failureText(err, t('hotdesk.action_failed')) ?? '', 'error');
		}
	}

	const columns = $derived<Column<HotDeskDevice>[]>([
		{ id: 'name', label: t('hotdesk.device'), cell: nameCell, primary: true, minWidth: '12rem' },
		{ id: 'who', label: t('hotdesk.who_col'), cell: whoCell, minWidth: '12rem' },
		{ id: 'since', label: t('hotdesk.since_col'), cell: sinceCell, class: 'col-nowrap' },
		{ id: 'logout', label: t('hotdesk.logout_time'), cell: logoutCell, class: 'col-nowrap' },
		{ id: 'home', label: t('hotdesk.home_col'), cell: homeCell, class: 'col-nowrap' },
		...(canEdit
			? [
					{
						id: 'actions',
						label: t('hotdesk.actions'),
						labelHidden: true,
						cell: actionsCell,
						align: 'actions' as const
					}
				]
			: [])
	]);
</script>

{#snippet nameCell(d: HotDeskDevice)}{d.name}{/snippet}
{#snippet whoCell(d: HotDeskDevice)}{#if loggedInText(d)}{loggedInText(d)}{:else}<Empty
			word={t('hotdesk.nobody')}
		/>{/if}{/snippet}
{#snippet sinceCell(d: HotDeskDevice)}{#if d.logged_in_at}<Time value={d.logged_in_at} />{:else}<Empty
		/>{/if}{/snippet}
{#snippet logoutCell(d: HotDeskDevice)}{#if d.logout_time}{d.logout_time}{:else}<Empty
			word={t('hotdesk.no_logout_time')}
		/>{/if}{/snippet}
{#snippet homeCell(d: HotDeskDevice)}{d.home_extension}{/snippet}
{#snippet actionsCell(d: HotDeskDevice)}
	<MenuButton kebab label={t('hotdesk.device_actions', { name: d.name })}>
		{#if d.extension_id}
			<MenuItem icon="logout" onselect={() => void logout(d)}>{t('hotdesk.logout')}</MenuItem>
		{/if}
		<MenuItem icon="login" onselect={() => (loggingIn = d)}
			>{d.extension_id ? t('hotdesk.login_other') : t('hotdesk.login_open')}</MenuItem
		>
		<MenuItem icon={ICONS.edit} onselect={() => (sharing = d)}>{t('hotdesk.settings_open')}</MenuItem>
		<MenuDivider />
		<MenuItem class="act-unshare" icon={ICONS.delete} danger onselect={() => void unshare(d)}
			>{t('hotdesk.unshare_menu')}</MenuItem
		>
	</MenuButton>
{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide hotdesk-page">
		<div class="page-head">
			<h1>{entryTitle(session.nav, 'admin', 'devices', t('server.nav.hot_desking'))}</h1>
			<div class="page-actions">
				{#if canEdit}
					<Button class="share-phone" variant="primary" icon={ICONS.add} onclick={() => (sharing = null)}
						>{t('hotdesk.share_open')}</Button
					>
				{/if}
				{#if canPeople}
					<Button class="who-may" icon={ICONS.user} onclick={() => (people = true)}
						>{t('hotdesk.person_open')}</Button
					>
				{/if}
			</div>
		</div>
		<EntryTabs area="admin" entry="devices" />
		<ReadOnlyHint writes={['device.edit']} />

		<section class="section" aria-labelledby="desks-title">
			<h2 id="desks-title" class="sr-only">{t('server.nav.hot_desking')}</h2>
			<Table
				{rows}
				{columns}
				key={(d) => d.device_id}
				label={t('server.nav.hot_desking')}
				loading={loading && !rows.length}
				loadingText={t('hotdesk.loading')}
				error={loadError}
				onretry={() => void load().catch(() => {})}
				emptyText={canEdit ? t('hotdesk.empty') : t('hotdesk.empty_read')}
			/>
			<FormStatus message={line.message} tone={line.tone} />
		</section>

		{#if code !== null}
			<section class="section" aria-labelledby="code-title">
				<div class="section-head">
					<h2 id="code-title">{t('hotdesk.code_title')}</h2>
					{#if canConfig}
						<Button class="change-code" icon={ICONS.edit} onclick={() => (changingCode = true)}
							>{t('hotdesk.code_change')}</Button
						>
					{/if}
				</div>
				<p class="note">{t('hotdesk.code_note')}</p>
				<Facts items={[{ label: t('hotdesk.code'), value: code, empty: t('parking.code_off') }]} />
			</section>
		{/if}
	</div>

	{#if sharing !== undefined}
		<ShareDialog
			desk={sharing}
			devices={sharing ? [] : shareable(devices, rows)}
			onclose={() => (sharing = undefined)}
			onsaved={(d, added) => {
				said(added ? t('hotdesk.shared_done', { name: d.name }) : t('hotdesk.saved_done', { name: d.name }));
				void load().catch(() => {});
			}}
		/>
	{/if}
	{#if loggingIn}
		<LoginDialog
			desk={loggingIn}
			{extensions}
			onclose={() => (loggingIn = null)}
			onsaved={(d) => {
				said(t('hotdesk.logged_in_done', { name: d.name, who: loggedInText(d) }));
				void load().catch(() => {});
			}}
		/>
	{/if}
	{#if people}
		<PersonDialog {extensions} onclose={() => (people = false)} ondone={(text) => said(text)} />
	{/if}
	{#if changingCode && code !== null}
		<CodeDialog
			{code}
			onclose={() => (changingCode = false)}
			onsaved={(c) => {
				code = c;
				said(t('hotdesk.code_saved'));
			}}
		/>
	{/if}
	<StepUpHost />
{/if}

<style>
	.note {
		margin: 0;
	}
	.note {
		color: var(--text-muted);
		max-width: var(--measure);
	}
	.hotdesk-page :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
