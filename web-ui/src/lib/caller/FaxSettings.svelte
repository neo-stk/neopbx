<!--
  The Fax part of the web caller's Settings: the person's own fax number
  (the number faxes to their box arrive on and theirs go out with), and,
  when mail to fax is on, the address they write to instead, with Copy
  and a new address that ends the old one. Nothing shows without either.
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import Btn from './Btn.svelte';
	import { callerFax, faxByMail, ownFaxNumber } from './fax.svelte.ts';
	import { ui } from './ui.svelte.ts';

	onMount(() => {
		void callerFax.loadBoxes();
		void faxByMail.load();
	});

	const number = $derived(ownFaxNumber());
	const mail = $derived(faxByMail.usable ? faxByMail.me : null);
	let renewing = $state(false);

	async function copy() {
		if (!mail) return;
		try {
			await navigator.clipboard.writeText(mail.personal_address);
			ui.say(t('common.copied'));
		} catch (err) {
			ui.say(ui.errorText(err));
		}
	}

	async function renew() {
		const yes = await confirm({
			title: t('caller.fax.renew_title'),
			message: t('caller.fax.renew_message'),
			confirmLabel: t('fax.mail_renew'),
			danger: true
		});
		if (!yes) return;
		renewing = true;
		try {
			await faxByMail.renew();
			ui.say(t('fax.mail_renewed'));
		} catch (err) {
			ui.say(ui.errorText(err));
		} finally {
			renewing = false;
		}
	}
</script>

{#if number || mail}
	<div class="group" id="fax">
		<h2 class="label">{t('caller.tabs.fax')}</h2>
		{#if number}
			<div class="fact">
				<span class="key">{t('caller.fax.my_number')}</span>
				<span class="value">{formatPhone(number)}</span>
			</div>
		{/if}
		{#if mail}
			<div class="fact">
				<span class="key">{t('caller.fax.by_mail')}</span>
				<span class="value address">{mail.personal_address}</span>
			</div>
			<p class="quiet">
				{t(mail.number_in === 'subject' ? 'fax.mail_hint_subject' : 'fax.mail_hint_address', {
					box: mail.box_name
				})}
			</p>
			<div class="actions">
				<Btn onclick={() => void copy()}>{t('actions.copy')}</Btn>
				<Btn disabled={renewing} onclick={() => void renew()}>{t('fax.mail_renew')}</Btn>
			</div>
		{/if}
	</div>
{/if}

<style>
	.group {
		margin-top: var(--np-space-4);
	}
	.label {
		margin: 0;
		padding: var(--np-space-4) var(--np-space-1) var(--np-space-2);
		border-bottom: 1px solid var(--np-line);
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		font-weight: 500;
		line-height: var(--np-line-1);
	}
	.fact {
		display: grid;
		gap: 2px;
		padding: var(--np-space-3) var(--np-space-1);
		border-bottom: 1px solid var(--np-line);
	}
	.key {
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
	}
	.value {
		font-weight: 500;
		font-variant-numeric: tabular-nums;
	}
	.address {
		overflow-wrap: anywhere;
		user-select: all;
	}
	.quiet {
		margin: var(--np-space-3) var(--np-space-1) 0;
		color: var(--np-ink-2);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--np-space-2);
		padding-top: var(--np-space-3);
	}
</style>
