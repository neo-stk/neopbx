<!--
  Files a restored database does not know (GET /api/backups/found-files):
  shown only after a restore that left some. Taking them back in and deleting
  them needs backup.restore and the step-up.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		FOUND_FILES_MAX,
		changeFoundFiles,
		listFoundFiles,
		type FoundFile,
		type FoundFilePage
	} from '#lib/api/backups.ts';
	import { formatBytes, formatDate, formatDateTime, formatWords } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import { FOUND_KIND_KEY } from './backups.ts';

	interface Props {
		canRestore: boolean;
	}

	let { canRestore }: Props = $props();

	const PAGE_SIZE = 20;
	let page = $state(1);
	let list = $state.raw<FoundFilePage | null>(null);
	let busy = $state(false);

	async function load(to: number) {
		try {
			list = await listFoundFiles({ limit: PAGE_SIZE, offset: (to - 1) * PAGE_SIZE });
			page = to;
			if (!list.items.length && to > 1) await load(1);
		} catch (err) {
			// The rest of the page works without it
			if (list) toast.error(failureText(err, t('backups.list_failed')) ?? t('backups.list_failed'));
		}
	}

	$effect(() => {
		untrack(() => void load(1));
	});

	const keptUntil = $derived(
		list?.kept_until && Date.parse(list.kept_until) > Date.now() ? formatDate(list.kept_until) : ''
	);
	const notLooked = $derived(
		(list?.not_looked_at ?? []).map((p) => joinParts([t(FOUND_KIND_KEY[p.kind]), p.target]))
	);

	/** Takes files back or deletes them; the first refusal is shown */
	async function change(what: 'adopt' | 'remove', ids: string[]): Promise<number> {
		let done = 0;
		let refused = '';
		for (let i = 0; i < ids.length; i += FOUND_FILES_MAX) {
			const part = ids.slice(i, i + FOUND_FILES_MAX);
			const res = await withStepUp(() => changeFoundFiles(what, part));
			done += res.done;
			refused ||= res.failed[0]?.error ?? '';
		}
		if (refused) toast.error(refused);
		return done;
	}

	async function run(work: () => Promise<number>, said: (n: number) => string) {
		busy = true;
		try {
			const n = await work();
			if (n) toast.success(said(n));
		} catch (err) {
			const message = failureText(err, t('api_errors.found_file_failed'));
			if (message) toast.error(message);
		} finally {
			busy = false;
			void load(page);
		}
	}

	const adopted = (n: number) => tn('backups.found_adopted_one', 'backups.found_adopted_other', n);

	/** Every file that has an owner, also those of the other pages */
	async function adoptAll(): Promise<number> {
		const ids: string[] = [];
		for (let offset = 0; ; offset += 500) {
			const part = await listFoundFiles({ limit: 500, offset });
			ids.push(...part.items.filter((f) => f.can_adopt).map((f) => f.id));
			if (offset + 500 >= part.total) break;
		}
		return change('adopt', ids);
	}

	async function remove(f: FoundFile) {
		const ok = await confirm({
			title: t('backups.found_remove_title'),
			message: t('backups.found_remove_confirm', { file: f.file }),
			confirmLabel: t('backups.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (ok)
			await run(
				() => change('remove', [f.id]),
				() => t('backups.deleted')
			);
	}

	function about(f: FoundFile): string {
		return joinParts([
			// Its name is all there is to tell whose it may be
			f.into ? t('backups.found_into', { box: f.into }) : !f.can_adopt && f.file,
			f.on_server && t('recordings.location_local'),
			f.target && t('backups.found_on_target', { target: f.target }),
			f.reason === 'unproven' && t('backups.found_unproven'),
			formatBytes(f.size_bytes)
		]);
	}
</script>

{#if list && (list.total > 0 || notLooked.length > 0)}
	<SettingsGroup id="found-files" title={t('backups.found_title')} level={3}>
		{#snippet actions()}
			{#if canRestore && list?.items.some((f) => f.can_adopt)}
				<Button
					class="adopt-all"
					size="sm"
					icon={ICONS.history}
					{busy}
					onclick={() => void run(adoptAll, adopted)}>{t('backups.found_adopt_all')}</Button
				>
			{/if}
		{/snippet}
		<div class="group-body">
			<p class="note">
				{t('backups.found_text')}
				{#if keptUntil}{t('backups.found_until', { date: keptUntil })}{/if}
			</p>
			{#if notLooked.length}
				<p class="note">{t('backups.found_not_looked', { places: formatWords(notLooked) })}</p>
			{/if}
			<RowList label={t('backups.found_title')}>
				{#each list.items as f (f.id)}
					<ListRow title={joinParts([t(FOUND_KIND_KEY[f.kind]), formatDateTime(f.made_at)])}>
						{#snippet sub()}{about(f)}{/snippet}
						{#snippet actions()}
							{#if canRestore}
								<MenuButton kebab label={t('backups.actions_for', { name: f.file })}>
									{#if f.can_adopt}
										<MenuItem
											icon={ICONS.history}
											onselect={() => void run(() => change('adopt', [f.id]), adopted)}
											>{t('backups.found_adopt')}</MenuItem
										>
									{/if}
									<MenuItem icon={ICONS.delete} danger onselect={() => void remove(f)}
										>{t('backups.delete_menu')}</MenuItem
									>
								</MenuButton>
							{/if}
						{/snippet}
					</ListRow>
				{/each}
			</RowList>
			{#if list.total > PAGE_SIZE}
				<Pagination {page} total={list.total} pageSize={PAGE_SIZE} onchange={(p) => void load(p)} />
			{/if}
		</div>
	</SettingsGroup>
{/if}

<style>
	.note {
		margin: 0 0 var(--space-3);
		max-width: var(--measure);
		color: var(--text-muted);
		font-size: var(--text-sm);
		overflow-wrap: anywhere;
	}
</style>
