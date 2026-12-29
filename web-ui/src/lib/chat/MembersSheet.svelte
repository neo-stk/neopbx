<!--
  The members of a group or a department conversation: each with their
  role and whether a tab of theirs is open. The owner and admins of a
  group add people; the owner makes members admins and hands the group
  on; removing someone asks first. Each change says here that it worked.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		addMember,
		listMembers,
		listPeople,
		removeMember,
		setMemberRole,
		type ChatConversation,
		type ChatMember,
		type ChatPersonResult
	} from '#lib/api/chat.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import ListRow from '#lib/ui/ListRow.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Presence from '#lib/ui/Presence.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import States from '#lib/ui/States.svelte';
	import { withOnline } from './logic.ts';

	interface Props {
		conversation: ChatConversation;
		me: string;
		onclose: () => void;
	}

	let { conversation: c, me, onclose }: Props = $props();

	let members = $state.raw<ChatMember[]>([]);
	/** The reader's own role now: it changes when they hand the group on */
	const role = $derived(members.find((m) => m.id === me)?.role ?? c.role);
	let loading = $state(true);
	let loadError = $state('');
	let status = $state('');
	let statusTone = $state<'neutral' | 'ok' | 'error'>('neutral');
	let search = $state('');
	let found = $state.raw<ChatPersonResult[]>([]);

	const ROLE_KEY: Record<string, string> = {
		owner: 'chat.role_owner',
		admin: 'chat.role_admin',
		member: 'chat.role_member'
	};

	async function load() {
		try {
			members = await listMembers(c.id);
			loadError = '';
		} catch (err) {
			loadError = err instanceof Error && err.message ? err.message : t('chat.members_failed');
		} finally {
			loading = false;
		}
	}
	$effect(() => untrack(() => void load()));
	// A member's app or browser coming online or going shows at once (#524)
	$effect(() =>
		onConsoleEvents((e) => {
			members = withOnline(members, e);
		})
	);

	$effect(() => {
		const q = search.trim();
		if (!q || !c.can.manage) {
			found = [];
			return;
		}
		// An answer to what was typed before counts no more
		let current = true;
		const id = setTimeout(
			() =>
				void untrack(async () => {
					try {
						const page = await listPeople(q);
						if (current) found = page.items.filter((p) => !members.some((m) => m.id === p.id));
					} catch {
						if (current) found = [];
					}
				}),
			250
		);
		return () => {
			current = false;
			clearTimeout(id);
		};
	});

	async function act(run: () => Promise<ChatMember[] | undefined>, done: string) {
		try {
			const out = await run();
			if (out) members = out;
			else await load();
			status = done;
			statusTone = 'ok';
		} catch (err) {
			status = err instanceof Error && err.message ? err.message : t('chat.action_failed');
			statusTone = 'error';
		}
	}

	async function remove(m: ChatMember) {
		const ok = await confirm({
			title: t('chat.remove_member_title', { name: m.name }),
			message: t('chat.remove_member_text'),
			confirmLabel: t('chat.remove_member'),
			danger: true
		});
		if (ok)
			await act(
				async () => {
					await removeMember(c.id, m.id);
					return undefined;
				},
				t('chat.member_removed', { name: m.name })
			);
	}
</script>

<Sheet title={t('chat.members_title', { title: c.title })} {status} {statusTone} {onclose}>
	{#if c.kind === 'group' && c.can.manage}
		<div class="add">
			<SearchField label={t('chat.add_people')} bind:value={search} small />
			{#if found.length}
				<RowList label={t('chat.people_to_add')}>
					{#each found as p (p.id)}
						<ListRow title={p.name} sub={joinParts([p.extension, p.departments])}>
							{#snippet actions()}
								<Button
									size="sm"
									icon="group_add"
									onclick={() => {
										search = '';
										void act(() => addMember(c.id, p.id), t('chat.member_added', { name: p.name }));
									}}>{t('chat.add_member')}</Button
								>
							{/snippet}
						</ListRow>
					{/each}
				</RowList>
			{/if}
		</div>
	{/if}
	{#if loading}
		<States kind="loading" message={t('chat.loading_members')} />
	{:else if loadError}
		<States kind="error" message={loadError} onretry={() => void load()} />
	{:else if !members.length}
		<States kind="empty" message={t('chat.no_members')} />
	{:else}
		<RowList label={t('chat.members')}>
			{#each members as m (m.id)}
				<ListRow
					title={m.id === me ? t('chat.you_named', { name: m.name }) : m.name}
					sub={c.kind === 'group' ? t(ROLE_KEY[m.role] ?? '') : m.username}
				>
					{#snippet start()}<Presence
							status={m.online ? 'online' : 'offline'}
							label={m.online ? t('chat.online') : t('chat.offline')}
						/>{/snippet}
					{#snippet actions()}
						{#if c.kind === 'group' && m.id !== me && (role === 'owner' || (role === 'admin' && m.role === 'member'))}
							<MenuButton label={t('chat.member_actions', { name: m.name })} kebab align="end">
								{#if role === 'owner' && m.role === 'member'}
									<MenuItem
										icon="verified_user"
										onselect={() =>
											void act(
												() => setMemberRole(c.id, m.id, 'admin'),
												t('chat.made_admin', { name: m.name })
											)}>{t('chat.make_admin')}</MenuItem
									>
								{/if}
								{#if role === 'owner' && m.role === 'admin'}
									<MenuItem
										icon="person"
										onselect={() =>
											void act(
												() => setMemberRole(c.id, m.id, 'member'),
												t('chat.made_member', { name: m.name })
											)}>{t('chat.make_member')}</MenuItem
									>
								{/if}
								{#if role === 'owner'}
									<MenuItem
										icon="key"
										onselect={() =>
											void act(
												() => setMemberRole(c.id, m.id, 'owner'),
												t('chat.made_owner', { name: m.name })
											)}>{t('chat.make_owner')}</MenuItem
									>
								{/if}
								<MenuItem icon="person_remove" danger haspopup="dialog" onselect={() => void remove(m)}
									>{t('chat.remove_member_ellipsis')}</MenuItem
								>
							</MenuButton>
						{/if}
					{/snippet}
				</ListRow>
			{/each}
		</RowList>
	{/if}
</Sheet>

<style>
	.add {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		margin-bottom: var(--space-4);
	}
</style>
