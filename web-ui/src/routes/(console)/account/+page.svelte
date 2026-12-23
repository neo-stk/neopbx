<!--
  Your account (/account), from the account menu, for every account: the
  signed-in person's own things (GET /api/me).

  - Profile (#profile): name and email, with username and roles as facts
  - Language and formats (#preferences): console language, Formats, Clock,
    Time zone
  - Password (#password)
  - Second factor (#second-factor): the authenticator app, set up with a
    QR code, recovery codes, replace and remove (step-up first)
  - Passkeys (#passkeys): add, rename and remove passkeys and security
    keys (step-up first)
  - Sessions (#sessions): this browser and the others, end one, sign out
    everywhere
  - Recent activity (#activity): the newest sign-ins and security changes

  It is the settings template (SettingsPage) with links to its parts; each
  part has its own form and save, and says near it what happened. While an
  admin views the console as this account, the server refuses all of it,
  so the page says so instead.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { endMySession, getMe, listMySessions, signOutEverywhere, type Me } from '#lib/api/me.ts';
	import AppSessions from '#lib/app-sign-in/AppSessions.svelte';
	import PhoneSetup from '#lib/app-sign-in/PhoneSetup.svelte';
	import Password from '#lib/account/Password.svelte';
	import Preferences from '#lib/account/Preferences.svelte';
	import Profile from '#lib/account/Profile.svelte';
	import Passkeys from '#lib/account/Passkeys.svelte';
	import SecurityEvents from '#lib/account/SecurityEvents.svelte';
	import SecondFactor from '#lib/account/SecondFactor.svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { whenPageMayLeave } from '#lib/state/keep-page.ts';
	import SessionsList from '#lib/people/SessionsList.svelte';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { session } from '#lib/state/session.svelte.ts';
	import Notice from '#lib/ui/Notice.svelte';
	import States from '#lib/ui/States.svelte';
	import SettingsPage from '#lib/settings/SettingsPage.svelte';

	let me = $state.raw<Me | null>(null);
	let error = $state<string | null>(null);

	async function load() {
		try {
			me = await getMe();
			error = null;
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('account.load_failed');
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	const sections = $derived([
		{ id: 'profile', label: t('account.profile') },
		{ id: 'preferences', label: t('account.preferences') },
		{ id: 'password', label: t('account.password') },
		{ id: 'second-factor', label: t('account.factor') },
		{ id: 'passkeys', label: t('account.passkeys') },
		{ id: 'phone-app', label: t('app_sign_in.setup') },
		{ id: 'sessions', label: t('sessions.title') },
		{ id: 'activity', label: t('account.events') }
	]);
</script>

<SettingsPage
	id="account"
	need=""
	saveModel="none"
	title={t('account.title')}
	description={t('account.description')}
	{sections}
>
	{#if session.impersonation}
		<Notice message={t('account.viewing_as')} />
	{:else if error}
		<States kind="error" message={error} onretry={() => void load()} />
	{:else if !me}
		<States kind="loading" message={t('account.loading')} />
	{:else}
		<div class="account-parts">
			<Profile {me} onchange={(m) => (me = m)} />
			<Preferences {me} onchange={(m) => (me = m)} />
			<Password {me} />
			<SecondFactor {me} reload={load} />
			<Passkeys {me} reload={load} />
			<PhoneSetup />
			<section class="section account-part" id="sessions" aria-labelledby="sessions-title">
				<h2 id="sessions-title">{t('sessions.title')}</h2>
				<p class="note">{t('sessions.own_note')}</p>
				<SessionsList
					label={t('sessions.title')}
					load={listMySessions}
					end={endMySession}
					endAll={async () => {
						const n = await signOutEverywhere();
						whenPageMayLeave(() => location.assign(link('/login')));
						return n;
					}}
					endAllLabel={t('sessions.sign_out_everywhere')}
					endAllConfirm={t('sessions.sign_out_everywhere_confirm')}
				/>
				<AppSessions />
			</section>
			<SecurityEvents />
		</div>
		<StepUpHost />
	{/if}
</SettingsPage>

<style>
	.account-parts {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		align-items: start;
		gap: var(--space-7);
		max-width: var(--settings-max, 72rem);
	}
	@media (min-width: 1200px) {
		.account-parts {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
		.account-parts > :global(#sessions) {
			grid-column: 1 / -1;
		}
	}
	.account-parts :global(.account-part) {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		min-width: 0;
	}
	.account-parts :global(.part-form) {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		max-width: var(--measure);
	}
	.account-parts :global(.part-form > .form-group) {
		margin-bottom: 0;
	}
	.account-parts :global(.note) {
		margin: 0;
		color: var(--text-muted);
		max-width: var(--measure);
	}
</style>
