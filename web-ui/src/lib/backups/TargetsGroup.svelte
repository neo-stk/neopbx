<!--
  Backup targets (/api/backup-targets): a folder on the server, an SFTP
  server or S3-compatible storage. A row says where the copies go and how
  the last copy went. Add target and Edit open TargetSheet; Test connects,
  counts the backups there and has the server write a small file. An SFTP server whose host key is not
  trusted yet shows its fingerprint, and Trust this key saves it. Restore
  from here… lists the target's backups and restores one. A target that
  another server with the same id uses says so, and This server goes on
  here… ends that. One whose folder is on the server's own disk, though
  nobody confirmed that, says so, and its menu does. Remove… asks first; the files on the target stay.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		deleteBackupTarget,
		listBackupTargets,
		takeOverBackupTarget,
		testBackupTarget,
		updateBackupTarget,
		type BackupOperation,
		type BackupTarget,
		type RemoteBackup
	} from '#lib/api/backups.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { canWritePanel } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Status from '#lib/ui/Status.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import States from '#lib/ui/States.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import { askOwnDisk } from './own-disk.ts';
	import RemoteBackupsDialog from './RemoteBackupsDialog.svelte';
	import RestoreDialog from './RestoreDialog.svelte';
	import TargetSheet from './TargetSheet.svelte';
	import { TARGET_KIND_KEY, targetBody, targetPlace, targetState, targetValues } from './backups.ts';

	interface Props {
		level?: 2 | 3;
		onchanged?: (targets: BackupTarget[]) => void;
		/** A restore from a target started */
		onstarted?: (op: BackupOperation) => void;
	}

	let { level = 2, onchanged, onstarted }: Props = $props();

	// Targets are where backups leave the server: setting them up needs
	// backup.restore, as a backup with keys does
	const canRun = $derived(canWritePanel('backup.restore', 'backup'));

	let rows = $state.raw<BackupTarget[]>([]);
	let loading = $state(true);
	let loadError = $state<string | null>(null);

	async function load() {
		loading = true;
		try {
			rows = (await listBackupTargets()).items;
			onchanged?.(rows);
			loadError = null;
		} catch (err) {
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('backups.targets_failed');
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	/** The target in the sheet: null adds one, undefined is no sheet */
	let editing = $state<BackupTarget | null | undefined>(undefined);
	/** What the sheet trusts from the start, after a test that showed something new */
	let trusting = $state('');

	/** The target whose backups are listed, and the one picked there */
	let listing = $state.raw<BackupTarget | null>(null);
	let picked = $state.raw<{ target: string; from: RemoteBackup; newestSigned: string | null } | null>(null);

	async function test(tg: BackupTarget) {
		try {
			const r = await testBackupTarget(tg.id);
			if (r.ok) {
				toast.success(
					t(pluralKey('backups.test_ok_one', 'backups.test_ok_other', r.backups_count), {
						name: tg.name,
						count: r.backups_count
					})
				);
				if (r.warning) toast.warning(r.warning);
				if (tg.kind === 'folder') void load(); // it looked on which disk the folder is
				return;
			}
			if (r.host_key) {
				const words = TRUST[tg.kind === 'ftp' ? 'certificate' : 'host_key'];
				const trust = await confirm({
					title: t(words.title),
					message: t(words.text, { name: tg.name, fingerprint: r.host_key.fingerprint }),
					confirmLabel: t(words.trust),
					confirmIcon: ICONS.approve
				});
				if (!trust) return;
				const key = r.host_key.presented;
				if ((tg.host_key || tg.answered) && tg.password_set) {
					// Another one than before gets the password only from somebody who knows it
					trusting = key;
					editing = tg;
					return;
				}
				await withStepUp(() => updateBackupTarget(tg.id, { ...targetBody(targetValues(tg)), host_key: key }));
				toast.success(t(words.trusted));
				void load();
				return;
			}
			toast.error(r.error ?? t('backups.test_failed'));
			if (tg.kind === 'folder') void load();
		} catch (err) {
			const why = failureText(err, t('backups.test_failed'));
			if (why) toast.error(why);
		}
	}

	/** What Test asks when it does not know the server yet */
	const TRUST = {
		host_key: {
			title: 'backups.host_key_title',
			text: 'backups.host_key_text',
			trust: 'backups.host_key_trust',
			trusted: 'backups.host_key_trusted'
		},
		certificate: {
			title: 'backups.certificate_title',
			text: 'backups.certificate_text',
			trust: 'backups.certificate_trust',
			trusted: 'backups.certificate_trusted'
		}
	};

	/** A folder that may miss its drive */
	const asksDisk = (tg: BackupTarget) => tg.on_own_disk && !tg.own_disk;

	async function useOwnDisk(tg: BackupTarget) {
		if (!(await askOwnDisk(tg.path))) return;
		try {
			await withStepUp(() => updateBackupTarget(tg.id, { ...targetBody(targetValues(tg)), own_disk: true }));
			toast.success(t('backups.target_saved', { name: tg.name }));
			void load();
		} catch (err) {
			const why = failureText(err, t('backups.target_save_failed'));
			if (why) toast.error(why);
		}
	}

	async function takeOver(tg: BackupTarget) {
		const ok = await confirm({
			title: t('backups.target_take_over_title'),
			message: t('backups.target_take_over_text', { name: tg.name }),
			confirmLabel: t('backups.target_take_over_confirm'),
			confirmIcon: ICONS.approve
		});
		if (!ok) return;
		try {
			await withStepUp(() => takeOverBackupTarget(tg.id));
			toast.success(t('backups.target_taken_over', { name: tg.name }));
			void load();
		} catch (err) {
			const why = failureText(err, t('backups.target_take_over_failed'));
			if (why) toast.error(why);
		}
	}

	async function remove(tg: BackupTarget) {
		const ok = await confirm({
			title: t('backups.target_remove_title'),
			message: t('backups.target_remove_confirm', { name: tg.name }),
			confirmLabel: t('backups.target_remove'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await withStepUp(() => deleteBackupTarget(tg.id));
			toast.success(t('backups.target_removed', { name: tg.name }));
			void load();
		} catch (err) {
			const why = failureText(err, t('backups.target_remove_failed'));
			if (why) toast.error(why);
		}
	}
</script>

<SettingsGroup id="backup-targets" title={t('backups.targets_title')} {level}>
	{#snippet actions()}
		{#if canRun}
			<Button class="add-target" size="sm" icon={ICONS.add} onclick={() => (editing = null)}
				>{t('backups.target_add')}</Button
			>
		{/if}
	{/snippet}
	<div class="group-body">
		{#if loadError}
			<States kind="error" message={loadError} onretry={() => void load()} />
		{:else if loading && !rows.length}
			<States kind="loading" message={t('backups.loading')} />
		{:else}
			<RowList label={t('backups.targets_title')}>
				{#each rows as tg (tg.id)}
					{@const s = targetState(tg)}
					<ListRow title={tg.name} onclick={canRun ? () => (editing = tg) : undefined}>
						{#snippet sub()}{t(TARGET_KIND_KEY[tg.kind])},
							<span class="mono">{targetPlace(tg)}</span>
							{#if tg.same_place_as.length}<span class="same-place"
									>{t('backups.target_same_place', { names: tg.same_place_as.join(', ') })}</span
								>{/if}
							{#if asksDisk(tg)}<span class="own-disk">{t('backups.target_own_disk')}</span>{/if}
							{#if tg.open_line}<span class="open-line">{t('backups.target_open_line')}</span>{/if}
							{#if tg.other_server_since}<span class="other-server">{t('backups.target_other_server')}</span
								>{/if}{/snippet}
						{#snippet end()}<Status
								tone={s.tone}
								label={t(s.key)}
								title={tg.last_error ?? undefined}
							/>{/snippet}
						{#snippet actions()}
							{#if canRun}
								<MenuButton kebab label={t('backups.actions_for', { name: tg.name })}>
									<MenuItem icon={ICONS.edit} onselect={() => (editing = tg)}
										>{t('backups.target_edit')}</MenuItem
									>
									<MenuItem icon={ICONS.refresh} onselect={() => void test(tg)}
										>{t('backups.target_test')}</MenuItem
									>
									<MenuItem
										class="act-restore"
										icon={ICONS.history}
										haspopup="dialog"
										onselect={() => (listing = tg)}>{t('backups.remote_menu')}</MenuItem
									>
									{#if asksDisk(tg)}
										<MenuItem
											class="act-own-disk"
											icon={ICONS.approve}
											haspopup="dialog"
											onselect={() => void useOwnDisk(tg)}>{t('backups.own_disk_menu')}</MenuItem
										>
									{/if}
									{#if tg.other_server_since}
										<MenuItem
											class="act-take-over"
											icon={ICONS.approve}
											haspopup="dialog"
											onselect={() => void takeOver(tg)}>{t('backups.target_take_over')}</MenuItem
										>
									{/if}
									<MenuItem class="act-remove" icon={ICONS.delete} danger onselect={() => void remove(tg)}
										>{t('backups.target_remove_menu')}</MenuItem
									>
								</MenuButton>
							{/if}
						{/snippet}
					</ListRow>
				{:else}
					<ListRow empty title={t('backups.targets_empty')} />
				{/each}
			</RowList>
		{/if}
	</div>
</SettingsGroup>

{#if listing}
	{@const tg = listing}
	<RemoteBackupsDialog
		target={tg}
		onclose={() => (listing = null)}
		onpick={(from, newestSigned) => {
			picked = { target: tg.id, from, newestSigned };
			listing = null;
		}}
	/>
{/if}
{#if picked}
	<RestoreDialog
		backup={picked.from.backup}
		remote={{ target: picked.target, signed: picked.from.signed, newestSigned: picked.newestSigned }}
		onclose={() => (picked = null)}
		onstarted={(op) => onstarted?.(op)}
	/>
{/if}
{#if editing !== undefined}
	<TargetSheet
		target={editing}
		trust={trusting}
		onclose={() => {
			editing = undefined;
			trusting = '';
		}}
		onsaved={(tg) => {
			toast.success(t('backups.target_saved', { name: tg.name }));
			void load();
		}}
	/>
{/if}

<style>
	.same-place,
	.own-disk,
	.open-line,
	.other-server {
		display: block;
		color: var(--warning);
	}
</style>
