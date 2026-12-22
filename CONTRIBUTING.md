# Contributing to NeoPBX

Changes come in as pull requests against `main`. The
[pull request template](.github/pull_request_template.md) lists what a pull
request needs, and the notes in [docs/](docs/) describe how the parts work.

- Report security problems privately through a
  [security advisory](https://github.com/neo-stk/neopbx/security/advisories/new),
  never in a public issue.
- Code copied from another project names its source in an `UPSTREAM.md`.
- The web console's components, styles, i18n runtime and frame are the UI NeoDesk and NeoPBX share,
  [neo-stk/ui](https://github.com/neo-stk/ui), loaded as the submodule `web-ui/kit`
  (`git clone --recurse-submodules`, or `git submodule update --init web-ui/kit` in a clone).
  Change them there first, then move the submodule here in a pull request of its own
  ([web-ui/README.md](web-ui/README.md#the-shared-ui-kit) says how to try a kit branch here).
- Example phone numbers in tests, seed data, docs and screenshots are ones nobody can have:
  `+49 30 23125 000` to `999`, or for another kind of number one from
  [examplenumbers/numbers.json](neopbx-server/examplenumbers/numbers.json), which names the
  regulator's page for each range. CI checks it with `go run ./cmd/repotool numbers-check`
  (in `neopbx-server`).
- `openapi.json`, the CLI's `commands.json` and the language files grow with
  every part. Run `sh .github/merge/setup.sh` once in your clone: a merge of
  `main` then merges them by name (a route, a command, a string) instead of
  by line, and leaves conflict markers only where both sides changed the
  same value.
- Commit messages, AI-assisted contributions and the code of conduct follow
  the [guide of the neo-stk organisation](https://github.com/neo-stk/.github/blob/main/CONTRIBUTING.md).

## Contributor License Agreement

Before a pull request can be merged, every author of its commits signs the
[Contributor License Agreement](https://github.com/neo-stk/cla/blob/main/CLA.md).
A bot asks for it on your first pull request. You sign by posting this
comment there:

```text
I have read the CLA Document and I hereby sign the CLA
```

One signature covers every repository of the neo-stk organisation and all
your later pull requests.

You keep the copyright in your contribution, and it is published under the
AGPL-3.0 like the rest of NeoPBX. The agreement also lets the company behind
NeoPBX license it under other terms, which selling licence keys for
enterprise features and commercial licences needs.
[NOTICE.md](NOTICE.md#enterprise-features-and-licence-keys) describes that
model.
