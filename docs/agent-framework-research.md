# Agent framework research

How existing agent frameworks are built, and what Zhex Agents takes from them. Written for [#273](https://github.com/desireco/zhex/issues/273). Read from primary sources on 2026-12-08; each claim links the page that owns it. Conclusions are marked **judgment**.

The owner's rule for this work: take what serves a simple, effective framework and copy no one.

The brainstorm paused on 2026-12-08 and continues on #278. The three compiler defects found along the way are #274, #276, and #277; all three are fixed, and what each compile target carries was re-measured on 2026-12-11 under "What an agent needs from the language". Two more findings from that day are #284 and #285.

## How this was read

Five research passes read the official documentation and source of each framework. The passages quoted below from these pages were then re-opened and confirmed by hand: the Vercel AI SDK [overview](https://ai-sdk.dev/docs/agents/overview) and [loop control](https://ai-sdk.dev/docs/agents/loop-control) pages, the OpenAI Agents SDK [running agents](https://openai.github.io/openai-agents-python/running_agents/) page, the Eve [README](https://github.com/vercel/eve), [site](https://eve.dev), and [execution model](https://eve.dev/docs/concepts/execution-model-and-durability.md) page, the [Agent Skills specification](https://agentskills.io/specification), the smolagents [agents reference](https://huggingface.co/docs/smolagents/reference/agents), the [Claude Code headless](https://code.claude.com/docs/en/headless) page, and the Jido [README](https://jido.hexdocs.pm/readme.html), [mental model](https://github.com/agentjido/jido/blob/main/guides/start-here/jido-mental-model.md), [turns](https://github.com/agentjido/jido/blob/main/guides/agents/turns-state-and-replies.md), and [durability model](https://github.com/agentjido/jido/blob/main/guides/durability/durability-model.md) guides. Every other claim is reported by a research pass with the page that owns it, and was not re-opened.

## The core every framework shares

1. **A tool is four things: a name, a description, an input schema, and a function.** Vercel: `tool({ description, inputSchema, execute })`. Eve: `defineTool({ description, inputSchema, execute })`. OpenAI: "The schema for the function inputs is automatically created from the function's arguments" ([tools](https://openai.github.io/openai-agents-python/tools/)). PydanticAI: "All parameters except `RunContext` are used to build the schema for that tool call" ([agents](https://ai.pydantic.dev/agents/)). The [MCP specification](https://modelcontextprotocol.io/specification/2025-06-18/server/tools) names the same three fields: `name`, `description`, `inputSchema`.
2. **The framework owns the loop.** OpenAI: "If the LLM produces tool calls, we run those tool calls, append the results, and re-run the loop." Vercel: "The ToolLoopAgent handles the loop, context management, and stopping conditions." smolagents: "the agent thinks, acts, and observes the result." Eve calls it the [default harness](https://eve.dev/docs/concepts/default-harness.md). In Jido a step is "one evaluation of one Signal against one Agent instance", which "needs no process" ([turns](https://github.com/agentjido/jido/blob/main/guides/agents/turns-state-and-replies.md)). LangGraph is the exception that shows the cost: its [quickstart](https://docs.langchain.com/oss/python/langgraph/quickstart) makes you write the model node, the tool node, and the route between them.
3. **There is a step limit, and when there is one it lands near twenty.** Vercel: "By default, `ToolLoopAgent` stops after 20 steps using `isStepCount(20)`", as "a safety measure to prevent runaway loops that could result in excessive API calls and costs." smolagents: `max_steps`, "default `20`". CrewAI: `max_iter`, default 20 ([docs](https://docs.crewai.com)). OpenAI: 10 (`DEFAULT_MAX_TURNS` in [run_config.py](https://github.com/openai/openai-agents-python/blob/main/src/agents/run_config.py)). Mastra: 5 ([agents](https://mastra.ai/docs/agents/overview)). PydanticAI, the Claude Agent SDK, and Eve have no step count; Eve limits a session by a token budget and an idle timeout instead ([agent config](https://eve.dev/docs/agent-config.md)).
4. **The history is plain data the caller saves and passes back.** OpenAI: `result.to_input_list()` ([sessions](https://openai.github.io/openai-agents-python/sessions/)). PydanticAI: `message_history=result.new_messages()`, with a `TypeAdapter` to serialize it ([agents](https://ai.pydantic.dev/agents/)). Vercel: `responseMessages` appended and passed back as `messages` ([building agents](https://ai-sdk.dev/docs/agents/building-agents)). The Claude Agent SDK is the exception: "The SDK writes it to disk automatically" as JSONL files ([sessions](https://code.claude.com/docs/en/agent-sdk/sessions)).
5. **A failing tool is told to the model, not raised.** Eve: "the model gets the error" and "eve never retries a tool itself" ([tools](https://eve.dev/docs/tools.md)). smolagents reads "observations or errors" back into the model's messages. Jido: "A tool that returns an error does not fail the request" ([tool calls](https://github.com/agentjido/jido/blob/main/guides/ai/tool-calls-and-results.md)). OpenAI: `default_tool_error_function`, "which tells the LLM an error occurred" ([tools](https://openai.github.io/openai-agents-python/tools/)). Vercel adds the error as `tool-error` content ([tools](https://ai-sdk.dev/docs/ai-sdk-core/tools-and-tool-calling)). PydanticAI is the counter-design: `ModelRetry` goes to the model, and "any other exception propagates out of the agent run" ([docs](https://ai.pydantic.dev)).
6. **One system prompt.** OpenAI `instructions`, PydanticAI `system_prompt`, smolagents `instructions`, and in Eve the one required file: `instructions.md`, "the always-on system prompt".

## Vercel Eve

The closest existing design to the owner's sketch: "a filesystem-first framework for durable AI agents", by Vercel, Apache-2.0.

- **Three words carry the model.** A *session* is "the whole conversation or task". A *turn* is "one user message and all the work it triggers". A *step* is "a saved checkpoint inside a turn".
- **It saves after every step.** "The workflow runs each turn and saves progress at step boundaries." After a crash "the run picks up from the last completed step rather than replaying the whole turn", and "completed steps never re-run".
- **The authoring side is plain files.** "The filesystem is the authoring interface." Only `instructions.md` is required; `tools/`, `skills/`, `subagents/`, `channels/`, and `schedules/` are optional, and every name comes from a file name ([agent files](https://eve.dev/docs/reference/agent-files.md)).
- **Skills follow the open standard**, with each skill's name and description listed in the system prompt and the body loaded on demand ([skills](https://eve.dev/docs/skills.md)).
- **Durability rides a workflow engine.** Sessions run as workflows over an event store; `defineState` gives "a typed, named slot of per-session memory" ([state](https://eve.dev/docs/concepts/state.md)).
- **The agent lives in a running server** with channels and schedules; "schedules fire only while the `eve start` Node server process runs" ([schedules](https://eve.dev/docs/schedules.md)).
- **It has no queue or task list**, and no explicit start step; `turnPolicy` only orders overlapping messages within one session ([channels](https://eve.dev/docs/channels.md)).

**judgment** — What needs a server: the HTTP host, the channel connections, the schedules, the workflow runtime, and the stream leases. What is plain files plus short runs: the folder of named files, `instructions.md`, skills, tools, the per-session state slot, memory as a file, and the session, turn, and step vocabulary with a save after each step.

## What the multi-agent frameworks add

- **[LangGraph](https://docs.langchain.com/oss/python/langgraph/overview)**: a graph of nodes with a checkpointer that saves the whole graph state at every step under a `thread_id`, plus `interrupt` and resume, replay, and fork ([persistence](https://docs.langchain.com/oss/python/langgraph/persistence)). Its smallest agent is about a hundred lines of graph plumbing ([quickstart](https://docs.langchain.com/oss/python/langgraph/quickstart)).
- **[Google ADK](https://adk.dev)**: an agent is one required `root_agent` definition; sessions hold events and a state scratchpad, with separate memory and artifact services ([sessions](https://adk.dev/sessions), [memory](https://adk.dev/sessions/memory)).
- **[CrewAI](https://docs.crewai.com)**: agents with a role, a goal, and a backstory, grouped into crews that run a task list; flows add persisted, event-driven workflows.
- **[AutoGen](https://microsoft.github.io/autogen)** and its continuation [AG2](https://docs.ag2.ai)**:** teams with composable stop conditions; the AutoGen docs state the project "has been archived and is no longer actively maintained by Microsoft".
- **[smolagents](https://github.com/huggingface/smolagents)**: a `CodeAgent` whose actions are Python code, and `managed_agents`, which make another agent callable as a tool.
- **[Mastra](https://mastra.ai/docs/agents/overview)**: agents for open-ended loops beside workflows for fixed procedures, and a memory split into recent messages, working memory, and recall.

**judgment** — None of this is needed for one agent with tools. Two ideas are cheap enough to keep in mind: smolagents' "another agent is a tool", and LangGraph's rule of saving the whole state at every step under one id.

## Elixir

**[Jido](https://jido.hexdocs.pm/readme.html)** is "an autonomous agent framework for Elixir, built for workflows and multi-agent systems" (Apache-2.0). Of everything read, its model resembles the owner's sketch most, and it splits exactly where a language without processes needs the split.

- **The core is pure data.** "At the core, Jido agents are immutable data structures with a single command function." One step takes an agent and a signal and returns the next agent plus directives, and it "needs no process" ([turns](https://github.com/agentjido/jido/blob/main/guides/agents/turns-state-and-replies.md)).
- **Directives are effects returned as data**, for a runtime to perform later: `Emit`, `Spawn`, `SpawnAgent`, `Schedule`, `Stop`, and others. The README contrasts raw OTP, where a process exiting means completion, with completion by state.
- **The running layer is one process per agent**, holding "a queue, a committed state, a state version, and Directive delivery" ([mental model](https://github.com/agentjido/jido/blob/main/guides/start-here/jido-mental-model.md)). A signal enters "the AgentServer queue", takes "the first matching route on the Agent", and the turn ends with "commit" and then "perform the Directives".
- **A failed turn changes nothing.** "A failure at any step leaves the source value alone." The guide is honest about the limit: "An Action runs ordinary application code, so an HTTP call or a database write it made before the failure stays done." Its advice: "Use a Directive for work that must wait for commit" ([turns](https://github.com/agentjido/jido/blob/main/guides/agents/turns-state-and-replies.md)).
- **Durability is one record per agent**: an agent checkpoint, a revision that orders writes, and a turn receipt that lets a run resume "at the last confirmed step". Jido "does not save" queued signals and "has no recovery scanner": the application decides which agents to start ([durability model](https://github.com/agentjido/jido/blob/main/guides/durability/durability-model.md)).
- **Memory** is a shared "blackboard" with revision-checked writes, plus a separate long-term memory package. **Skills** are `SKILL.md` files served through one `load_skill` tool ([blackboard](https://github.com/agentjido/jido/blob/main/guides/built-in-plugins/shared-blackboard.md), [tools and skills](https://github.com/agentjido/jido/blob/main/guides/ai/tools-skills-and-toolsets.livemd)).

**judgment** — Jido's pure layer, its directives, and its record-keeping carry over to Zhex unchanged. Only the process layer has to be re-invented, and Jido's own recovery model shows how: nothing runs between turns, and the application loads an agent, runs its turns, and saves. Its deep runtime (pods, partitions, activation supervisors, hibernate and thaw) is optional machinery around "a record with a queue".

### Jido, explored

The owner asked to look at Jido as a source of inspiration. Its nouns, each in its own words, next to the plain-data form they would take in Zhex:

| Jido's word | In its own words | As plain data in Zhex | In the owner's sketch |
| --- | --- | --- | --- |
| Agent | "A definition with an `id` and complete `state`. It is an immutable value." | a record saved in the agent's folder | saving its state |
| Signal | "An event envelope with a `type`, a `source`, and `data`." | a line in the queue file: a kind, who asked, the text | the queue of queries and tasks |
| Turn | "One evaluation of one Signal against one Agent instance." | one step: take the first item, ask the model, apply the reply | doing the work |
| Action | "One named unit of work with a validated input and output." | a tool: a record with a name, a description, a schema, and a function | tools |
| Directive | "A request for an effect, returned as data." | a list of effects that a step hands back | not in the sketch |
| AgentServer | "The process that holds one committed Agent and runs its Turns one at a time." | one run of the program: load, do the turns, save | durable; listening |
| Record | "keeps one record for each Agent": a checkpoint, a revision, a turn receipt | the files in the folder | saving its state |
| Blackboard | shared memory with revision-checked writes | one notes file | memory |
| Skill | a `SKILL.md` file, served through one `load_skill` tool | a skills folder, read the way the standard says | skills |

Three rules of Jido are worth taking as they are:

1. **A turn is a function.** "It needs no process. It does not dispatch Directives, save state, resume work, or deduplicate input."
2. **Effects wait for the commit.** "Use a Directive for work that must wait for commit."
3. **Recovery is explicit.** "Jido has no recovery scanner", and "recovery never falls back to fresh state" ([durability model](https://github.com/agentjido/jido/blob/main/guides/durability/durability-model.md)).

**judgment** — Where each goes further than the other. The owner's sketch and the test programs go further on one point: Jido "does not save caller handles, queued Signals, process state, timers", so a crash can lose what was waiting, while in the test program the queue is the saved state. Jido goes further on three: the next state is checked against its schema at every turn, a checkpoint carries "fingerprints of the code it references" and activation stops when the code has changed, and a turn can end in a handoff to another agent.

A Jido turn has seven steps: check the input, prepare plugins, select one route, run the handler, project the output, reduce plugins, and validate the candidate. "The first failure stops it." **judgment** — a first Zhex version needs three of them: check the input, run the handler (the model chooses the tool instead of a route), and validate the result.

The rest of the Elixir ecosystem, as reported by the research pass:

- **[ReqLLM](https://github.com/agentjido/req_llm)**: "a Req- and Finch-backed package to call LLM APIs that standardizes requests and responses across providers", with "Vercel AI SDK-inspired functions" such as `generate_text/3`. It is a client with no loop.
- **[Legion](https://github.com/software-mansion/legion)**: the agent reads the tools' source, writes a Lua script, and runs it sandboxed, so "one step can loop and branch over your data instead of making an LLM round trip per tool call".
- **[LangChain for Elixir](https://github.com/brainlid/langchain)** is the most established. A dozen smaller libraries exist (exagent, openai_agents, helmsman, nous, and others), each read only through its hex.pm description.
- **Gleam**, one of Zhex's roots, has young packages: [glean](https://hex.pm/packages/glean) v0.3.0, "a Gleam framework for building AI agents — type-safe, multi-provider, with tool calling, streaming, and simulation testing", and [llm_wire](https://hex.pm/packages/llm_wire). **Roc** has none; [roc-ai](https://github.com/imclerran/roc-ai) is a client library.
- Two names in the research brief were not found: the pass found no primary source for a "Req.Agent" or a "Picos" library as of 2026-12-08, so neither is described here.

## Skills, memory, and queues

- **Skills have an open standard.** "A skill is a directory containing, at minimum, a `SKILL.md` file" with two required fields, `name` and `description`. Only those two are loaded at startup, "the full `SKILL.md` body is loaded when the skill is activated", and resources load only when required ([specification](https://agentskills.io/specification)). Claude, OpenAI Codex, and Microsoft's Agent Framework all read it ([Claude](https://platform.claude.com/docs/en/agents-and-tools/agent-skills/overview), [Codex](https://developers.openai.com/plugins/build/skills), [Microsoft](https://learn.microsoft.com/en-us/agent-framework/agents/skills)).
- **The simplest memory that works is a folder of notes** the model reads and edits with ordinary file tools; that is Claude's memory tool ([memory tool](https://platform.claude.com/docs/en/agents-and-tools/tool-use/memory-tool)). Eve's file provider keeps "one bounded document per scope" ([memory](https://eve.dev/docs/memory.md)). Extraction pipelines such as [Mem0](https://docs.mem0.ai/overview) and ADK's memory bank are a different, heavier product.
- **Durable means state in storage plus resume from it**, everywhere: Claude's transcripts, OpenAI's `RunState` snapshots ([human in the loop](https://openai.github.io/openai-agents-python/human_in_the_loop/)), LangGraph's checkpoints, and Temporal's event history and replay ([durable execution](https://docs.temporal.io/durable-execution)). None of them is a process that must stay alive.
- **One task list with a status field is the established minimum.** Codex's `update_plan` keeps steps that are pending, in progress, or completed ([guide](https://developers.openai.com/cookbook/examples/gpt-5/codex_prompting_guide)). Two-level designs exist only where two systems meet: Jido runs each signal from its server's queue through a route and commits the result as one turn, and the [A2A protocol](https://a2a-protocol.org/latest/topics/life-of-a-task/) turns a message into a task.

## Standard Agent Specification

The [Standard Agent Specification](https://standardagentspec.org/) (v0.2.0, MIT) is "an open-source standard for creating portable, composable, domain-specific agents." Its first principle is the shape this research keeps arriving at: "Agents are _deterministic_ software that harnesses the non-deterministic results produced by models in pursuit of a desired objective." Read in full on 2026-12-11 — its specification text, its runtimes and community pages, its npm packages, and its GitHub organization — at the owner's question whether it can be ignored.

**What it is: the specification of a hosted conversational agent runtime, written in TypeScript.**

- An agent "has exactly two sides", each "backed by exactly one of three things: a human, a prompt, or a handler" — a handler being deterministic code that takes that side's turns ([agents](https://standardagentspec.org/0.2.0/specification/agents), [handlers](https://standardagentspec.org/0.2.0/specification/handlers)). Two prompt-backed sides talk to each other; a human side parks the thread until a person answers.
- A thread is "an instance of an agent — the runtime execution context where conversations happen", with isolated storage for messages and files, a queue, and handoffs that keep the history ([threads](https://standardagentspec.org/0.2.0/specification/threads)).
- A runtime executes one step at a time per thread: drain the queue, assemble context, call the model, persist the response, run the tool calls in order, persist their results, evaluate the stop conditions. "A conforming runtime executes conversations deterministically around non-deterministic model output." ([runtime](https://standardagentspec.org/0.2.0/infrastructure/runtime))
- Around the loop: subagents as child threads with three injected lifecycle tools, hooks at fourteen points of a turn, scheduled effects, a file system and a key-value store per thread, a sandbox for model-written JavaScript, and agents packed as npm packages ([subagents](https://standardagentspec.org/0.2.0/specification/subagents), [hooks](https://standardagentspec.org/0.2.0/specification/hooks), [effects](https://standardagentspec.org/0.2.0/specification/effects), [packaging](https://standardagentspec.org/0.2.0/distribution/packaging)).

**How far it has travelled (2026-12-11):**

- One runtime is listed, Standard Agents Builder, by the team that maintains the specification; it "runs on Cloudflare Workers" and its public repository is an issue tracker. The page notes: "A listing is not an endorsement, and it does not certify conformance." ([runtimes](https://standardagentspec.org/runtimes))
- One runtime from outside the team is on npm: `@t-works/standardagents-runtime` 0.2.5, "Reference Standard Agents runtime", first published on 2026-11-22. Another appeared in the specification's GitHub organization on 2026-12-08.
- The specification repository was created on 2026-01-05 and has 177 stars, 13 forks, and two contributors. `@standardagents/spec` is at 0.46.0, published on 2026-12-09, beside sixteen sibling packages: ten providers, a decision provider, three client libraries, a command-line tool with sign-in and deployment, and a skills package.
- "This project is young, and its process is intentionally light. It has no working groups, formal proposal process, or foundation structure", and the team intends "to donate the specification once we identify a proper steward" ([community](https://standardagentspec.org/community)).
- A web search surfaced no discussion of it outside its own site and repository.

**judgment** — Nothing to adopt, and no ecosystem to join. It is a careful specification of a hosted chat platform — threads, queues, HTTP endpoints, users — and the owner's ruling is the opposite shape: an agent is a process started from the command line, compiled, and not a chat. A Zhex agent could not be written to it without a TypeScript runtime to live in. Portability across runtimes, its central claim, has one implementation outside its authors, three weeks old.

**judgment** — Four ideas are worth keeping where the design can reach them:

1. **A decision is not a turn.** `state.decide()` asks typed questions — a choice among named options, a score on a rubric, a boolean — against context the caller supplies, "returns the answers without advancing the conversation", and keeps the whole probability distribution; a provider "MUST NOT coerce a boolean probability to a boolean or apply an application threshold" ([decisions](https://standardagentspec.org/0.2.0/specification/threads/decisions)). A classify-or-judge step is a poor fit for free text; a word that answers with one alternative of a declared choice is the Zhex shape of the idea.
2. **A tool may declare what it calls.** A tool's `uses` lists the tools, prompts, and agents it invokes by name, and "the runtime MUST reject an invocation of a target outside the list" — an optional declaration, enforced at the call ([tools](https://standardagentspec.org/0.2.0/specification/tools)). Required variables are declared the same way, a secret among them. One answer to the access question: the program is trusted and declares what it needs.
3. **A side can be code, a model, or a person.** One mechanism yields a generator and a critic talking to each other, and an approval gate where a person takes a turn. In Zhex the program is already the code side.
4. **A helper the model cannot see.** A `hidden` subagent stays spawnable by code and is "excluded from every LLM request's tool surface" — for infrastructure the model must never invoke ([subagents](https://standardagentspec.org/0.2.0/specification/subagents)).

Not taken: threads and queues, endpoints and streams, users and credential grants, the hook ladder, scheduled effects, the model catalog, the code sandbox, and npm packaging. Tools there are "trusted definition code"; the specification fences which definitions a tool calls, not what its code touches, and its sandbox is for code the model writes.

## The owner's sketch against the evidence

The owner's sketch of 2026-12-08: agents are durable, they initialize, they listen for instructions, they keep a queue of queries that becomes a queue of tasks (or a single queue), they do the work, they wind down, they save their state, and they have memory and skills.

- **Supported by what mature frameworks do:** durable, memory, skills, a task list, and listening.
- **Going further than they do:** the two-level queue. They keep one list; the two-level shape belongs at the boundary between systems.
- **Needing something that stays running in every existing design:** listening. Eve's channels and schedules assume a server, and Jido's live agent is a process. Jido still keeps a pure layer that needs no process, and leaves starting an agent to the application.
- **Settled by the owner (2026-12-08):** an agent is a process started from the command line, with no server and no client. You may pass it a prompt, and it can take a stream of text from a pipe. It is not a chat, and nothing has to stay running between runs.
- **Already expressible in Zhex** (throwaway programs, 2026-12-08): a single queue with a kind per line, a step limit, a memory file, a tool as a record holding a name, a description, and a function, and a save after each step. The programs run in the interpreter and as a native binary, and a run stopped after one step continues from the saved queue. A later variant listens on the terminal, an empty line winding it down. That one runs in the interpreter only: dropping the value of a call that can fail inside a `-> Unit` word breaks the native build, and the WebAssembly build too when that call ends an arm of the word's last `if` (#276). Both defects are fixed, and the two program shapes build on every target since 2026-12-11.

## Taking input from the command line

The owner's model: a prompt may be passed, and a stream of text may be piped in. It is the standard shape. Claude Code's headless mode "reads stdin, so you can pipe data in and redirect the response out", for example `cat build-error.txt | claude -p 'concisely explain the root cause of this build error' > output.txt`; piped input is capped at 10 MB, output can be text, json, or stream-json, and a run returns a session id to resume from ([headless](https://code.claude.com/docs/en/headless)).

**judgment** — One rule covers it. The prompt is what the agent does; the stream is what it does it to. With no stream the prompt is one run. With no prompt, each piped line is its own instruction.

Tested in Zhex (a throwaway program of 129 lines with the model call stubbed, run in the interpreter):

```
$ agent "when is the release?" < /dev/null
agent: heard 5 words
$ printf 'plan the party\nbook the venue for the party\n' | agent "turn this into a task"
agent: heard 9 words
agent: heard 12 words
$ printf 'first line\nsecond line has more words\n' | agent
agent: heard 3 words
agent: heard 6 words
```

The scripted model counts the words it was given, so the numbers show the piped text arriving.

What writing it showed:

- **The agent cannot tell a pipe from a terminal.** No word says so, and a program that reads input when nothing was piped simply waits. The simple answer is to read only when told to.
- **Reading a stream to its end costs a dozen lines and four rules:** one failure family per word; a caught read failure cannot be passed to a user word; an early `return` in a fallible word needs `ok()`; and the end of input is read with `error.detail`. The same idiom is in `aoc/2026/input.zhex`. The framework should provide it once.
- **Audio is a stream of text by the time the agent sees it.** Zhex has no audio words; a transcriber pipes text in.
- **WebAssembly refused this program cleanly on 2026-12-08**: it could not branch on the end of input (#135) and had no `console.fail`. Re-measured on 2026-12-11: it compiles the same reading of a stream to its end and runs it under wasmtime. `console.fail` is still refused there, so such a program reports a read failure another way.
- **A third compiler defect, native only.** An early `return ok(value)` in a word whose Result signature is inferred emits Go that does not compile: `cannot use ... zhexrt.Result[zhexrt.Int] as zhexrt.Int value in return statement`. The same word with an explicit `-> Result<Int, ParseError>` signature builds, and so does the word without the early return. Filed as #277 and fixed.

## What an agent needs from the language

Measured on 2026-12-08 with 23 small programs, one word each, and re-measured on 2026-12-11 with eighteen after #274, #276, and #277 shipped.

- **A network request** — missing on every target, and the first prerequisite. On the interpreter and the native target it is an ordinary new word, since they share runtime code. On WebAssembly each host would have to supply it, and none does.
- **The clock** — `instant.now` and the other temporal words work in the interpreter and are refused by both compiled targets.
- **Randomness** — no word exists on any target.
- **Starting another program** — no word exists on any target. It is also a security decision of its own.
- **JSON** — `json.parse` and `json.encode` work on all three targets, while reading JSON straight into a record (`json.decode`) is refused by the native target, and by WebAssembly when the defaults record uses field defaults.
- **A way to tell a pipe from a terminal** — no word exists on any target.
- **Reading a stream to its end** — works in the interpreter and on the native target, at the cost described above. WebAssembly compiles it and runs it under wasmtime, as long as the program does not call `console.fail`, which it refuses.

On 2026-12-11 the native target carries everything an agent's spine needs except the network request and the clock. Arguments, a stream read to its end, `console.err`, `console.exit`, and `console.fail`, `env.get` and `env.load`, `error.*` values, the newer text words, `list.insert` and with it the `diff` module, `file.write-bytes`, the `md` module, and a tool kept as a record that holds a function value all compile and run there; `error.set-reporter` and typed `json.decode` are refused. On browser and WASI the same programs are refused one by one with "is not available in this build", except the `md` module, the environment words, a stream read to its end, and the tool record. Two notes from writing them: a word becomes a function value only through a partial, one hole per parameter (`let stub = _stub _, _, _`), and a choice value cannot be compared with `==`.

## What Zhex Agents takes

**judgment** — a proposal for the owner's decision.

1. A tool as a record: a name, a description, an input schema, and a function.
2. The framework owns the loop, with a step limit of twenty by default and a way to change it.
3. The session, turn, and step vocabulary, with a save after every step and the rule that an interrupted step runs again.
4. State in plain files in one folder per agent, so a person can read it and a program can stop at any point.
5. One task list, each item marked as a query or a task.
6. Skills as `SKILL.md` folders, read the way the standard says: names and descriptions at start, bodies on demand.
7. Memory as one notes file, read before each step.
8. A failing tool is told to the model; a failed save stops the run; a failed step leaves the queue as it was.
9. The agent as a process started from the command line: the prompt is what it does, a piped stream is what it does it to, and each agent's access is defined up front.

## What it leaves out

Graphs, personas, crews, teams, handoffs, guardrails, tracing backends, session stores, streaming event vocabularies, workflow engines and replay, replay and fork of past states, artifact stores, memory banks, code-executing agents, and declarative crew definitions. Several agents can come later as "another agent is a tool".

## Open design points

Before all of them, the jobs. Proposed on #278 on 2026-12-11 and awaiting the owner's decision: four kinds by how much the model decides — the filter, the pass, the worker, and the clerk — each with what it needs, and `proof` over Markdown as the first agent.

1. **Access.** The owner's rule is that each agent's access is defined and it can touch only that. Open: what the definition can contain in a first version (folders, tools, the network, commands) and who enforces it: the framework's own words, the operating system, or the WebAssembly host. For background, Claude Code has allowed tools, a permission callback, and a sandbox ([overview](https://platform.claude.com/docs/en/agent-sdk/overview)), Eve has per-tool approval ([tools](https://eve.dev/docs/tools.md)), and the Agent Skills standard has an optional, experimental `allowed-tools` field.
2. **The input schema of a tool.** Every framework derives it from code; Zhex has no reflection, so a tool has to declare its parameters another way.
3. **The model call.** No compile target has a network word; this is the first prerequisite.
4. **How the agent knows a pipe is attached.** No word tells a pipe from a terminal, so a program cannot know whether to wait for a stream. The simple answer is to read only when told to: a flag, a `-` argument, or one small new word.
5. **Which model API comes first.**
6. **Whether tools are Zhex words only, or also shell commands.**
7. **Effects inside a step.** In the test programs a step writes its memory line itself, before the queue is saved, so a step that dies in between repeats that line. Harmless for a note. Jido's answer is to return effects as data and perform them after the commit, which is the upgrade when an effect is more than a note.
8. **The format of saved state.** Plain text lines work on every target, which is what the test programs use. A record saved as JSON needs typed `json.decode`, which the native target refuses. Jido stops when a checkpoint's code has changed; records with default fields would give a missing field a value instead.

## Not checked

- Codex's handling of piped input (`codex exec` reads stdin when it is not a terminal) comes from a third-party issue report, not from OpenAI's documentation.
- The Jido documentation differs between its published v2.2.0 README, the current v2.4.0 page, and its main-branch guides; identifiers were quoted with the version they were read from, and the exact boundary between them was not established. Its `jido_ai` package docs and the defaults of its reasoning limits (`tool_rounds`, `tool_calls`) were not read.
- "Req.Agent" and "Picos": the pass searched hex.pm, GitHub, and the web and found nothing. If either exists under another name, it was missed.
- The smaller Elixir libraries and ReqLLM were read only through their READMEs, and Legion and LangChain for Elixir only through their introductions.
- LangGraph's default `recursion_limit` of 25 was read from search snippets of its error text, not from the page.
- The Claude Agent SDK's task tools were named from search snippets, not from the page.
- The Standard Agent Specification was read, not run: no Standard Agent was executed, and its conformance surface and the third-party runtime on npm were not tried. The counts under "How far it has travelled" are from its GitHub organization and the npm registry on 2026-12-11.
- Whether Eve has a setup or ready hook: none was found, which does not prove there is none.
- Skipped by the research passes: LangGraph's prebuilt `create_agent`, AutoGen Core's runtime internals, ADK's multi-agent transfer, CrewAI's CLI internals, and Mastra's workflows.
