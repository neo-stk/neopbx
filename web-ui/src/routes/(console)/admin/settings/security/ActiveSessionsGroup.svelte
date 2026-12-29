<!--
  Active browser sessions on Settings > Sign-in and security (account.sessions).
  Shows the caller's own active sessions and those of accounts they may manage,
  with a one-click Sign out action for every session other than the current one.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import { endMySession } from '#lib/api/me.ts';
	import { endUserSession, listActiveSessions, type ActiveSession } from '#lib/api/users.ts';
	import { t, tf } from '#lib/i18n/i18n.svelte.ts';
	import { deviceOf } from '#lib/people/people.ts';
	import { failureText } from '#lib/people/step-up.svelte.ts';
	import { session as currentSession } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import States from '#lib/ui/States.svelte';
	import Time from '#lib/ui/Time.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	const PAGE_SIZE = 50;
	let rows = $state.raw<ActiveSession[]>([]);
	let total = $state(0);
	let pageNo = $state(1);
	let loading = $state(true);
	let error = $state<string | null>(null);
	let ending = $state<string | null>(null);
	let generation = 0;

	async function load(p = pageNo) {
		const gen = ++generation;
		loading = true;
		try {
			const page = await listActiveSessions({ limit: PAGE_SIZE, offset: (p - 1) * PAGE_SIZE });
			if (gen !== generation) return;
			rows = page.items;
			total = page.total;
			pageNo = p;
			error = null;
		} catch (err) {
			if (gen !== generation) return;
			error = err instanceof ApiError && err.status === 403 ? err.message : t('sessions.load_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	function clientLabel(ua: string): string {
		const s = ua.trim();
		if (!s) return '';
		const { browser, system } = deviceOf(s);
		if (browser && system) return t('sessions.browser_on', { browser, system });
		if (browser) return browser;
		return s.length > 60 ? `${s.slice(0, 57)}…` : s;
	}

	async function revoke(s: ActiveSession) {
		if (ending || !s.can_end) return;
		ending = s.id;
		try {
			if (currentSession.user && s.account_id === currentSession.user.id) {
				await endMySession(s.id);
			} else {
				await endUserSession(s.account_id, s.id);
			}
			rows = rows.filter((r) => r.id !== s.id);
			total = Math.max(0, total - 1);
			// The page fills up again, or the one before it shows when none is left on it
			void load(Math.max(1, Math.min(pageNo, Math.ceil(total / PAGE_SIZE))));
			toast.success(t('sessions.ended_one', { name: s.display_name || s.username }));
		} catch (err) {
			const msg = failureText(err, t('sessions.end_failed'));
			if (msg) toast.error(msg);
		} finally {
			ending = null;
		}
	}
</script>

<SettingsGroup
	id="active-sessions"
	title={tf('settings.security.active_sessions', 'Active sessions')}
	level={3}
>
	{#if error}
		<States kind="error" message={error} onretry={() => void load()} />
	{:else if loading && !rows.length}
		<States kind="loading" />
	{:else if !rows.length}
		<p class="empty-line">{t('sessions.empty')}</p>
	{:else}
		<ul class="calm-list">
			{#each rows as s (s.id)}
				{@const client = clientLabel(s.user_agent)}
				<li class="calm-row">
					<div class="calm-main">
						<span class="calm-title">
							{s.display_name || s.username}
							{#if s.display_name && s.username && s.display_name !== s.username}
								<span class="calm-handle">({s.username})</span>
							{/if}
						</span>
						<span class="calm-sub">
							{#if client}{client},
							{/if}
							{#if s.ip}<span class="mono">{s.ip}</span>,
							{/if}
							<Time value={s.last_seen_at} />
						</span>
					</div>
					{#if s.current}
						<span class="calm-meta">{t('sessions.this_browser')}</span>
					{:else if s.can_end}
						<Button size="sm" busy={ending === s.id} onclick={() => void revoke(s)}>
							{t('user_menu.sign_out')}
						</Button>
					{/if}
				</li>
			{/each}
		</ul>
		{#if total > PAGE_SIZE}
			<Pagination page={pageNo} {total} pageSize={PAGE_SIZE} onchange={(p) => void load(p)} />
		{/if}
	{/if}
</SettingsGroup>

<style>
	.calm-handle {
		color: var(--np-ink-2);
		font-weight: 400;
		font-size: 13px;
		margin-inline-start: 4px;
	}
	.empty-line {
		margin: 10px 0 0;
		color: var(--np-ink-2);
		font-size: var(--text-sm);
	}
</style>
