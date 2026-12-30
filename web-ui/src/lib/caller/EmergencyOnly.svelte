<!--
  All that is left of the web caller while an emergency call outlives the
  person's session (lib/shell/session-over.svelte.ts, #2598): the call with
  Mute and Hang up. The page goes to the sign-in after it.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { EMERGENCY_NOTICE_KEY } from '#lib/softphone/labels.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import CallPanel from './CallPanel.svelte';
	import EmergencyQuestion from './EmergencyQuestion.svelte';
	import { microphoneView } from './microphone.ts';
	import { secondNow } from './tick.svelte.ts';
	import { ui, upCalls } from './ui.svelte.ts';
	import { callView } from './views.ts';

	const snap = $derived(caller.phone?.snapshot ?? null);
	const current = $derived(caller.phone?.currentCall ?? upCalls(snap)[0] ?? null);

	let micBusy = $state(false);
	let micFailed = $state('');
	async function turnOnMicrophone(id: string) {
		micBusy = true;
		micFailed = '';
		try {
			await caller.phone?.phone.turnOnMicrophone(id);
		} catch (err) {
			micFailed = ui.errorText(err);
		} finally {
			micBusy = false;
		}
	}
	const none = () => undefined;
</script>

<main id="main-content" class="np-app over" data-testid="emergency-only">
	<p class="why" role="status">{t('mobile.sign_in.session_after_call')}</p>
	{#if snap?.emergency_notice}
		<p class="alert" role="alert">{t(EMERGENCY_NOTICE_KEY[snap.emergency_notice.code])}</p>
	{/if}
	{#if micFailed}<p class="alert" role="alert">{micFailed}</p>{/if}
	<!-- The desktop app asks here about a call on another phone system -->
	{#if ui.question}{#key ui.question}<EmergencyQuestion />{/key}{/if}
	{#if current}
		<div class="call">
			<CallPanel
				only
				call={callView(current, {
					now: secondNow(),
					nameOf: (c) => c.remote.name,
					heldSince: ui.heldSince,
					recoveringSince: ui.recoveringSince,
					recordingSince: {}
				})}
				features={{ record: false, join: false, move: false, mini: false, keypad: false, tips: false }}
				microphone={{
					...microphoneView(current),
					turnOn: () => void turnOnMicrophone(current.id),
					busy: micBusy
				}}
				on={{
					mute: () => ui.toggleMute(current),
					hold: () => ui.toggleHold(current),
					hangup: () => ui.hangup(current),
					keypad: none,
					audio: none,
					transfer: none,
					add: none,
					record: none,
					move: none,
					moveBack: none,
					mini: none
				}}
			/>
		</div>
	{/if}
</main>

<style>
	.over {
		display: flex;
		flex-direction: column;
		height: 100vh;
		height: 100dvh;
		overflow: auto;
		background: var(--np-bg);
		color: var(--np-ink);
	}
	.why,
	.alert {
		margin: 0;
		padding: var(--np-space-5) var(--np-space-5) 0;
		text-align: center;
	}
	.why {
		color: var(--np-ink-2);
	}
	.alert {
		color: var(--np-red);
	}
	.call {
		flex: 1;
	}
	@media (min-width: 720px) {
		.over {
			justify-content: center;
		}
		.call {
			flex: 0 1 520px;
		}
	}
</style>
