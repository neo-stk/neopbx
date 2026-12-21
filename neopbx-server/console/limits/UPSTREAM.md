# Upstream

limiter.go is copied from neo-stk/neodesk `neodesk-server/console/limits/limiter.go` at commit 48f6d3f3d, with its generic tests (fixed window, keys, skip, rounding, idle keys, concurrency).

## What changed

- Skip takes the request only; the Node path argument is gone.
- A limiter without a message answers with the answer envelope and the code rate_limited.
- parseIntOr (Node's parseInt) is gone; the maximums come from package config.
- set.go is written new: four limiters (API per address, Read and Write per person, Login per address) instead of NeoDesk's ten, whose path lists named NeoDesk routes. WAN (the RustDesk client API port) and the vectors from the Node console are gone.
- The sign-in part added SecondFactor (codes and step-ups, 10 per address per 5 minutes) and
  PasswordChange (3 per person per 5 minutes), after NeoDesk's TOTPVerify and PasswordChange.
- Config.MessageFor makes the 429 body per request, so a route's own limiter answers in the
  request's language (the test push of the web caller, #465).
