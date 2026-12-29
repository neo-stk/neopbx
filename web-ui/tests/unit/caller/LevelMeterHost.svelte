<!-- Passes the microphone from a snapshot, as the sound settings do, and replaces the snapshot. -->
<script lang="ts">
	import LevelMeter from '../../../src/lib/caller/LevelMeter.svelte';

	let snap = $state.raw({ microphone_id: 'a' });

	export function renew() {
		snap = { ...snap };
	}
</script>

<LevelMeter deviceId={snap.microphone_id} />
