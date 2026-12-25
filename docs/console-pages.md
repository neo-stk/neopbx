# How a console page is built

This page is for people who add a page to the web console. It walks through one page that exists,
People (`/admin/people`, [people.md](people.md)), from the navigation entry to the browser test. The rules every page follows are
in [web-ui/README.md](../web-ui/README.md); the model behind accounts is in
[accounts.md](accounts.md).

## The parts of a page

| Part | Where | Users as the example |
|---|---|---|
| Navigation entry | `neopbx-server/console/access/nav.go` | `{id: "users", href: "/admin/people", textKey: "server.nav.entry_people", permission: "account.view", panel: "users"}` |
| Routes and shapes | `console/routes/<area>`, `openapi/openapi.json` | `GET /api/people`, `Person`, `PersonPage` |
| API calls | `web-ui/src/lib/api/<area>.ts` | `src/lib/api/users.ts` |
| Logic without DOM | `web-ui/src/lib/<area>/*.ts` | `src/lib/people/people.ts` (`userViewFromParams`, `accountStatus`) |
| Shared parts | `web-ui/src/lib/<area>/*.svelte` | `SessionsList`, `PanelAccessEditor`, `StepUpHost` |
| The page | `web-ui/src/routes/(console)/<path>/+page.svelte` | `routes/(console)/admin/people/+page.svelte` |
| Sheets and dialogs of the page | next to the page | `AddPersonSheet.svelte`, `users/[id]/MembershipDialog.svelte` |
| Texts | `neopbx-server/console/static/files/lang/*.json` | `users.*`, `perm.*`, all 26 files |
| Unit tests | `web-ui/tests/unit/<area>/` | `tests/unit/people/*.test.ts` |
| Fixtures | `web-ui/tests/fixtures/<area>/` | `tests/fixtures/accounts/users.json` |
| Browser tests | `web-ui/e2e/<area>/` | `e2e/people/people.spec.ts`, steps in `e2e/people/actions.ts` |

## 1. The navigation entry

The server builds the Rail navigation (`Phone`, `Supervisor`, `Admin`); the web app never adds a
page to it. Each area lists flat entries in `console/access/nav.go`, and entries with multiple
sub-pages define tabs rendered in one horizontal row under `h1` (hidden when only one tab is
visible). Each entry or tab declares the permission that shows it and the panel section that can
hide it, with its label in `server.nav.*`.

## 2. The API file

Every answer is read through a valibot schema that matches `openapi.json` member by member. Ids
are strings, times are RFC 3339 strings, lists are `{ items, total, limit, offset }`:

```ts
export const User = v.object({ id: v.string(), username: v.string(), /* … */ });
export const UserPage = pageOf(User);

export function listUsers(query: UserQuery, signal?: AbortSignal): Promise<UserPage> {
	return api(wrapped(UserPage), '/api/users', { query: { ...query }, signal });
}
```

One function per call. The file's comment names the routes and the shapes. A schema that no
longer reads the server's answer fails `tests/unit/people/api-fixtures.test.ts`.

## 3. Logic without DOM

What can be decided without a browser goes into a `.ts` module and gets unit tests: reading the
list's view from the address (`userViewFromParams`), the words and tone of a status
(`accountStatus`), which roles a person may give (`assignableRoles`). The page only wires them
up. The tests check each function with the recorded fixtures (`roles.json`), so they break when
the server's data changes shape.

## 4. The page

`routes/(console)/admin/people/+page.svelte` follows the same order as every list page:

1. **Permissions.** `can('account.view')` decides whether the page shows at all (`NoAccess`
   otherwise); `canWrite('account.create')` and the others decide which buttons appear. The
   server checks every request anyway, and the page still handles a 403 by saying the server's
   sentence.
2. **The view in the address.** Search, filters and the page number are `?q=&status=&department=&page=`.
   The page derives the view from `page.url` and changes it with `goto(..., { replace, reset: false })`,
   so Back undoes a filter and a link shows the same list.
3. **Data.** One load function with a generation counter, so a slow answer never overwrites a
   newer one. The server filters and pages (`limit` 50); the table shows one page and
   `Pagination` moves between pages.
4. **States.** `Table` takes `loading`, `error` with `onretry`, and `emptyText`: one sentence
   each, and a different sentence when filters hide everything.
5. **Actions.** One primary button (Add a person). Row actions sit in the row menu; destructive
   ones are last, marked `danger`, and ask first with `confirm()`. Each action ends with a toast
   or a line near where it happened (`FormStatus`).
6. **Sheets and dialogs.** Creating and editing (more than four fields) is a `Sheet`; a question
   with one to three fields is a `Dialog`. A dialog opened from another dialog would replace it,
   so a step that needs the password again inside a dialog asks for it there (Sign in as), and
   every other one uses `withStepUp()` with `StepUpHost` on the page.

The page uses only components of the shared UI kit (`#lib/ui/...`, in `web-ui/kit`), the shell's classes (`page`, `page-head`,
`section`) and the tokens. Every text is `t('key')`; dates go through `Time` or `format.ts`.

## 5. Texts

Every key goes into all 26 files under `neopbx-server/console/static/files/lang`, sorted, two
spaces, German with du. Keys built at run time are listed in a table of literal keys (see
`PERMISSION_KEY` in `src/lib/people/labels.ts`), so the language test finds them. A count uses
`tn()` or `pluralKey()` with `_one` and `_other`; for languages with more plural forms the text
can say "Accounts: {count}" so one form fits every number. `tests/unit/lang-files.test.ts` and
`repotool i18n-check` must pass.

## 6. Fixtures and the fixture server

The fixtures in `tests/fixtures/accounts` were recorded from a real server seeded with invented
people of the sample company Fernhill IT, with every secret replaced. `api-fixtures.test.ts`
checks each one against the answer schema of its route in `openapi.json` and reads it through the
console's schema. `e2e/fixture-accounts.ts` answers the people pages' routes from them for the
browser tests; writes answer what the server would send back, and the two routes that need a
step-up refuse until `POST /api/auth/step-up` got the test password.

## 7. Tests

- Unit tests for each `.ts` module and each shared component (`components.test.ts` renders
  `PanelAccessEditor`, `SessionsList`, `StepUpHost` with the real English texts). Break the code
  on purpose once and see the test fail.
- Browser tests per page in `e2e/<area>/`, run in CI against the fixture server (job "browser tests
  against a seeded server"). The steps a person takes are functions in
  `actions.ts` (`addPerson`, `stepUp`, `rowMenu`); the specs assert on what the page says and
  what it sends, so they move to a real server with other sample names only. Each spec checks
  one page with axe.

```sh
cd web-ui
npx vitest run tests/unit/people
NEOPBX_KIT=1 npm run build
NEOPBX_FIXTURES=1 npx playwright test e2e/people --project chromium
```

A unit test that renders nothing starts with `// @vitest-environment node`: setting up a browser
environment takes longer than most of these tests.

## Checklist for a new page

- [ ] Navigation entry and `server.nav.<page>` in every language
- [ ] Routes in `openapi.json`, schemas in `src/lib/api/<area>.ts`
- [ ] Permissions: hidden with `can()`/`canWrite()`, 403 handled
- [ ] Loading, empty and error state with one sentence each
- [ ] One primary button; destructive actions apart and confirmed
- [ ] Every action says that it worked or why not, near where it happened
- [ ] Every text in all 26 languages; dates and numbers through `format.ts`
- [ ] Light and dark, 390 to 1440 px, keyboard and screen reader names
- [ ] Unit tests that fail when the behaviour breaks, browser tests with steps in helpers
- [ ] Screenshots in the pull request
