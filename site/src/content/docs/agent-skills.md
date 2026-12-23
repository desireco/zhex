---
title: Agent skills
description: Install the Zhex agent skills so coding agents know the diagnostic, performance, and proof workflows.
section: Tools
order: 140
---

Zhex ships [Agent Skills](https://agentskills.io/specification) — compact `SKILL.md` guides an agent loads only when a task needs them. The skills live in the repository under `skills/` and follow the standard's `name` and `description` frontmatter, so any compatible agent can install and discover them.

## Install

Install the whole set with the Skills CLI:

```sh
npx skills add desireco/zhex
```

The CLI detects your agent and scope, or you can pick one skill or an agent explicitly:

```sh
npx skills add desireco/zhex --skill zhex-diagnostics
npx skills add desireco/zhex --skill zhex-performance
npx skills add desireco/zhex --skill zhex-laws
npx skills add desireco/zhex --all
```

From a checkout of this repository, the same CLI accepts the local path:

```sh
npx skills add .
```

## Included skills

- **`zhex-diagnostics`** — the repair guide for Zhex diagnostics: run `zhex run file.zhex --report=json`, fix what each report entry names, and look up the code's meaning and fix with `zhex errors <code>`; it also covers `--trace` for watching a run. The file is generated from the diagnostic catalog by `go generate ./internal/lang` — see [diagnostics and tracing](diagnostics.html) and the [source](https://github.com/desireco/zhex/blob/main/skills/diagnostics/SKILL.md).
- **`zhex-performance`** — the investigation and optimization workflow for slow, stuck, or allocation-heavy programs: heartbeat triage, static cost notes, `--profile`, pprof, trace counts, and `zhex bench`. See [profiling and benchmarking](performance.html) and the [source](https://github.com/desireco/zhex/blob/main/skills/performance/SKILL.md).

- **`zhex-laws`** — the Lean proof workflow for pure Zhex words, from writing predicates and exporting the goal to checking proofs and maintaining replay entries. See [Zhex Laws](laws.html) and the [source](https://github.com/desireco/zhex/blob/main/skills/laws/SKILL.md).

The site page only indexes the skills; the `SKILL.md` files are the source of truth, and the diagnostics skill regenerates from the catalog. More skills join the same installable set as they ship.
