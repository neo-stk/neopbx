// See https://svelte.dev/docs/kit/types#app.d.ts
declare global {
	/** The build keeps the component kit (NEOPBX_KIT=1) */
	const __NEOPBX_KIT__: boolean;
	namespace App {
		interface Error {
			message: string;
			status?: number;
			/**
			 * A page's own code did not arrive (the connection dropped while
			 * it loaded): 'retrying' while the page loads once more by itself,
			 * 'dropped' when that failed too (hooks.client.ts)
			 */
			connection?: 'retrying' | 'dropped';
		}
	}
}

export {};
