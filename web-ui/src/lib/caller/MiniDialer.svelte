<!--
  The pop-out phone's dial pad (#402), while no call is up: the typed
  number, the keys and Call. It dials through the main window's softphone
  (ui.dial), so Call from and Number shown apply as on the dial pad.
-->
<script lang="ts">
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import CallButton from './CallButton.svelte';
	import Keypad from './Keypad.svelte';
	import { ui } from './ui.svelte.ts';

	let { win }: { win: Window } = $props();

	let number = $state('');
	const ready = $derived(caller.phone?.snapshot.registration === 'registered');
	const message = $derived(
		ui.micPrompt
			? t(
					caller.phone?.snapshot.microphone === 'unavailable'
						? 'softphone.error.microphone_unavailable'
						: 'softphone.error.microphone_denied'
				)
			: ui.notice || (!number ? ui.failure : '')
	);

	function type(key: string) {
		number = (number + key).slice(0, 32);
	}

	async function call() {
		if (!number.trim()) return;
		if (await ui.dial(number)) number = '';
	}

	// Typing on the keyboard of the pop-out: digits, +, * and #, Backspace and Enter.
	// Enter calls, also right after a click or a tap on a key; on a button
	// reached with Tab that is no dial key it presses that button, until
	// something is typed.
	$effect(() => {
		let tabbed = false;
		const onPointer = () => (tabbed = false);
		const onKey = (e: KeyboardEvent) => {
			if (e.ctrlKey || e.metaKey || e.altKey) return;
			if (e.key === 'Tab') tabbed = true;
			if (/^[0-9*#+]$/.test(e.key)) {
				tabbed = false;
				type(e.key);
			} else if (e.key === 'Backspace') {
				tabbed = false;
				number = number.slice(0, -1);
			} else if (e.key === 'Enter') {
				const on = e.target as Element | null;
				if (tabbed && on?.closest?.('button:enabled:not(.np-key)')) return;
				void call();
			} else return;
			e.preventDefault();
		};
		win.document.addEventListener('keydown', onKey);
		win.document.addEventListener('pointerdown', onPointer);
		return () => {
			win.document.removeEventListener('keydown', onKey);
			win.document.removeEventListener('pointerdown', onPointer);
		};
	});
</script>

<section class="np-mini-dialer" aria-label={t('caller.dial.title')}>
	<output class="typed" aria-label={t('caller.dial.empty')}
		>{number ? formatPhone(number) : ''}<span class="placeholder">{number ? '' : t('caller.dial.empty')}</span
		></output
	>
	{#if message}<p class="failed" role="status">{message}</p>{/if}
	<Keypad
		label={t('caller.dial.keys')}
		dense
		onkey={type}
		pressed={null}
		edit={{
			plus: !number,
			erase: !!number,
			onplus: () => type('+'),
			onerase: () => (number = number.slice(0, -1))
		}}
	/>
	<CallButton
		text={t('caller.dial.call')}
		label={number ? t('caller.dial.call_name', { name: formatPhone(number) }) : t('caller.dial.call')}
		dense
		disabled={!ready || !number}
		onclick={() => void call()}
	/>
</section>

<style>
	.np-mini-dialer {
		display: flex;
		flex-direction: column;
		gap: var(--np-space-2);
		height: 100%;
		padding: var(--np-space-3) var(--np-space-4);
		--np-key: 52px;
	}
	.np-mini-dialer :global(.np-keypad) {
		gap: 6px 24px;
	}
	.typed {
		min-height: var(--np-line-4);
		overflow: hidden;
		font: 500 var(--np-size-4) / var(--np-line-4) var(--np-font-display);
		font-variant-numeric: var(--np-numbers);
		text-align: center;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.placeholder {
		color: var(--np-ink-2);
		font-size: var(--np-size-3);
	}
	.failed {
		margin: 0;
		color: var(--np-ink);
		font-weight: 500;
		text-align: center;
	}
</style>
