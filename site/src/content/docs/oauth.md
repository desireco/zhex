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

`callback.params` holds the redirect's query parameters, for providers that return more than a code, such as an issued client id. A parameter other than `state`, `code`, `error`, and `error_description` that is badly encoded is left out. Set the provider's `issuer` to have the `iss` parameter (RFC 9207) checked. `login` checks that an ID token repeats the sign-in's `nonce`; when you use the steps, pass `attempt.nonce` to `check-claims` yourself.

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
| `issuer` | `""` | when set, the only `iss` a callback may carry (RFC 9207) |
| `require-issuer` | `false` | also refuse a callback without `iss`; needs `issuer` |

Both URLs must be `https`, or `http` on a loopback host (`localhost`, `127.0.0.1`, `[::1]`); such a token request is not sent through an HTTP proxy. The listener always binds `127.0.0.1`, whatever the redirect URI says.

The extra maps cannot replace what the module sends: naming `response_type`, `client_id`, `redirect_uri`, `scope`, `resource`, `state`, `nonce`, `code_challenge`, `code_challenge_method`, `code_verifier`, `grant_type`, or `client_secret` in `extra-authorize-params`, or `grant_type`, `code`, `refresh_token`, `redirect_uri`, `client_id`, `code_verifier`, `response_type`, `state`, `code_challenge`, `code_challenge_method`, or `resource` in `extra-token-params`, fails before anything is sent. A confidential client passes `client_secret` in `extra-token-params`; it is sent in the form body (HTTP Basic client authentication is not supported).

## The callback

The listener answers any other path with `404`, any other method on the redirect path with `405`, and a `Host` other than the redirect URI's host and port with `400`, and keeps waiting under one `timeout-ms` deadline.

A `GET` of the redirect path with a missing, repeated, or wrong `state` also gets `400`, nothing in it is used, and the wait goes on: any page in the browser or program on the machine can send one, so it must not end your sign-in. If the deadline passes after such a request, the failure is `oauth-state` instead of `oauth-timeout`. A provider that leaves `state` out of its error reply therefore ends this way, at the deadline.

With the right state, the request ends the wait:

- with `issuer` set, an `iss` that is not exactly it, is repeated or undecodable, or is missing under `require-issuer` fails `oauth-callback` with a fixed message. This is judged before the code or the error, and nothing the callback said is shown. Set it from the server's metadata, with `require-issuer: true` when the metadata has `authorization_response_iss_parameter_supported`;
- a provider `error` fails `oauth-callback`, with the provider's text shortened and stripped of control characters;
- anything other than exactly one non-empty `code` fails `oauth-callback`.

The authorize URL, with its `state`, `code_challenge`, and any extra parameters such as a login hint, is passed to the system's URL opener as an argument, so other users of the machine may see it in the process list. It holds no verifier or client secret.

## Tokens

`exchange-code` and `refresh` POST a form to `token-url`, and never follow a redirect. `timeout-ms` (30 seconds by default) is a stall timeout, not an overall deadline: it bounds the wait for the response headers and then each pause in the body. They return `OAuthTokens`: `access-token`, `refresh-token`, `id-token`, `expires-in` (`0` when the server gives none), `token-type`, `scope`, and `raw`, the whole response as `Json`. A `scope` or `token_type` that is not a string is read as absent. `exchange-code` fails a `token_type` other than `Bearer` (any case). `refresh` does not judge it, because failing there would lose a rotated refresh token; check `tokens.token-type` if your provider could change it.

Printing tokens prints secrets, and so does a failing `check.equal` on an `OAuthTokens` value: compare single fields that are not secret in tests of your own.

`refresh(provider, refresh-token)` returns the rotated refresh token when the server sends one and the one you gave otherwise, so always store the result. Processes that share a token store should read, refresh, and write under one `file.lock`, and keep the store private with `file.make-folder-private` and `file.write-private` (see [Files](files.html)).

## Errors

| Code | Meaning |
|---|---|
| `oauth-timeout` | no sign-in arrived in time |
| `oauth-state` | only callbacks with the wrong state arrived in time |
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

`needs-login` is true when the endpoint answers `invalid_grant`. `is-retryable` is true for a transport failure other than an invalid request or a TLS failure, a `408`, `429`, or `5xx` status, and `temporarily_unavailable`. For an `oauth-token` error both words read its `reason` detail, `invalid-grant` or `retryable`; a refusal that is neither has none.

Retrying needs care after a lost response. Never retry `exchange-code`: the code may be spent, and a code is good once. A retried `refresh` may send a token the server has already rotated; some providers treat that reuse as theft and revoke the whole grant, so prefer asking the user to sign in again when the provider does that. Both read the error as the module made it, so ask them before adding context with `error.wrap`.

No message carries a token, code, verifier, client secret, or token response body. `--trace` is different: it prints the arguments and values of every word, secrets included, so do not share a trace of a sign-in.

## JWT claims

`jwt-payload(token)` returns a JWT's claims as a `Json` object. **It does not verify the signature.** That is acceptable only for a token your program received directly from the token endpoint over TLS, as the ID token from `exchange-code` and `refresh` on an `https` token URL. It is not acceptable for a token from anywhere else — a redirect, an incoming request, a file others can write — because anyone can write such a token with any claims. This module cannot verify RS256 or fetch provider keys.

```zhex
let claims = oauth.jwt-payload(tokens.id-token) try
oauth.check-claims(claims, oauth.ClaimChecks(issuer: "https://auth.example", audience: "my-client", nonce: attempt.nonce)) try
```

`check-claims` always requires `exp`, as whole seconds, and allows `skew-seconds` (60 by default) of clock difference. `issuer`, `audience` (matched against a string or an array of strings), `nonce`, and `subject` are checked when set. **An empty expected value skips that check**, so before passing a value loaded from storage, make sure it is not empty. With an `audience`, an `azp` claim must equal it, and an `aud` array of several entries needs one.

## Words

- `login(provider) -> Result<OAuthTokens, Error>`
- `begin(provider) -> Result<SignIn, Error>`, `open(sign-in) -> Result<Unit, Error>`, `wait-callback(sign-in) -> Result<Callback, Error>`, `close(sign-in) -> Unit`
- `exchange-code(provider, code, redirect-uri, verifier, timeout-ms = 30_000) -> Result<OAuthTokens, Error>`
- `refresh(provider, refresh-token, timeout-ms = 30_000) -> Result<OAuthTokens, Error>`
- `needs-login(problem) -> Bool`, `is-retryable(problem) -> Bool`
- `jwt-payload(token) -> Result<Json, Error>`, `check-claims(claims, checks) -> Result<Unit, Error>`
- `random-token() -> Result<String, Error>`, `code-challenge(verifier) -> String`
