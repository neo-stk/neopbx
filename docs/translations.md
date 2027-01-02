# Translations

The console's texts are in 26 language files, `neopbx-server/console/static/files/lang/*.json`.
`go run ./cmd/repotool i18n-check` compares them with `en.json`: a language without a key fails the
check. A text that is missing at run time shows in English.

## Not read by a native speaker yet

These texts were translated without a native speaker reading them. Take a language out of a row
once somebody has read it, and the row when no language is left.

| Texts | Languages |
|---|---|
| `server.parameters.*` (System, Advanced) | all but English |
| `server.provider_hints.*` (Add trunk) | all but English |
