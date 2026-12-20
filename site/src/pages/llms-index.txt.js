import { getCollection } from 'astro:content';

// Index-only companion to the full-content site/llms.txt (#304): titles,
// one-line descriptions, and per-page markdown links, generated from the docs
// collection on every build so it can never go stale.
export async function GET() {
  const entries = (await getCollection('docs')).sort((a, b) => a.data.order - b.data.order);
  const base = import.meta.env.BASE_URL.replace(/\/$/, '');
  const origin = 'https://desireco.github.io';
  const sections = new Map();
  for (const entry of entries) {
    const lines = sections.get(entry.data.section) ?? [];
    lines.push(`- [${entry.data.title}](${origin}${base}/docs/${entry.id}.md): ${entry.data.description}`);
    sections.set(entry.data.section, lines);
  }
  let text = '# Zhex documentation index\n\n'
    + '> Titles, one-line descriptions, and links for every documentation page. Each page is served as raw markdown at its `.md` URL; the complete inventory is in [llms.txt]('
    + `${origin}${base}/llms.txt).\n`;
  for (const [section, lines] of sections) {
    text += `\n## ${section}\n\n${lines.join('\n')}\n`;
  }
  return new Response(text, { headers: { 'Content-Type': 'text/plain; charset=utf-8' } });
}
