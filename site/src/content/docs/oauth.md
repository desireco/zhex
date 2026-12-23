---
title: OAuth
description: Sign in from a command-line program with OAuth 2.0 Authorization Code and PKCE — the browser flow, the loopback callback, token exchange and refresh, and JWT claims — as the embedded std/oauth module.
section: Standard library
order: 113
---

`std/oauth` is an embedded pure-Zhex standard module (`use std/oauth`, #339): the OAuth 2.0 Authorization Code flow with PKCE (S256) that command-line programs use to sign a user in through their browser. It is built on [`std/http`](http.html) and [`std/process`](process.html), adds no host words, knows no vendor, stores nothing, and prints nothing.

It runs under `zhex run` and in native programs. In the browser engine the pure words (`random-token`, `code-challenge`, `jwt-payload`, `check-claims`) work and the network words fence with `not-available-in-build`; compiled WebAssembly fences the module.

## Sign in

```zhex
use std/oauth

word main()
    let provider = oauth.Provider(authorize-url: "https://auth.example/authorize", token-url: "https://auth.example/token", client-id: "my-client", scope: "openid offline_access")
    let tokens = oauth.login(provider) try
    print("signed in for " + int.to-string(tokens.expires-in) + " seconds")
```

`oauth.login` binds a listener on `127.0.0.1`, opens the browser, waits for the redirect, exchanges the code, and closes the listener. If the browser cannot be opened, `login` returns that error. To offer the URL by hand instead, use the steps:

```zhex
word sign-in(provider: oauth.Provider) -> Unit
    let attempt = oauth.begin(provider) try
    defer oauth.close(attempt)
    let opened = oauth.open(attempt) catch problem
        print("Open this URL to sign in: " + attempt.url)
    let callback = oauth.wait-callback(attempt) try
    let tokens = oauth.exchange-code(provider, callback.code, attempt.redirect-uri, attempt.verifier) try
    print("signed in")
```

`callback.params` holds every query parameter of the redirect, for providers that return more than a code, such as an issued client id. `login` checks that an ID token repeats the sign-in's `nonce`; when you use the steps, pass `attempt.nonce` to `check-claims` yourself.

## Provider

| Field | Default | Meaning |
|---|---|---|
| `authorize-url` | required | where the browser signs in |
| `token-url` | required | where codes and refresh tokens are traded |
| `client-id` | required | the registered client |
| `scope` | `""` | sent in the authorize URL when set |
| `resource` | `""` | sent to both endpoints when set (RFC 8707) |
| `redirect-host` | `"127.0.0.1"` | `127.0.0.1` or `localhost`, only as written in the redirect URI |
| `redirect-port` | `0` | `0` takes a free port; a busy preferred port falls back to one |
| `redirect-path` | `"/auth/callback"` | the only path the listener accepts |
| `extra-authorize-params` | `{}` | added to the authorize URL |
| `extra-token-params` | `{}` | added to every token request |
| `timeout-ms` | `600_000` | how long to wait for the browser |

Both URLs must be `https`, or `http` on a loopback host (`localhost`, `127.0.0.1`, `[::1]`). The listener always binds `127.0.0.1`, whatever the redirect URI says.

The extra maps cannot replace what the module sends: naming `response_type`, `client_id`, `redirect_uri`, `scope`, `resource`, `state`, `nonce`, `code_challenge`, `code_challenge_method`, `code_verifier`, `grant_type`, or `client_secret` in `extra-authorize-params`, or `grant_type`, `code`, `refresh_token`, `redirect_uri`, `client_id`, `code_verifier`, `response_type`, `state`, `code_challenge`, `code_challenge_method`, or `resource` in `extra-token-params`, fails before anything is sent. A confidential client passes `client_secret` in `extra-token-params`; it is sent in the form body (HTTP Basic client authentication is not supported).

## The callback

The listener answers any other path with `404` and any other method on the redirect path with `405`, and keeps waiting under one `timeout-ms` deadline. The first `GET` of the redirect path ends the wait:

- a missing, repeated, or wrong `state` fails `oauth-state`, and nothing else in the request is used;
- a provider `error` fails `oauth-callback`, with the provider's text shortened and stripped of control characters;
- anything other than exactly one non-empty `code` fails `oauth-callback`.

Because a wrong state ends the sign-in, another page or program on the same machine that finds the port can make a sign-in fail (it cannot complete one). Start the sign-in again.

## Tokens

`exchange-code` and `refresh` POST a form to `token-url`, never follow a redirect, and give up after `timeout-ms` (30 seconds by default) without response headers or with a stalled body. They return `OAuthTokens`: `access-token`, `refresh-token`, `id-token`, `expires-in` (`0` when the server gives none), `token-type`, `scope`, and `raw`, the whole response as `Json`.

`refresh(provider, refresh-token)` returns the rotated refresh token when the server sends one and the one you gave otherwise, so always store the result. Processes that share a token store should read, refresh, and write under one `file.lock`, and keep the store private with `file.make-folder-private` and `file.write-private` (see [Files](files.html)).

## Errors

| Code | Meaning |
|---|---|
| `oauth-timeout` | no sign-in arrived in time |
| `oauth-state` | the callback's state did not match |
| `oauth-callback` | the provider refused, the callback had no usable code, or the authorize side of the provider is invalid |
| `oauth-token` | the token endpoint refused or answered badly, or the token side of the provider is invalid |
| `oauth-claims` | an unreadable JWT or a claim that does not match |

Host errors pass through unchanged: `cancelled`, `net-request`, `net-read`, `net-listen`, `process-open-url`, and `random-error`.

Two words classify a token failure:

```zhex
let tokens = oauth.refresh(provider, saved) catch problem
    if oauth.needs-login(problem)
        console.err("The sign-in expired; sign in again.")
    elif oauth.is-retryable(problem)
        console.err("The server is unavailable; try again later.")
    else
        console.err(error.message(problem))
    console.exit(1)
```

`needs-login` is true when the endpoint answers `invalid_grant`. `is-retryable` is true for a transport failure, a `408`, `429`, or `5xx` status, and `temporarily_unavailable`. A refresh whose response was lost may already have rotated the token, so a retry can end in `needs-login`. Both read the error as the module made it, so ask them before adding context with `error.wrap`.

No message carries a token, code, verifier, client secret, or token response body. `--trace` is different: it prints the arguments and values of every word, secrets included, so do not share a trace of a sign-in.

## JWT claims

`jwt-payload(token)` returns a JWT's claims as a `Json` object. **It does not verify the signature.** That is acceptable only for a token your program received directly from the token endpoint over TLS, as the ID token from `exchange-code` and `refresh` on an `https` token URL. It is not acceptable for a token from anywhere else — a redirect, an incoming request, a file others can write — because anyone can write such a token with any claims. This module cannot verify RS256 or fetch provider keys.

```zhex
let claims = oauth.jwt-payload(tokens.id-token) try
oauth.check-claims(claims, oauth.ClaimChecks(issuer: "https://auth.example", audience: "my-client", nonce: attempt.nonce)) try
```

`check-claims` always requires `exp`, as whole seconds, and allows `skew-seconds` (60 by default) of clock difference. `issuer`, `audience` (matched against a string or an array of strings), `nonce`, and `subject` are checked when set; an empty string is not checked.

## Words

- `login(provider) -> Result<OAuthTokens, Error>`
- `begin(provider) -> Result<SignIn, Error>`, `open(sign-in) -> Result<Unit, Error>`, `wait-callback(sign-in) -> Result<Callback, Error>`, `close(sign-in) -> Unit`
- `exchange-code(provider, code, redirect-uri, verifier, timeout-ms = 30_000) -> Result<OAuthTokens, Error>`
- `refresh(provider, refresh-token, timeout-ms = 30_000) -> Result<OAuthTokens, Error>`
- `needs-login(problem) -> Bool`, `is-retryable(problem) -> Bool`
- `jwt-payload(token) -> Result<Json, Error>`, `check-claims(claims, checks) -> Result<Unit, Error>`
- `random-token() -> Result<String, Error>`, `code-challenge(verifier) -> String`
