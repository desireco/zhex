# todo

A todo list in a plain text file, one task per line, in the [todo.txt](https://github.com/todotxt/todo.txt) format. Other todo.txt programs can read and change the same file.

```
$ todo add "(A) Call Ann +family @phone due:tomorrow"
1  (A) Call Ann +family @phone due:2026-12-25  [fri]
$ todo add Pay rent +home due:mon rec:+1m
2  Pay rent +home due:2026-12-28 rec:+1m  [mon]
$ todo done 2
done: Pay rent +home due:2026-12-28 rec:+1m
again: Pay rent +home due:2027-01-28 rec:+1m
```

## Install

From this folder, build one program and put it on your path. Building needs Go; the program itself needs nothing but `cp` and `realpath`. It takes today's date from your computer's time zone; on Windows, set `TZ`, such as `TZ=America/Chicago`.

```bash
zhex compile --target=native -o build/todo todo.zhex && install -Dm755 build/todo/todo ~/.local/bin/todo
```

To try it without building, run `zhex run todo.zhex -- list`.

The tasks are in `~/.todo.txt`. `TODO_FILE` names another file, and `todo -f <file>` does so for one command.

## Look

| Command | Shows |
| --- | --- |
| `todo` | what you can do now, the next due first |
| `todo list <words>` | only tasks with every word, such as `+home`, `@shop` or `rent` |
| `todo all <words>` | finished tasks and those not started yet too |
| `todo next <words>` | the next action of each project, and tasks without a project |
| `todo week` | what is late, then the coming seven days |
| `todo projects`, `todo contexts` | each `+` or `@` word, how many tasks it has and when the next is due |

The number before a task is its line in the file. It stays the same when other tasks are finished or added.

## Change

| Command | Does |
| --- | --- |
| `todo add <text>` | adds a task |
| `todo done <number>...` | finishes tasks |
| `todo undo <number>` | opens a finished task again |
| `todo pri <number> <A-Z>` | gives a priority; `-` takes it away |
| `todo due <number> <day>` | sets when it is due; `-` for never |
| `todo start <number> <day>` | hides it until that day; `-` for no hiding |
| `todo edit <number> <text>` | puts other words in its place |

## What a task can say

| Part | Meaning |
| --- | --- |
| `(A)` at the front | priority, A to Z |
| `+garden` | the project it belongs to |
| `@phone` | the context: where, or with what, you can do it |
| `due:fri` | the day it is due |
| `t:2w` | the day it starts; it is hidden until then |
| `rec:1w` | repeats a week after you finish it |
| `rec:+1m` | repeats a month after it was due |

A day is a date such as `2026-12-24`, or `today`, `tomorrow`, `fri`, `3d`, `2w`, `1m` or `1y`. The file always holds the date.

A project's next action is its first task in the order of `todo`: by due day, then by priority, then by place in the file.

In the shell, put quotes around text with brackets, `$`, `&` or `'`.

## The code

`todo.zhex` finds the file and today's date, `commands.zhex` holds the commands, `tasks.zhex` reads and writes a line, and `days.zhex` counts days. `zhex test .` runs the tests.

Except for `add`, a change writes a new file beside the old one and moves it into place. If another program changed the file in between, nothing is written.
