// The five example sections (#238), in hub order. `name` is the group the
// generator's manifest spells on each example (the Group field in data.json)
// and the site's three example pages filter by; `page` is the section's file
// under examples/; `intro` is its one sentence; `docs` names the docs page
// that covers the area. site/scripts/verify.mjs reads this list too.
export const sections = [
  { page: "language", name: "Language", intro: "Small programs for learning values, words, flows, records, choices, and error handling.", docs: "words-and-flows" },
  { page: "data", name: "Collections and data", intro: "Programs that build and reshape lists, maps, JSON, XML, and date values.", docs: "collections" },
  { page: "files", name: "Files and environment", intro: "Programs that read, write, and remove files, build paths, and read settings from the environment, and run other programs.", docs: "files" },
  { page: "modules", name: "Modules and documents", intro: "Programs split across sibling files that produce Markdown, HTML, EPUB, PDF, and diff output, and the tests for their modules.", docs: "modules" },
  { page: "algorithms", name: "Algorithms", intro: "Classic small problems, from FizzBuzz to Game of Life, solved with loops, recursion, and tables.", docs: "control-flow" },
];
