import assert from 'node:assert/strict';
import { readFile, readdir } from 'node:fs/promises';
import { sections } from '../src/examples.mjs';
import { hasStyleAttributes, inlineScripts, policyFor, policyOf } from './csp.mjs';
const read = file => readFile(`../_site/${file}`, 'utf8');
const data = JSON.parse(await readFile('data.json', 'utf8'));
// #238: the hub (examples.html), one page per section (examples/<area>.html),
// and one page per example (examples/<id>.html — the manifest id, so a module
// example's page nests). hrefs are absolute from the site's base, as the
// pages write them, so they resolve from any depth.
const BASE = '/zhex';
const hub = await read('examples.html');
// The example ids a piece of markup links to, in order, and one marked block
// of a page's markup.
const exampleIds = markup => [...markup.matchAll(new RegExp(`href="${BASE}/examples/([^"#]+)\\.html"`, 'g'))].map(match => match[1]);
const block = (page, open, close, label) => {
  const found = page.split(open)[1]?.split(close)[0];
  assert(found, `${label} is on the page`);
  return found;
};
const inSection = section => data.Examples.filter(e => e.Group === section.name).map(e => e.ID);
const shownSources = new Set(data.Examples.flatMap(e => [e.SourceURL, ...(e.Modules || []).map(m => m.URL)]));
// Tools that live beside the examples but need command-line arguments, so the
// site cannot execute them; Go tests run them instead of the build. The sse
// pair is two programs that need each other, a server and its client. The todo
// app also shows today's date, so its output changes.
const argTools = new Set(['filter.zhex', 'sse/client.zhex', 'sse/server.zhex']);
// Files under demos/ are demos-page material, not example-page cards: each
// one must be a demo manifest row (id naming the file) instead.
for (const file of await readdir('../examples', { recursive: true })) {
  if (!file.endsWith('.zhex') || argTools.has(file) || file.startsWith('todo/')) continue;
  if (file.startsWith('demos/')) assert(data.Demos.some(d => file === `demos/${d.ID}.zhex`), `${file} must be a demo manifest row`);
  else assert(shownSources.has(`examples/${file}`), `${file} must appear on an example page`);
}
// No page of the examples collapses anything: every source is visible
// without JavaScript, and the hub and the section pages show no source.
assert(!/<details\b/i.test(hub), 'examples must be visible without expanding');
assert(!/<pre\b/.test(hub), 'the hub shows no example source');
// Acceptance 1: the hub links to all five section pages and lists exactly
// each section's examples, so together the five lists hold every example once.
for (const section of sections) {
  const onHub = block(hub, `<section class="example-section" aria-labelledby="section-${section.page}">`, '</section>', `the ${section.name} block on the hub`);
  assert(onHub.includes(`href="${BASE}/examples/${section.page}.html"`), `the hub links to the ${section.name} section page`);
  assert.deepEqual(exampleIds(block(onHub, '<ul>', '</ul>', `the ${section.name} example list on the hub`)), inSection(section), `${section.name} lists exactly its examples on the hub`);
}
assert.deepEqual(sections.flatMap(inSection).sort(), data.Examples.map(e => e.ID).sort(), 'every example belongs to exactly one of the five sections');
assert(!data.Examples.some(e => sections.some(section => section.page === e.ID)), 'no example page shares its URL with a section page');
// Acceptance 2: each section page lists exactly its own examples, links to
// each and to the docs page for its area, and shows no source.
for (const section of sections) {
  const page = await read(`examples/${section.page}.html`);
  assert(!/<details\b/i.test(page) && !/<pre\b/.test(page), `${section.name} page shows no example source`);
  assert.deepEqual(exampleIds(block(page, '<div class="feature-list example-list">', '</div>', `the ${section.name} example list`)), inSection(section), `${section.name} page lists exactly its own examples`);
  assert(page.includes(`href="${BASE}/docs/${section.docs}.html"`), `${section.name} page links to its docs page`);
}
// Text is compared after decoding character references, so how Astro escapes
// a text node stays out of the contract.
const entities = { '&#38;': '&', '&amp;': '&', '&#60;': '<', '&lt;': '<', '&#62;': '>', '&gt;': '>', '&#34;': '"', '&quot;': '"', '&#39;': "'", '&apos;': "'" };
const decode = text => text.replace(/&(?:#38|amp|#60|lt|#62|gt|#34|quot|#39|apos);/g, entity => entities[entity]);
// Acceptance 3: each example page is its card whole — anchor, command,
// source, module sources, Run, sample input, output, playground, downloads —
// and previous and next stay inside its section.
for (const example of data.Examples) {
  const page = await read(`examples/${example.ID}.html`);
  assert.equal(await read(example.SourceURL), example.Source, `${example.ID} download`);
  for (const module of example.Modules || []) {
    assert.equal(await read(module.URL), module.Source, `${module.URL} download`);
    assert(page.includes(module.Highlighted), `${module.URL} source`);
    assert(page.includes(`href="${BASE}/${module.URL}" download`), `${module.URL} download link`);
  }
  assert(!/<details\b/i.test(page), `${example.ID} source is visible without expanding`);
  assert.equal(decode(page.match(/<h1 id="example-title">([^<]*)<\/h1>/)?.[1]), example.Title, `${example.ID} page heading`);
  assert(page.includes(`id="${example.ID}"`), `${example.ID} anchor`);
  assert(page.includes(example.Command), `${example.ID} command`);
  assert(page.includes(example.Highlighted), `${example.ID} highlighted source`);
  // The run panel sits exactly on the compiled examples and fetches its
  // artifact from the site's base: a page-relative URL would resolve one
  // level too deep on a nested page, and no link check looks at data-wasm.
  assert.equal((page.match(/class="run-panel"/g) || []).length, example.Wasm ? 1 : 0, `${example.ID} run panel`);
  if (example.Wasm) assert(page.includes(`data-wasm="${BASE}/${example.Wasm}"`), `${example.ID} artifact URL`);
  assert.equal(page.includes('class="wasm-note"'), Boolean(example.WasmNote), `${example.ID} fence note`);
  assert(page.includes(`href="${BASE}/playground.html?example=${example.ID}"`), `${example.ID} links to the playground`);
  assert(page.includes(`href="${BASE}/${example.SourceURL}" download`), `${example.ID} download link`);
  const output = page.match(/<h2>Output<\/h2>\s*<pre[^>]*><samp([^>]*)>([^<]*)<\/samp>/);
  assert(output && decode(output[2]) === example.Output, `${example.ID} output`);
  assert.equal(output[1].includes('data-run-output'), Boolean(example.Wasm), `${example.ID} live output region`);
  if (!example.Wasm && example.Input) assert.equal(decode(page.match(/<h2>Sample input<\/h2>\s*<pre><samp>([^<]*)<\/samp>/)?.[1]), example.Input, `${example.ID} sample input`);
  const section = sections.find(s => s.name === example.Group);
  const siblings = inSection(section);
  const at = siblings.indexOf(example.ID);
  assert.equal(page.includes('rel="prev"'), at > 0, `${example.ID} previous link presence`);
  assert.equal(page.includes('rel="next"'), at < siblings.length - 1, `${example.ID} next link presence`);
  if (at > 0) assert(page.includes(`rel="prev" href="${BASE}/examples/${siblings[at - 1]}.html"`), `${example.ID} previous link`);
  if (at < siblings.length - 1) assert(page.includes(`rel="next" href="${BASE}/examples/${siblings[at + 1]}.html"`), `${example.ID} next link`);
  assert(page.includes(`href="${BASE}/examples.html"`) && page.includes(`href="${BASE}/examples/${section.page}.html"`), `${example.ID} links back to its section and to the hub`);
}
// Cache bookkeeping is not a site asset: the engine recipe's hash marker used
// to sit in site/public/, which Astro copies verbatim into _site.
assert(!(await readdir('../_site')).includes('.engine-hash'), 'the engine cache marker does not ship');
const errors = await read('errors.html');
for (const entry of data.Catalog) assert(errors.includes(`id="${entry.Code}"`), `${entry.Code} anchor`);
// #120: the docs landing retired — docs.html is a redirect to TL;DR.
const docs = await read('docs.html');
assert(docs.includes('http-equiv="refresh"') && docs.includes('docs/tldr.html'), 'docs.html redirects to TL;DR');
assert(!docs.includes('<h1>Docs</h1>'), 'no landing content on docs.html');
const home = await read('index.html');
assert(!home.includes('examples.html#'), 'the home page has no link to a former card anchor');
const header = home.split('</header>')[0];
assert(header.includes('/zhex/docs/tldr.html'), 'main navigation links to Docs');
assert(!header.includes('Get started'), 'main navigation has one documentation entry');
// #238: Demos sits under Examples and the Playground is a work in progress, so
// neither is in the main navigation and the footer links the playground. Every
// page built from the base layout is checked — all but the design system,
// which has its own header, and the docs redirect, which has none.
for (const file of (await readdir('../_site', { recursive: true })).filter(file => file.endsWith('.html'))) {
  if (file === 'design/design-system.html' || file === 'docs.html') continue;
  const page = await read(file);
  const nav = block(page, '<nav aria-label="Main navigation">', '</nav>', `${file} main navigation`);
  assert(!nav.includes('demos.html') && !nav.includes('playground.html'), `${file} main navigation has neither Demos nor Playground`);
  assert(block(page, '<nav class="footer-links" aria-label="Footer navigation">', '</nav>', `${file} footer navigation`).includes(`${BASE}/playground.html`), `${file} footer links to the playground`);
}
// Every page leaves with its Content Security Policy, and each page's is
// exactly what its content requires (csp.mjs derives it at build time). The
// literal directives are pinned here, so the policy cannot loosen
// unnoticed: same-origin only, no wildcard, no script allowed wholesale,
// WebAssembly compilation named, and nothing else besides content hashes.
const isHash = value => /^'sha256-[A-Za-z0-9+/]{43}='$/.test(value);
const pinned = {
  'default-src': ["'self'"],
  'img-src': ["'self'"],
  'font-src': ["'self'"],
  'connect-src': ["'self'"],
  'worker-src': ["'self'", 'blob:'],
  'object-src': ["'none'"],
  'base-uri': ["'self'"],
  'form-action': ["'self'"],
  'frame-src': ["'none'"],
};
const expectedOrder = ['default-src', 'script-src', 'style-src', ...Object.keys(pinned).slice(1)];
for (const file of (await readdir('../_site', { recursive: true })).filter(file => file.endsWith('.html'))) {
  const page = await read(file);
  const directives = policyOf(page);
  assert(directives, `${file} carries a Content Security Policy`);
  assert.equal((page.match(/http-equiv="Content-Security-Policy"/g) || []).length, 1, `${file} carries one policy`);
  assert.equal(page.match(/<meta http-equiv="Content-Security-Policy" content="([^"]*)">/)[1], policyFor(page), `${file} policy is the one its inline scripts and styles require`);
  assert.deepEqual(Object.keys(directives), expectedOrder, `${file} has the expected directives`);
  for (const [name, values] of Object.entries(pinned)) assert.deepEqual(directives[name], values, `${file} ${name} is exactly ${values.join(' ')}`);
  const script = directives['script-src'];
  assert.deepEqual(script.slice(0, 2), ["'self'", "'wasm-unsafe-eval'"], `${file} script-src is self plus WebAssembly`);
  assert(script.slice(2).every(isHash), `${file} script-src adds content hashes only`);
  assert.equal(script.length - 2, inlineScripts(page).length, `${file} allows every inline script by hash`);
  const style = directives['style-src'];
  assert.deepEqual(style.slice(0, 1), ["'self'"], `${file} style-src is self`);
  if (style.includes("'unsafe-inline'")) assert(style.length === 2 && hasStyleAttributes(page), `${file} allows inline style only for its style attributes`);
  else assert(style.slice(1).every(isHash), `${file} style-src adds content hashes only`);
  // The policy must precede everything it governs.
  const firstGoverned = page.search(/<(?:script|style|link)\b/i);
  if (firstGoverned !== -1) assert(page.indexOf('http-equiv="Content-Security-Policy"') < firstGoverned, `${file} policy comes before its first script, style, or stylesheet`);
}
assert(home.includes('id="start"'), 'legacy home quickstart anchor');
const gettingStarted = await read('docs/getting-started.html');
assert(gettingStarted.includes('docs-nav-mobile') && gettingStarted.includes('<details'), 'mobile documentation disclosure');
assert(gettingStarted.includes('aria-current="page"'), 'current documentation topic');
for (const id of ['build-and-run', 'read-the-program', 'try-the-repl', 'where-to-go-next']) assert(gettingStarted.includes(`id="${id}"`), `${id} legacy tutorial anchor`);
for (const filename of ['index.html', 'roadmap.html', 'changelog.html', 'manifesto.html', 'demos.html', 'advent-of-code.html', 'playground.html', 'llms.txt', 'llms-index.txt', 'design/design-system.html']) assert(await read(filename));
for (const file of ['index.html', 'roadmap.html', 'manifesto.html', 'examples.html', 'demos.html', 'advent-of-code.html', 'playground.html', 'errors.html', ...sections.map(s => `examples/${s.page}.html`), ...data.Examples.map(e => `examples/${e.ID}.html`)]) assert((await read(file)).includes('class="accent-rule"'), `${file} header accent rule`);
// #115: the demos page carries the demo players, and the examples hub
// points to it from its Demos block instead of holding the section itself.
const demos = await read('demos.html');
assert(demos.includes('class="demo-player"'), 'demos page carries the demo players');
// #238: Demos sits under Examples — the hub lists it as one block linking to
// the page, the page's trail leads back to the hub, and the main navigation
// highlights Examples there.
assert(block(hub, '<section class="example-section" aria-labelledby="section-demos">', '</section>', 'the Demos block on the hub').includes('href="demos.html"'), 'the hub links to the demos page');
const demosTrail = block(demos, '<p class="eyebrow">', '</p>', 'the demos page trail');
assert(demosTrail.includes(`<a href="${BASE}/examples.html">Examples</a>`), 'the demos page trail links back to the hub');
assert(demosTrail.includes(`<a href="${BASE}/demos.html">Demos</a>`), 'the demos page trail names the demos page');
assert(block(demos, '<nav aria-label="Main navigation">', '</nav>', 'demos main navigation').includes(`<a href="${BASE}/examples.html" aria-current="page">`), 'the demos page highlights Examples in the main navigation');
assert(!hub.includes('demo-player'), 'the demo players moved off the examples page');
// Acceptance 4: no page links to a former card anchor on the hub any more;
// each such link names the example's own page instead.
assert(!hub.includes('examples.html#'), 'the hub links to example pages, not to card anchors');
for (const file of await (await import('node:fs/promises')).readdir('../_site/docs')) {
  if (!file.endsWith('.html')) continue;
  const page = await read(`docs/${file}`);
  assert(!page.includes('examples.html#'), `${file} has no link to a former card anchor`);
  assert.equal((page.match(/<h1(?:\s|>)/g) || []).length, 1, `${file} must have one page heading`);
  assert(page.includes('class="accent-rule"'), `${file} header accent rule`);
}
// #304: every docs page is also served verbatim as markdown beside its HTML
// page, and the generated index-only LLMS variant lists every page with its
// title, one-line description, and markdown link.
const llmsIndex = await read('llms-index.txt');
const frontmatter = source => {
  const match = source.match(/^---\n([\s\S]*?)\n---\n/);
  assert(match, 'docs page carries frontmatter');
  const field = name => {
    const line = match[1].split('\n').find(l => l.startsWith(`${name}:`));
    assert(line, `docs page frontmatter has ${name}`);
    return line.slice(name.length + 1).trim().replace(/^"([\s\S]*)"$/, '$1');
  };
  return { title: field('title'), description: field('description') };
};
for (const file of (await readdir('../_site/docs')).filter(f => f.endsWith('.html'))) {
  const slug = file.slice(0, -5);
  const source = await readFile(`../site/src/content/docs/${slug}.md`, 'utf8');
  assert.equal(await read(`docs/${slug}.md`), source, `docs/${slug}.md is the markdown source`);
  const { title, description } = frontmatter(source);
  const line = `- [${title}](https://desireco.github.io${BASE}/docs/${slug}.md): ${description}`;
  assert(llmsIndex.includes(line), `llms-index.txt lists ${slug} with its title, description, and markdown link`);
}
// #305: the agent-skills page advertises the install command and links each
// canonical skill source without duplicating it.
const agentSkills = await read('docs/agent-skills.html');
for (const marker of ['npx skills add desireco/zhex', 'zhex-diagnostics', 'zhex-performance', 'zhex-laws', 'skills/diagnostics/SKILL.md', 'skills/performance/SKILL.md', 'skills/laws/SKILL.md']) {
  assert(agentSkills.includes(marker), `agent-skills page carries ${marker}`);
}
const search = JSON.parse(await read('search-index.json'));
const docPages = (await readdir('../_site/docs')).filter(f => f.endsWith('.html'));
assert.equal(search.length, docPages.length, 'search index covers every docs page');
for (const entry of search) {
  assert(docPages.includes(`${entry.slug}.html`), `search index entry ${entry.slug} matches a docs page`);
  assert(entry.title && entry.section && entry.url.endsWith(`docs/${entry.slug}.html`), `${entry.slug} search fields`);
  assert(entry.text.length > 100, `${entry.slug} search body text`);
  const page = await read(`docs/${entry.slug}.html`);
  assert(page.includes('docs-search-input'), `${entry.slug} sidebar search box`);
  for (const [slug] of entry.headings) assert(page.includes(`id="${slug}"`), `${entry.slug} search heading anchor ${slug}`);
}
const roadmap = await read('roadmap.html');
for (const cssClass of ['roadmap-section done', 'roadmap-section next']) assert(roadmap.includes(cssClass), `${cssClass} styling`);
// #248: Advent of Code splits into a hub (year tabs + door grids, no teaser
// year), per-year pages (advent-of-code/<year>.html), and per-day pages
// (advent-of-code/<year>/day<dd>.html) with the run panel and code open.
const padDay = (n) => String(n).padStart(2, '0');
const aoc = await read('advent-of-code.html');
assert.equal((aoc.match(/class="aoc-door"/g) || []).length, data.Aoc.length, 'one door per AoC day on hub');
assert(!aoc.includes('Starts December 1'), 'no future teaser tab on AoC hub');
assert(aoc.includes('aria-selected="true"') && aoc.includes('aria-selected="false"'), 'year tabs render selected and unselected');
if (data.Aoc.some((day) => day.Status === 'empty')) assert(aoc.includes('Not solved yet'), 'honest empty status label');
assert(!aoc.includes('class="program-code aoc-code"'), 'AoC hub links to day pages instead of inlining code');
const years = [...new Set(data.Aoc.map(day => day.Year))];
assert(aoc.includes(`Years: ${years.join(", ")}`), 'AoC hub eyebrow names the years from the data');
const futureYear = years[years.length - 1] + 1;
assert(!aoc.includes(`id="aoc-tab-${futureYear}"`), `no future ${futureYear} teaser tab`);
for (const year of years) {
  assert(aoc.includes(`id="aoc-tab-${year}"`) && aoc.includes(`id="aoc-panel-${year}"`), `year ${year} tab and panel render`);
  assert.equal((aoc.match(new RegExp(`aria-label="${year} doors"`, "g")) || []).length, 1, `year ${year} calendar renders`);
  assert(aoc.includes(`advent-of-code/${year}.html`), `hub links to ${year} page`);
  const yearPage = await read(`advent-of-code/${year}.html`);
  const yearDays = data.Aoc.filter(d => d.Year === year);
  assert.equal((yearPage.match(/class="aoc-door"/g) || []).length, yearDays.length, `${year} page has one door per day`);
  assert(yearPage.includes('advent-of-code.html'), `${year} page links back to AoC hub`);
}
const codeDays = data.Aoc.filter(d => d.Status === 'part1' || d.Status === 'solved');
assert(codeDays.length > 0, 'the archive has doors with code');
for (const day of data.Aoc) {
  const rel = `advent-of-code/${day.Year}/day${padDay(day.Day)}.html`;
  assert(aoc.includes(rel), `AoC hub links to ${rel}`);
  const dayPage = await read(rel);
  assert(dayPage.includes(day.OfficialURL), `${rel} links to adventofcode.com`);
  assert(dayPage.includes('advent-of-code.html') && dayPage.includes(`advent-of-code/${day.Year}.html`), `${rel} breadcrumbs`);
  if (day.Wasm) assert(dayPage.includes('class="run-panel aoc-run-panel"') && dayPage.includes(day.Wasm), `${rel} mounts run panel`);
  else assert(!dayPage.includes('class="run-panel aoc-run-panel"'), `${rel} omits run panel when not wasm-backed`);
  if (day.WasmNote) assert(dayPage.includes('Not compiled to WebAssembly yet'), `${rel} carries wasm fence note`);
  if (day.Status === 'part1' || day.Status === 'solved') {
    assert(day.Code, `aoc ${day.Year} day ${day.Day} carries source`);
    assert(dayPage.includes('class="program-code aoc-code"'), `${rel} renders labeled code block`);
    if (day.TestCode) {
      assert(day.TestFile && dayPage.includes(day.TestFile), `${rel} renders companion test file ${day.TestFile}`);
    }
  }
}
// #88: the playground page carries the cover, the two modes, and the tour;
// every example page links into it by id (checked in the example loop above).
const playground = await read('playground.html');
for (const example of data.Examples) {
  // The index rides in as escaped JSON inside the define:vars script, so the
  // bare id is the stable marker.
  assert(playground.includes(example.ID), `${example.ID} is in the playground's example index`);
}
for (const marker of ['pg-cover', 'Open playground', 'Loading Zhex…', 'role="tablist"', 'Run the tour', 'Program input', 'Copy link']) {
  assert(playground.includes(marker), `playground carries ${marker}`);
}
assert(playground.includes('reports end-of-file'), 'playground documents the stdin boundary honestly');
// #238: the playground is a work in progress; its intro says so, above the cover.
assert(block(playground, '<section class="page-intro playground-intro">', '</section>', 'the playground intro').includes('Work in progress — the playground is not ready yet.'), 'the playground page carries its work-in-progress note');
const nav = home.split('</header>')[0];
assert(nav.includes('advent-of-code.html'), 'main navigation links to the AoC page');
