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

## Pi Durable

[Pi Durable](https://github.com/earendil-works/pi/blob/main/packages/durable/README.md) (`@earendil-works/pi-durable`, MIT) is "A durable agent harness. Conversations, model turns, tool calls, and your own state are committed to storage before anything is shown." The owner named it on 2026-12-11 as the inspiration for a Zhex agent's state and lifecycle, or as something to use. Read the same day: its README, the terms, invariants, and non-goals of its normative [specification](https://github.com/earendil-works/pi/blob/main/packages/durable/docs/spec.md), its npm record, and its repository.

- **It marks itself "Experimental. The API changes without notice between releases."** The package was first published on 2026-09-19 and is at 1.10.0. Its repository, [`earendil-works/pi`](https://github.com/earendil-works/pi), has 126,826 stars and 16,438 forks, and packages from outside its authors build on the library.
- **Its vocabulary.** A conversation is a transcript of immutable entries. A document is "typed JSON state stored next to the transcript and changed in commits". A task is "a durable state machine that saves a checkpoint at every step", defined with an initial state, named phases, and an abort handler, which the harness runs. A commit is atomic across entries, documents, and task records, and "Only committed state is observable."
- **Its rules.** "a phase reruns from its top after a restart", so "what it needs goes in the checkpoint", and "There is no sleep in the middle of a phase": a task waits by ending a phase asleep. A model request interrupted by a crash is a failed attempt, retried with a backoff, and work that keeps crashing ends at `restartLimit`, 5 by default. "Throwing from `execute()` gives the model an error result." "A storage error ends the Harness." "One process writes a storage at a time; there is no cross-process locking." A new context can start from a handoff note.
- **Its non-goals** include an "automatic checkpoint heuristic" and "CRDT/offline multi-writer merge".

**judgment** — The nearest match to the owner's sketch of 2026-12-11: its document is the agent's memory, its task phases are the lifecycle methods, a task that ends and a task that sleeps are the one-off job and the permanent agent, and its checkpoint at every step is the freeze. Inspiration, not use: it is a TypeScript library for Node and Cloudflare, and using it would make it the harness and Zhex a tool it calls, against the rulings that an agent is a process, compiled, with no client. Its rules above are the ones to take. Its conversations with inboxes, steers, and forks, its extension and hook registry, its compaction, sandbox, image handling, telemetry, watches, and five storage backends are more than the sketch needs.

## The owner's sketch against the evidence

The owner's sketch of 2026-12-08: agents are durable, they initialize, they listen for instructions, they keep a queue of queries that becomes a queue of tasks (or a single queue), they do the work, they wind down, they save their state, and they have memory and skills.

- **Supported by what mature frameworks do:** durable, memory, skills, a task list, and listening.
- **Going further than they do:** the two-level queue. They keep one list; the two-level shape belongs at the boundary between systems.
- **Needing something that stays running in every existing design:** listening. Eve's channels and schedules assume a server, and Jido's live agent is a process. Jido still keeps a pure layer that needs no process, and leaves starting an agent to the application.
- **Settled by the owner (2026-12-08):** an agent is a process started from the command line, with no server and no client. You may pass it a prompt, and it can take a stream of text from a pipe. It is not a chat, and nothing has to stay running between runs.
- **Already expressible in Zhex** (throwaway programs, 2026-12-08): a single queue with a kind per line, a step limit, a memory file, a tool as a record holding a name, a description, and a function, and a save after each step. The programs run in the interpreter and as a native binary, and a run stopped after one step continues from the saved queue. A later variant listens on the terminal, an empty line winding it down. That one runs in the interpreter only: dropping the value of a call that can fail inside a `-> Unit` word breaks the native build, and the WebAssembly build too when that call ends an arm of the word's last `if` (#276). Both defects are fixed, and the two program shapes build on every target since 2026-12-11.
- **The owner's sketch of 2026-12-11** (on #278): scenarios that agents run with; state that is the agent's memory, updatable; one mechanism for a one-off job and a permanent agent; lifecycle methods on the compiled agent; and freezing the state so it can continue at any point.
- **Tested the same day:** a compiled agent with `init`, `tell`, `run`, and `status` as subcommands and one JSON document for its queue and its memory, committed whole after every step. A step killed before its commit leaves nothing behind and the next run runs it again; the same binary serves a one-off job and a permanent agent. 147 lines with the model stubbed, the same output from the interpreter and a native binary. It could not keep its state in a record: the native target refuses `json.encode` of a record and typed `json.decode` ([#287](https://github.com/desireco/zhex/issues/287)), so the program builds and walks a `Json` tree by hand.

## The storage contract

The owner's statement of 2026-12-11, in the brainstorm on #278: "essentially you keep state of agent in some form of storage so it can always continue". Everything else in the sketch follows from it. The lifecycle methods read and write that storage: start empty, add an input, advance, show it. A one-off job and a permanent agent are the same agent, and differ only in whether the storage is kept. Freezing is nothing extra: a saved state is already frozen, and continuing is loading it.

The statement decides one thing: what the storage promises. A proposal, in four lines, for the owner's decision:

1. **What is stored.** One state, with a version, holding everything the agent needs to continue: its memory and the recent exchange.
2. **When.** Once per step, written whole, before anything is shown.
3. **The promise.** Whatever stops the agent — it exits, it crashes, the power goes — the next start finds the state from before the step or after it, never in between.
4. **How agents reach it.** Through two words, load and commit, never directly. "Some form" then stays open: a file per agent first, because it is the only form a compiled agent can use today, and another form later without touching an agent.

**judgment** — The third line holds for a process crash today and not for a power loss, since no word forces a save to the device ([#290](https://github.com/desireco/zhex/issues/290)). The first needs the typed JSON codec on the native target ([#287](https://github.com/desireco/zhex/issues/287)) and the clock there ([#288](https://github.com/desireco/zhex/issues/288)); the clock shipped natively on 2026-12-21 (see the update below).

### What compiling buys (2026-12-11)

The stand-in agent compiled with `--target=native` and timed against the interpreter and against a bare process of other runtimes: scratch programs on a Xeon W-2140B with Go 1.27.5, Node 26.13.1, and Bun 1.4.5, the median of 300 runs for a start-up and of 3 to 20 for the rest, peak memory read from the child process itself.

| | compiled agent | interpreted | bare Node | bare Bun |
| --- | ---: | ---: | ---: | ---: |
| start-up and `status` | 1.5 ms | 64 ms | 34 ms | 1.1 ms |
| peak memory | 3.2 MB | 10.9 MB | 44.8 MB | 5.1 MB |
| the binary | 4.4 MB | 11.1 MB | | |

- Compiling takes 4.0 s on a machine with an empty Go build cache, and 0.1 to 0.4 s after that.
- **A step costs microseconds.** 1,000 steps, each committing the whole state, take 3 to 4 ms in all, on the RAM-backed `/tmp` and on a disk-backed folder alike, because nothing forces the writes to the device.
- **Streaming out works today.** A line in and a line out over stdio, `read-line` and `print`: the reply comes 0.1 ms after the line arrives, at about 915,000 lines a second compiled and 244,000 interpreted.
- **Parsing is not a constraint.** One JSON document of 2.6 MB with 20,000 items parses in 41 ms compiled and 89 ms interpreted. 20,000 streaming events of about 60 bytes parse in 65 ms (310,000 a second) and 254 ms (79,000 a second).
- **A whole-state commit grows with the memory.** One step takes 2.3 ms with a state of 18 KB, 10 ms with 189 KB, and 93 ms with 1.99 MB, compiled, against 67, 93, and 249 ms interpreted: about 45 ms per MB per step.
- **Division is the slow arithmetic.** Numeric loops of 5,000,000 passes: adding takes 4 ns a pass compiled and 210 ns interpreted, adding and multiplying 14 ns and 383 ns, dividing and taking the remainder 604 ns and 1,114 ns. Division and remainder go through `math/big`, 43 times a pass with an addition and a multiplication, and compiling gains 2 times there ([#289](https://github.com/desireco/zhex/issues/289)).

**judgment** — Compiling makes an agent cheap, not fast. A step waits seconds on a model, and everything the compiled agent does around that wait is under a millisecond, so compiling buys a start of 1.5 ms and 3.2 MB held. That is enough for an agent to exit after every step and be started again by anything, the strongest form of continuing from a saved state, with a resident agent as the same binary reading lines from stdio. Bun is in the same class (1.1 ms, 5.1 MB), so the margin over JavaScript is against Node. Two consequences for the storage: a state is committed as a change or kept small, since writing it whole costs 45 ms per MB per step; and a step that streamed a partial answer stores it once, when it completes, so a step interrupted mid-stream repeats the request whole. Streaming from the model needs the network word, and that word should deliver the body as it arrives, with a whole response as the same word joined into one text.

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
- **A third compiler defect, native only.** An early `return ok(value)` in a word whose Result signature is inferred emits Go that does not compile: `cannot use ... zhexrt.Result[zhexrt.Int] as zhexrt.Int value in return statement`. The same word with an explicit `-> Result<Int, Error>` signature builds, and so does the word without the early return. Filed as #277 and fixed.

## What an agent needs from the language

Measured on 2026-12-08 with 23 small programs, one word each, and re-measured on 2026-12-11 with eighteen after #274, #276, and #277 shipped.

- **A network request** — missing on every target, and the first prerequisite. On the interpreter and the native target it is an ordinary new word, since they share runtime code. On WebAssembly each host would have to supply it, and none does.
- **The clock** — `instant.now` and the other temporal words work in the interpreter and are refused by both compiled targets. (2026-12-11 snapshot; #288 landed native temporal support on 2026-12-21 — see the update below.)
- **Randomness** — no word exists on any target.
- **Starting another program** — no word exists on any target. It is also a security decision of its own.
- **JSON** — `json.parse` and `json.encode` of a `Json` tree work on all three targets. The typed codec does not reach the native target in either direction: `json.encode` of a record and `json.decode` into one are both refused there ([#287](https://github.com/desireco/zhex/issues/287)), and WebAssembly refuses a decode whose defaults record uses field defaults.
- **A way to force a save to the device** — no word on any target calls the operating system's sync, so a saved state survives a process crash and not a power loss ([#290](https://github.com/desireco/zhex/issues/290), a proposal).
- **A way to tell a pipe from a terminal** — no word exists on any target.
- **Reading a stream to its end** — works in the interpreter and on the native target, at the cost described above. WebAssembly compiles it and runs it under wasmtime, as long as the program does not call `console.fail`, which it refuses.

On 2026-12-11 the native target carries everything an agent's spine needs except the network request and the clock. Arguments, a stream read to its end, `console.err`, `console.exit`, and `console.fail`, `env.get` and `env.load`, `error.*` values, the newer text words, `list.insert` and with it the `diff` module, `file.write-bytes`, the `md` module, and a tool kept as a record that holds a function value all compile and run there; `error.set-reporter`, `json.encode` of a record, and typed `json.decode` are refused. On browser and WASI the same programs are refused one by one with "is not available in this build", except the `md` module, the environment words, a stream read to its end, and the tool record. Two notes from writing them: a word becomes a function value only through a partial, one hole per parameter (`let stub = _stub _, _, _`), and a choice value cannot be compared with `==`.

**Update (2026-12-21):** #288 landed native temporal support — the six temporal types and all 24 temporal words now compile with `--target=native` (including `instant.now`, which reads the wall clock, and named zones, whose fallback data links only when `timezone.load` is used), while WebAssembly still carries only `duration.new`, `duration.parse`, and `duration.to-string`. The 2026-12-11 statements above remain the snapshot of that day.

**Update (2026-12-24):** #287 landed the typed JSON codec on the native target: `json.encode` of a record and `json.decode` into one compile with `--target=native`, with the interpreter's rules and diagnostics.

**Update (2026-12-24):** a program can start another one: `proc.spawn` (#352), `std/process` (#345) and `std/acp` (#355) run on the interpreter and the native target. The other gaps listed above for the network, randomness, a forced save and telling a pipe from a terminal have words too: `net.*`, `random.*`, `file.sync` and `terminal.*`.

### What the first runner needed (2026-12-24)

The runner of [#294](https://github.com/desireco/zhex/issues/294) lives in its own private repository, `desireco/zhex-agents`. It reads a task file, takes one OpenCode turn over `std/acp`, and resumes the same session on the next run. It needed no new word, and it behaves the same under `zhex run` and as a native binary. No words are proposed from it. What cost effort, for the owner to review before any ticket is filed:

- **Changing a few fields of a record.** Record fields cannot be assigned, so recording a turn rebuilds the nine-field task by position. Two neighbouring fields of one type can be swapped and the checker cannot tell. Named construction avoids that and is longer.
- **JSON for people to edit.** `json.encode` writes one line. The runner prints a task one field to a line itself.
- **Unknown JSON fields.** `json.decode` ignores a field its record does not have, so a misspelled setting would be dropped when the file is saved. The runner compares the names itself.
- **A temporary folder.** No word creates one. The runner's tests call `mktemp`, so they do not run on Windows.

An unattended OpenCode turn needed no permission flag: OpenCode 2.6.7 wrote files in its work folder without asking. The runner therefore refuses to start in a main checkout, and answers any request it does receive with a refusal unless the task says otherwise.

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

Before all of them, the owner's sketch of 2026-12-11 on #278: scenarios that agents run with, state that is the agent's memory, lifecycle methods on the compiled agent, and freezing the state to continue at any point. Its core, in the owner's words of the same day, is that the agent's state is kept in some form of storage so it can always continue: see [the storage contract](#the-storage-contract). Open from the sketch: what a scenario is, whether the agent's history is part of the state, and which lifecycle methods a compiled agent has. A proposal of four kinds of jobs — the filter, the pass, the worker, and the clerk — was set aside as the starting point.

1. **Access.** The owner's rule is that each agent's access is defined and it can touch only that. Open: what the definition can contain in a first version (folders, tools, the network, commands) and who enforces it: the framework's own words, the operating system, or the WebAssembly host. For background, Claude Code has allowed tools, a permission callback, and a sandbox ([overview](https://platform.claude.com/docs/en/agent-sdk/overview)), Eve has per-tool approval ([tools](https://eve.dev/docs/tools.md)), and the Agent Skills standard has an optional, experimental `allowed-tools` field.
2. **The input schema of a tool.** Every framework derives it from code; Zhex has no reflection, so a tool has to declare its parameters another way.
3. **The model call.** No compile target has a network word; this is the first prerequisite.
4. **How the agent knows a pipe is attached.** No word tells a pipe from a terminal, so a program cannot know whether to wait for a stream. The simple answer is to read only when told to: a flag, a `-` argument, or one small new word.
5. **Which model API comes first.**
6. **Whether tools are Zhex words only, or also shell commands.**
7. **Effects inside a step.** In the test programs a step writes its memory line itself, before the queue is saved, so a step that dies in between repeats that line. Harmless for a note. Jido's answer is to return effects as data and perform them after the commit, which is the upgrade when an effect is more than a note.
8. **The format of saved state.** Plain text lines work on every target, which is what the test programs use. A record saved as JSON needs the typed codec, which the native target has carried since [#287](https://github.com/desireco/zhex/issues/287) (WebAssembly still carries it only in part). Jido stops when a checkpoint's code has changed; records with default fields would give a missing field a value instead.

## Not checked

- Codex's handling of piped input (`codex exec` reads stdin when it is not a terminal) comes from a third-party issue report, not from OpenAI's documentation.
- The Jido documentation differs between its published v2.2.0 README, the current v2.4.0 page, and its main-branch guides; identifiers were quoted with the version they were read from, and the exact boundary between them was not established. Its `jido_ai` package docs and the defaults of its reasoning limits (`tool_rounds`, `tool_calls`) were not read.
- "Req.Agent" and "Picos": the pass searched hex.pm, GitHub, and the web and found nothing. If either exists under another name, it was missed.
- The smaller Elixir libraries and ReqLLM were read only through their READMEs, and Legion and LangChain for Elixir only through their introductions.
- LangGraph's default `recursion_limit` of 25 was read from search snippets of its error text, not from the page.
- The Claude Agent SDK's task tools were named from search snippets, not from the page.
- Whether Eve has a setup or ready hook: none was found, which does not prove there is none.
- Skipped by the research passes: LangGraph's prebuilt `create_agent`, AutoGen Core's runtime internals, ADK's multi-agent transfer, CrewAI's CLI internals, and Mastra's workflows.
- Pi Durable was read, not run: no agent was written against it, and its normative specification was read for its terms, invariants, and non-goals only. Its counts are from its repository and the npm registry on 2026-12-11.
