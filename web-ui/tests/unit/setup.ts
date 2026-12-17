import '@testing-library/jest-dom/vitest';
import { configure } from '@testing-library/svelte';
import { beforeAll } from 'vitest';

// findBy and waitFor give up after 5 s, not 1: a page that renders many
// parts takes a second or two alone and longer while other suites run on
// the same machine, and the 1 s default then fails as a wrong assertion.
configure({ asyncUtilTimeout: 5000 });

// The shared UI kit reads NeoPBX's data, as the root layout hands it over.
// Loaded in a hook, after the test file's vi.mock calls: kit-host imports the
// session, the API client and $app/paths, which tests replace.
beforeAll(async () => {
	const { setupNeoPBXKit } = await import('#lib/kit-host.ts');
	setupNeoPBXKit();
});
