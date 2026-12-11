import { createHash } from 'node:crypto';

// The site's Content Security Policy, one per page. GitHub Pages sends no
// response headers, so the policy travels in a <meta> tag that the build's
// finish step stamps into every page (finish.mjs), and verify.mjs checks
// that each page carries exactly the policy its content requires.
//
// The policy is derived from what a page holds: everything loads from the
// site's own origin, and each inline script and style is allowed by the
// hash of its own content. A new inline script therefore needs nothing
// here, while markup that no build step wrote — an unescaped string that
// arrives with a <script>, an onclick, or a javascript: link — matches no
// hash and does not run. A new resource origin is a deliberate change:
// add it to the directives below.
//
// What a <meta> policy cannot do: frame-ancestors, report-uri, and sandbox
// are ignored there, so clickjacking protection would need response
// headers, which GitHub Pages does not offer.

// A CSP hash-source for one inline element's exact text.
const hashOf = text => `'sha256-${createHash('sha256').update(text).digest('base64')}'`;

// Inline <script> bodies: everything between a <script> without a src and
// its </script>. Script text is raw markup, so these are exactly the bytes
// the browser hashes.
export function inlineScripts(html) {
  return [...html.matchAll(/<script\b([^>]*)>([\s\S]*?)<\/script>/gi)]
    .filter(([, attributes]) => !/\ssrc\s*=/i.test(attributes))
    .map(([, , body]) => body);
}

export function inlineStyles(html) {
  return [...html.matchAll(/<style\b[^>]*>([\s\S]*?)<\/style>/gi)].map(([, body]) => body);
}

// Whether markup carries a style attribute. Script bodies are left out: a
// script may hold the text ` style="` inside a string of its own.
export function hasStyleAttributes(html) {
  return /\sstyle\s*=/i.test(html.replace(/<script\b[^>]*>[\s\S]*?<\/script>/gi, ''));
}

// The directive list for one page, in a fixed order. Every value is a
// literal except the hashes and the one style exception.
export function policyFor(html) {
  const scriptHashes = inlineScripts(html).map(hashOf);
  // A style attribute cannot be allowed by hash (that takes 'unsafe-hashes'
  // over each attribute's text), so a page that carries one — the design
  // system, shipped verbatim — allows inline style; every other page allows
  // inline <style> by hash and nothing else.
  const style = hasStyleAttributes(html)
    ? "style-src 'self' 'unsafe-inline'"
    : ["style-src 'self'", ...inlineStyles(html).map(hashOf)].join(' ');
  return [
    "default-src 'self'",
    `script-src 'self' 'wasm-unsafe-eval'${scriptHashes.length ? ` ${scriptHashes.join(' ')}` : ''}`,
    style,
    "img-src 'self'",
    "font-src 'self'",
    "connect-src 'self'",
    // the playground runs the engine in a worker built from a Blob URL
    "worker-src 'self' blob:",
    "object-src 'none'",
    "base-uri 'self'",
    "form-action 'self'",
    "frame-src 'none'",
  ].join('; ');
}

const STAMPED = /<meta\s+http-equiv="Content-Security-Policy"[^>]*>/i;

// stamp returns the page with its policy meta tag added. The tag goes right
// after the charset declaration: a policy governs only what follows it, and
// the charset declaration must stay inside the first 1024 bytes.
export function stamp(html) {
  if (STAMPED.test(html)) throw new Error('the page already carries a Content Security Policy');
  const tag = `<meta http-equiv="Content-Security-Policy" content="${policyFor(html)}">`;
  if (/<meta\s+charset\s*=[^>]*>/i.test(html)) return html.replace(/<meta\s+charset\s*=[^>]*>/i, found => found + tag);
  if (!/<head[^>]*>/i.test(html)) throw new Error('the page has no <head> to carry the Content Security Policy');
  return html.replace(/<head[^>]*>/i, found => found + tag);
}

// policyOf reads a stamped page's directives back, split by name.
export function policyOf(html) {
  const tag = html.match(/<meta\s+http-equiv="Content-Security-Policy"\s+content="([^"]*)"/i);
  if (!tag) return null;
  const directives = {};
  for (const part of tag[1].split(';')) {
    const [name, ...values] = part.trim().split(/\s+/);
    directives[name] = values;
  }
  return directives;
}
