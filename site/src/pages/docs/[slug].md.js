import { getCollection } from 'astro:content';

const sources = import.meta.glob('../../content/docs/*.md', { query: '?raw', import: 'default', eager: true });

export async function getStaticPaths() {
  return (await getCollection('docs')).map(entry => ({ params: { slug: entry.id } }));
}

// Every docs page is already markdown source: serve it verbatim beside its
// HTML page so agents can fetch one page instead of scraping HTML (#304).
export async function GET({ params }) {
  const source = sources[`../../content/docs/${params.slug}.md`];
  if (source === undefined) return new Response('Not found', { status: 404 });
  return new Response(source, { headers: { 'Content-Type': 'text/markdown; charset=utf-8' } });
}
