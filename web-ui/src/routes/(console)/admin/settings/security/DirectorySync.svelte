<!--
  The directory sync beside its settings (docs/identity.md, The directory
  sync): what the last one did or why it changed nothing, and Sync now. That
  first asks the server what a sync would do (dry_run) and shows the numbers;
  the sync runs once they are confirmed, also when it held back because the
  roles of many accounts would change. It works with the saved settings.
-->
<script lang="ts">
	import { syncLdap, type LdapSync } from '#lib/api/identity.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { syncCounts, syncHeld, syncIsEmpty } from '#lib/identity/identity.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	interface Props {
		last: LdapSync | null;
		canSync: boolean;
		onsynced: (s: LdapSync) => void;
	}

	let { last, canSync, onsynced }: Props = $props();

	let busy = $state(false);
	let line = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({ message: '', tone: 'neutral' });

	/** What a sync did or would do, in one sentence */
	function said(s: LdapSync): string {
		const held = syncHeld(s);
		if (held) return t(held.key, held.values);
		const skipped = s.skipped ? ` ${t('identity.sync_skipped', { skipped: s.skipped })}` : '';
		return t('identity.sync_counts', syncCounts(s)) + skipped;
	}

	async function run() {
		busy = true;
		line = { message: '', tone: 'neutral' };
		try {
			const plan = await withStepUp(() => syncLdap({ dry_run: true }));
			if (plan.held && plan.held !== 'roles') {
				line = { message: said(plan), tone: 'error' };
				return;
			}
			if (!plan.held && syncIsEmpty(plan)) {
				line = { message: t('identity.sync_nothing'), tone: 'ok' };
				return;
			}
			const ok = await confirm({
				title: t('identity.sync_confirm_title'),
				message: t('identity.sync_counts', syncCounts(plan)),
				confirmLabel: t('identity.sync_apply')
			});
			if (!ok) return;
			const done = await withStepUp(() => syncLdap({ accept_role_changes: true }));
			line = { message: said(done), tone: done.held ? 'error' : 'ok' };
			onsynced(done);
		} catch (err) {
			const message = failureText(err, t('api_errors.directory_unavailable'));
			if (message) line = { message, tone: 'error' };
		} finally {
			busy = false;
		}
	}
</script>

<div class="sync" id="ldap-sync">
	{#if last}
		<p class="last">
			{t('identity.sync_last')}: <Time value={last.at} />
			<span class="did">{last.failed ? t('identity.sync_failed') : said(last)}</span>
		</p>
	{/if}
	{#if canSync}
		<div class="act">
			<Button size="sm" class="sync-now" icon={ICONS.refresh} {busy} onclick={() => void run()}
				>{t('identity.sync_now')}</Button
			>
			<FormStatus message={line.message} tone={line.tone} />
		</div>
	{/if}
</div>

<style>
	.sync {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		padding-block: var(--space-3);
	}
	.last {
		margin: 0;
		color: var(--text-muted);
	}
	.did {
		display: block;
	}
	.act {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
	}
</style>
