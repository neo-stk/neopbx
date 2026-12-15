<!--
  Invite to the app (docs/app-sign-in.md, Invitation): how long the code
  works (24 hours unless the admin picks 1 hour, 3 days or 7 days) and,
  for a person with an address, whether the server's mail sends it. Making
  it needs a step-up: when the server asks for it, the dialog asks for the
  admin's password (and second factor's code) itself, since a second dialog
  would replace this one, then tries again. It ends the person's open
  invitation. The answer is shown once in InvitationCard.
-->
<script lang="ts">
	import { ApiError } from '#lib/api/client.ts';
	import { getMe, stepUp } from '#lib/api/me.ts';
	import {
		createAppInvitation,
		INVITATION_HOURS,
		type AppInvitationCreated,
		type InvitationHours
	} from '#lib/api/users.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import { createForm, FormError } from '#lib/ui/form.svelte.ts';
	import InvitationCard from './InvitationCard.svelte';
	import { failureText } from './step-up.svelte.ts';
	import { HOURS_KEY } from './invitations.ts';
	import { mailAddressSetting } from './mail-address.ts';

	interface Props {
		user: { id: string; display_name: string; email: string };
		onclose: () => void;
		/** After an invitation was made, so the page reads the list again */
		oncreated?: () => void;
	}

	let { user, onclose, oncreated }: Props = $props();

	let created = $state.raw<AppInvitationCreated | null>(null);
	let addressSetting = $state('');
	/** The server asked for the admin's password again */
	let confirming = $state(false);
	/** The admin's own second factor: its code field shows while confirming */
	let needsCode = $state(false);

	const options = INVITATION_HOURS.map((h) => ({ value: String(h), label: t(HOURS_KEY[h]) }));

	const form = createForm({
		initial: { hours: '24', mail: false, password: '', code: '' },
		validate: (v) => ({
			password: confirming && !v.password ? t('stepup.password_required') : undefined,
			code: confirming && needsCode && !v.code.trim() ? t('stepup.code_required') : undefined
		}),
		submit: async (v) => {
			addressSetting = '';
			if (confirming) {
				try {
					await stepUp(v.password, needsCode ? v.code.trim() : undefined);
				} catch {
					throw new FormError(t('stepup.failed'), 'password');
				}
			}
			try {
				created = await createAppInvitation(
					user.id,
					Number(v.hours) as InvitationHours,
					v.mail && !!user.email
				);
			} catch (err) {
				if (err instanceof ApiError && err.code === 'step_up_required' && !confirming) {
					needsCode = await getMe().then(
						(me) => me.second_factor !== '',
						() => true
					);
					confirming = true;
					return;
				}
				addressSetting = mailAddressSetting(err);
				const text = failureText(err, t('people.invite_failed'));
				if (text) throw new FormError(text);
				return;
			}
			oncreated?.();
		}
	});
</script>

<Dialog class="invite-dialog" title={t('people.invite_title')} beforeclose={() => !form.busy} {onclose}>
	{#if created}
		<InvitationCard {created} name={user.display_name} email={user.email} />
	{:else}
		<form id={form.id} class="invite-form" onsubmit={form.onsubmit} novalidate>
			<p>{t('people.invite_intro', { name: user.display_name })}</p>
			<Field label={t('people.invite_lifetime')}>
				{#snippet children(f)}<Select {...f} {options} bind:value={form.values.hours} />{/snippet}
			</Field>
			{#if confirming}
				<p>{t('stepup.message')}</p>
				<Field label={t('stepup.password')} error={form.errors.password}>
					{#snippet children(f)}<Input
							{...f}
							type="password"
							autocomplete="current-password"
							data-autofocus
							bind:value={form.values.password}
						/>{/snippet}
				</Field>
				{#if needsCode}
					<Field label={t('stepup.code')} hint={t('stepup.code_hint')} error={form.errors.code} width="short">
						{#snippet children(f)}<Input
								{...f}
								inputmode="numeric"
								autocomplete="one-time-code"
								bind:value={form.values.code}
							/>{/snippet}
					</Field>
				{/if}
			{/if}
			{#if user.email && session.mailReady}
				<Switch
					label={t('people.invite_mail', { email: user.email })}
					hint={t('people.invite_mail_hint')}
					bind:checked={form.values.mail}
				/>
			{/if}
			{#if form.status.state === 'error'}<FormStatus status={form.status} />{/if}
			{#if addressSetting && form.values.mail}
				<a href={link(addressSetting)}>{t('settings.public_url')}</a>
			{/if}
		</form>
	{/if}
	{#snippet footer()}
		{#if created}
			<Button variant="primary" onclick={onclose}>{t('users.done')}</Button>
		{:else}
			<Button onclick={onclose} disabled={form.busy}>{t('common.cancel')}</Button>
			<Button type="submit" form={form.id} variant="primary" busy={form.busy}
				>{t('people.invite_make')}</Button
			>
		{/if}
	{/snippet}
</Dialog>

<style>
	.invite-form {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.invite-form p {
		margin: 0;
	}
</style>
