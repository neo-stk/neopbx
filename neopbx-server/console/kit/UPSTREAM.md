# Upstream

Written new for NeoPBX after neo-stk/neodesk `neodesk-server/console/kit` at commit 48f6d3f3d.

NeoDesk's kit matches routes the way Express did (any letter case, first match wins, mounts, PassOn, OnMount), carries a Deps bundle of some sixty NeoDesk services and answers guard refusals in the Node console's words. NeoPBX keeps the shape: a Router with Get, Post, Put, Patch and Delete, guards as Deps methods that go first in a route's list and whose permission the table records, kit.OK, kit.Fail, kit.FailCode, kit.T, kit.Bind, the request accessors (ClientIP, Secure, Lang, CSRFToken) and Begin for tests.

New: patterns are http.ServeMux patterns with ServeMux's matching, a path that has other methods answers 405 with Allow, Who and SetIdentity are the seam where the sign-in part puts the identity, Deps.Permitted is the seam for permissions, kit.TN picks plural forms, kit.Page and kit.PageParams fix the list shape (limit, offset, total), and every error carries a code.

The sign-in part added SetSessionEnded and SessionEnded: the guards answer 401 with
`session_idle`, `session_expired` or `session_signed_out` when the request's session ended.
