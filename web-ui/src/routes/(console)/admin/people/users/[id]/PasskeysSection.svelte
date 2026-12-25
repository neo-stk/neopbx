<!--
  Passkeys of a person (docs/accounts.md, Passkeys), from GET
  /api/users/{id}/passkeys, for whoever may edit the account: each with its
  kind and when it was last used. Removing one, such as a lost phone's,
  needs a step-up and leaves the others. When the account signs in with
  nothing else, the dialog says so. The section shows only when the account
  has passkeys.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { listUserPasskeys, removeUserPasskey, type UserPasskey } from '#lib/api/passkeys.ts';
	import type { User } from '#lib/api/users.ts';
	import { passkeyKind } from '#lib/account/passkeys.ts';
	import { formatDateTime } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		user: User;
		/** Whether the caller may turn off the person's second factor, and so remove a passkey that is it */
		mayDropFactor: boolean;
		/** The account changed (its second factor): the page loads it again */
		onchanged: () => void;
	}

	let { user, mayDropFactor, onchanged }: Props = $props();

	let items = $state.raw<UserPasskey[]>([]);
	let busy = $state('');
	const removable = $derived(mayDropFactor || items.length > 1 || user.second_factor !== 'passkey');

	async function load() {
		try {
			items = await listUserPasskeys(user.id);
		} catch {
			items = [];
		}
	}

	$effect(() => {
		// The account's second factor changes with its passkeys
		void [user.id, user.second_factor];
		untrack(() => void load());
	});

	function warning(p: UserPasskey): string {
		const name = user.display_name;
		if (p.only_sign_in) return t('users.passkey_remove_only', { name });
		const said = t('users.passkey_remove_message', { name });
		const last = items.length === 1 && user.second_factor === 'passkey' && user.has_password;
		return last ? `${said} ${t('users.remove_factor_confirm', { name })}` : said;
	}

	async function remove(p: UserPasskey) {
		const ok = await confirm({
			title: t('account.passkey_remove_title', { name: p.name }),
			message: warning(p),
			confirmLabel: t('account.passkey_remove'),
			danger: true
		});
		if (!ok) return;
		busy = p.id;
		try {
			await withStepUp(() => removeUserPasskey(user.id, p.id, p.only_sign_in));
			toast.success(t('account.passkey_removed', { name: p.name }));
			onchanged();
		} catch (err) {
			const text = failureText(err, t('account.passkey_remove_failed'));
			if (text) toast.error(text);
		} finally {
			busy = '';
			void load();
		}
	}
</script>

{#if items.length}
	<section class="section" id="passkeys" aria-labelledby="person-passkeys-title">
		<h2 id="person-passkeys-title" class="section-title">{t('account.passkeys')}</h2>
		<RowList label={t('account.passkeys')}>
			{#each items as p (p.id)}
				{#snippet rowSub()}
					<span>{t(passkeyKind(p))}</span>
					<span class="meta"
						>{p.last_used_at
							? t('account.passkey_used', {
									added: formatDateTime(p.created_at),
									used: formatDateTime(p.last_used_at)
								})
							: t('account.passkey_unused', { added: formatDateTime(p.created_at) })}</span
					>
				{/snippet}
				<ListRow title={p.name} sub={rowSub}>
					{#snippet actions()}
						{#if removable}
							<Button size="sm" class="passkey-remove" busy={busy === p.id} onclick={() => void remove(p)}
								>{t('account.passkey_remove_menu')}</Button
							>
						{/if}
					{/snippet}
				</ListRow>
			{/each}
		</RowList>
	</section>
{/if}

<style>
	.meta {
		display: block;
		color: var(--text-muted);
	}
</style>
