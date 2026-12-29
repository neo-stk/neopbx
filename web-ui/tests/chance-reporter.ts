import { randomUUID } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import type { Reporter, TestModule } from 'vitest/node';

/**
 * In CI a failed unit test runs once more. This writes each test that failed at
 * first to $RUNNER_TEMP/chance, one file each, in the form of
 * .github/ci/again.py, for the list "Tests that fail by chance"
 * (docs/flaky-tests.md).
 */
export default class ChanceReporter implements Reporter {
	onTestRunEnd(modules: readonly TestModule[]) {
		const temp = process.env.RUNNER_TEMP;
		if (!temp) return;
		const folder = path.join(temp, 'chance');
		for (const module of modules) {
			for (const test of module.children.allTests()) {
				if (!test.diagnostic()?.retryCount) continue;
				const result = test.result();
				fs.mkdirSync(folder, { recursive: true });
				const record = {
					kind: 'web',
					test: `web-ui/${module.relativeModuleId}: ${test.fullName}`,
					second: result.state === 'passed' ? 'passed' : 'failed',
					guard:
						/emergency|112|permission|not allowed|no access|role|hidden|withh|anonym|consent|recording notice/i.test(
							test.fullName
						),
					log: (result.errors ?? [])
						.map((e) => e.message)
						.join('\n')
						.slice(-6000)
				};
				fs.writeFileSync(path.join(folder, `${randomUUID()}.json`), JSON.stringify(record));
			}
		}
	}
}
