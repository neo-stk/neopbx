<!--
  App invitations of a person (docs/app-sign-in.md, Invitation), from GET
  /api/users/{id}/app-invitations: each with where it stands (open until,
  used when, where and in which install, withdrawn, replaced, expired) and
  who made it. account.edit invites to the app while the account can get
  one (never signed in, no password or passkey) and withdraws an open one.
  The section shows only when there is something to show or do.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { listAppInvitations, withdrawAppInvitation, type AppInvitation } from '#lib/api/users.ts';
	import { formatDateTime } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { invitationLine } from '#lib/people/invitations.ts';
	import InviteDialog from '#lib/people/InviteDialog.svelte';
	import { failureText } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	interface Props {
		user: { id: string; display_name: string; email: string };
		canEdit: boolean;
		/** Whether the caller may invite; canEdit withdraws */
		canInvite: boolean;
		/** The page opens the dialog from its menu too: bump it to open */
		inviteRequest?: number;
	}

	let { user, canEdit, canInvite, inviteRequest = 0 }: Props = $props();

	let items = $state.raw<AppInvitation[]>([]);
	let possible = $state(false);
	let inviting = $state(false);
	let busy = $state('');

	async function load() {
		try {
			const page = await listAppInvitations(user.id);
			items = page.items;
			possible = page.possible;
		} catch {
			items = [];
			possible = false;
		}
	}

	$effect(() => {
		void user.id;
		untrack(() => void load());
	});

	let seen = untrack(() => inviteRequest);
	$effect(() => {
		if (inviteRequest !== seen) {
			seen = inviteRequest;
			untrack(() => (inviting = true));
		}
	});

	async function withdraw(inv: AppInvitation) {
		const ok = await confirm({
			title: t('people.invitation_withdraw_title'),
			message: t('people.invitation_withdraw_confirm', { name: user.display_name }),
			confirmLabel: t('people.invitation_withdraw'),
			danger: true
		});
		if (!ok) return;
		busy = inv.id;
		try {
			await withdrawAppInvitation(user.id, inv.id);
			toast.success(t('people.invitation_withdrawn_toast'));
		} catch (err) {
			const text = failureText(err, t('users.action_failed'));
			if (text) toast.error(text);
		} finally {
			busy = '';
			void load();
		}
	}
</script>

{#if items.length || (possible && canInvite)}
	<section class="section" id="invitations" aria-labelledby="person-invitations-title">
		<div class="section-head">
			<h2 id="person-invitations-title" class="section-title">{t('people.section_invitations')}</h2>
			{#if possible && canInvite}
				<Button
					class="invite-app"
					size="sm"
					variant="ghost"
					icon={ICONS.add}
					onclick={() => (inviting = true)}>{t('people.invite_title')}</Button
				>
			{/if}
		</div>
		{#if items.length}
			<ul class="invitations" aria-label={t('people.section_invitations')}>
				{#each items as inv (inv.id)}
					{@const line = invitationLine(inv, formatDateTime)}
					<li class={['invitation', line.open && 'is-open']}>
						<span class="main">
							<span class="name">{t(line.key, line.vars)}</span>
							<span class="sub"
								>{t('people.invitation_made', {
									name: inv.created_by,
									date: formatDateTime(inv.created_at)
								})}</span
							>
						</span>
						{#if line.open && canEdit}
							<Button size="sm" busy={busy === inv.id} onclick={() => void withdraw(inv)}
								>{t('people.invitation_withdraw')}</Button
							>
						{/if}
					</li>
				{/each}
			</ul>
		{:else}
			<p class="none">{t('people.invitations_none')}</p>
		{/if}
	</section>
{/if}

{#if inviting}
	<InviteDialog {user} onclose={() => (inviting = false)} oncreated={() => void load()} />
{/if}

<style>
	.invitations {
		margin: 0 calc(-1 * var(--row-pad-x));
		padding: 0;
		list-style: none;
	}
	.invitation {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-items: center;
		gap: 12px 20px;
		min-height: 56px;
		padding: 8px var(--row-pad-x);
		border-bottom: 1px solid var(--np-line);
	}
	.main {
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.name {
		font-size: 14px;
		font-weight: 500;
		overflow-wrap: anywhere;
	}
	.sub,
	.none {
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.none {
		margin: 0;
	}
</style>
