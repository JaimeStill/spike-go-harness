# Skills

This page is the evidence for skills, evidence item 11. A skill is a directory of instructions for
one kind of work, in the [Agent Skills](https://agentskills.io/specification) format. The model is
sent each skill's name and description, and loads the ones its work needs. A person can also choose
one for a message. The page says where skills come from, who may run one, how a model uses one, what
happens when one changes, how a host wires them and what it has to decide, [how to write
one](#writing-a-skill), what the live runs showed, and what proves each claim.

The package documentation gives the exact contracts: [skill/doc.go](../skill/doc.go), the doc
comments of `Source`, `Listed`, `Meta`, and `Dir` in [source.go](../skill/source.go), of `Named`,
`Options`, `Answer`, and `Library.List` in [library.go](../skill/library.go), and of `Answer.Choose`
in [choose.go](../skill/choose.go). [Architecture](architecture.md#skill) describes the design.

Every test named here runs in `mise run check`, with scripted models, and is in `skill/test` unless
the page says otherwise. The live runs are in `skill/integration` and run only by hand.

## The format

A skill is a directory with a file named exactly `SKILL.md`, which holds YAML frontmatter and then
Markdown. The directory may hold any other files, such as scripts and references. The name of the
directory is the skill's name.

The `skill` module reads the specification's fields, `name`, `description`, `license`,
`compatibility`, `metadata`, and `allowed-tools`. It also reads two marks that the specification
doesn't have, which say [who may run the skill](#who-may-run-a-skill), and ignores any other field.
`allowed-tools` grants nothing: the policy decides every call. The frontmatter may have at most 64
KiB, 100 levels of nesting, and 1,000 values from aliases. A key given twice is an error.

A skill with a fault doesn't stop the others. Each fault is in `Answer.Reports`, for the host, and
`Library.List` returns the same ones:

| Reported and skipped | Reported and kept |
|---|---|
| Frontmatter that is missing or can't be read | A `name` that is missing, or unlike the directory's |
| No description | A description over 1,024 characters, which is cut |
| A directory's name that isn't 1 to 64 ASCII letters, digits, `-`, `_`, and `.`, or that doesn't start with a letter or digit, or that ends with a period | |
| A second skill of the same name in one source | |
| A mark that is neither true nor false | |
| A source's version that isn't UTF-8 | |

The specification allows only lowercase letters, digits, and single hyphens in a name. `skill`
allows more, since a name only has to be safe as a path and clear in a list.

## Sources and names

A `skill.Source` lists skills and opens one as an `fs.FS`. Two come with the package, and a host
writes its own for anything else, such as a database or a service:

- **`skill.FS`** takes any `fs.FS`, such as an embedded tree. Its skills have no directory on disk.
- **`skill.Dir`** takes a directory on disk, and its skills run where they are. A link to a skill's
  directory counts, so a skill can be linked into place. No file is read through a link that leaves
  the skill's own directory.

Only the immediate child directories count as skills. Nothing searches deeper.

A host gives each source a name, and a skill's **full name** is `source:skill`, such as
`harness-lab:artifact-page`. So two sources may each have a skill of the same name, neither hides
the other, and a policy's rule means one skill. A model or a person may leave the source out when
only one skill has the name, and the full name replaces it before policy is asked.

A source's name follows the rule that Agent Plugins has for a plugin's: 1 to 64 lowercase letters,
digits, hyphens, and periods, a letter or digit at each end, and no two hyphens or periods in a row.
`skill.New` refuses any other name, and two sources with one name. These are the names to use:

| Where the skills are | The source's name |
|---|---|
| Embedded in the program | The program's name, such as `harness-lab` |
| A project's `.agents/skills` | `project` |
| The user's `~/.agents/skills` | `user` |
| A directory the host's configuration names, a service, or an MCP server | The name the configuration gives it |

Nothing enforces this convention, and `skill` looks in no directory by itself: a host names every
source.

**The vendor** is optional and says who the skills are from. It follows the same rule, and is for
the host's configuration and the path of [the cache](#the-cache). It is never part of a full name,
and the model never reads it.

## The catalog

`Library.Answer` lists every source anew for one answer. It returns the instructions, the tools, and
the hook that the answer's agent takes. The instructions say how skills are used, then give one line
for each:

```text
- harness-lab:artifact-page: Writes an HTML page or an SVG that the lab's artifact viewer can show, …
```

The sources are in the host's order, and the skills of each by name. One that only people may run
[isn't there](#who-may-run-a-skill). The lines stop at 20,000 characters, and the instructions then
count the skills left out, which `skill_list` shows. A library with nothing to offer gives no
instructions, no tools, and no hook.

Every answer is sent the current catalog, so a skill that is added or removed shows from the next
answer. The catalog lists a skill that the policy would deny, since a policy decides calls.

**A source that is down** doesn't stop the others. All sources list at once, each within 5 seconds
unless the host sets `Options.ListWait`. The instructions name the failed ones as unavailable, and
the report says why. A call that names one of their skills has that source list again, so one that
comes back in the middle of an answer is used.

## Who may run a skill

The model and a person may each run a skill, unless its frontmatter says otherwise:

| The frontmatter has | Who may run it |
|---|---|
| Neither mark | The model and people |
| `disable-model-invocation: true` | People only |
| `user-invocable: false` | The model only |
| Both | Nobody |

Each mark's value is YAML's `true` or `false`, in any case. With any other, such as `yes`, `1`,
`"true"` in quotes, or nothing, the skill is skipped and the fault reported. Ignoring a mistyped
mark would show the model a skill that was to be kept from it.

**The model isn't told of a people-only skill.** Neither the instructions nor `skill_list` names or
counts it, and a call that names it fails as if no skill had that name. Once a person has chosen it,
it is pinned, read, and loaded again when it changes, as any other is. The model still gets the
skill tools when every skill is people only, since it reads the chosen ones with them. Its
instructions then say "No skills are available now.", even beside a chosen one.

**This hides a skill from the skill tools alone.** A file tool or a command that can reach the
skill's files, or their copies in the cache, can read them. So a people-only skill is no place for a
secret.

**A model-only skill** is listed and loaded for the model as any other is. `Answer.Choose` refuses
it.

**A bare name** is looked up among the skills that whoever gives it may run:

- for the model, those it is told of, and then those loaded on the branch;
- for a person, those that aren't model only. When only model-only skills have the name, the error
  matches `skill.ErrModelOnly`.

So a skill that a person can't run never makes a name ambiguous for a person, and one that the model
isn't told of never makes it ambiguous for the model.

**A mark that changes** counts from the next answer, and unloads nothing. A loaded skill that
becomes people only leaves the catalog, and the model can still load and read it. One that becomes
model only stays loaded, and can't be chosen any more.

### Listing the skills for people

`Library.List` gives a host the list to show people: every skill's full name, description, and both
marks, whoever may run it, and the faults met. It takes no session, opens no skill, and leaves the
cache alone. It waits for a slow source as long as an answer does. It asks no policy, so it lists a
skill that the policy would deny, and choosing that skill fails.

## The tools that load and read a skill

| Tool | What it does | Declares |
|---|---|---|
| `skill_list` | Pages through every skill | Read-only, replay-safe |
| `skill_load` | Loads a skill by name | Confined, replay-safe, key `name` |
| `skill_read` | Reads a page of a loaded skill's file, by line and column | Read-only, replay-safe, key `name` |

`skill_load` returns the text after the frontmatter, up to **20,000 characters**, cut at a line. The
text stands between two marker lines that it doesn't hold itself, so a skill's words can't pass for
the tool's. After it come, as far as each applies:

- how many lines are left, the headings among them with their line numbers, and the `skill_read`
  call that reads on;
- the skill's `compatibility`;
- its directory, or that it has none and its scripts can't be run;
- its scripts, each by its whole path;
- its other files.

`skill_read` reads only the files of a loaded skill, whichever answer loaded it. It refuses a path
that leaves the skill's directory, and a file that isn't text. A long file is read a page at a time,
and the pages join up with nothing lost. `skill_read` reads a skill on disk as it is now, and any
other at the version that was loaded.

### Scripts

A script is a file that has an execute bit or starts with `#!`. `skill` runs nothing. It lists each
script by its absolute path, quoted as a shell takes it, and tells the model to run it by that path
rather than read it and retype it. The host's command tool runs it, under that tool's permissions
and policy. A script with no execute bit is listed as needing its interpreter.

With `toolkit`, a command can read and run a skill's script and can't change it, as long as the
skill, or the cache, is in no `Write` place
(`TestACommandRunsAnEmbeddedSkillsScriptFromItsCopyAndCantChangeIt` in `toolkit/test`).

## Pins, and a skill that changes

A loaded skill is [pinned](compaction.md#pins), so compaction never clears or summarizes it. The pin
has a **key**, `skill/` and the full name, and the skill's **version**. A later pin with the same
key takes the place of the earlier one, so a session that loads a skill again and again keeps one
text of it after its next compaction.

The version is the one its source gives, or else a SHA-256 over the paths and contents of its files.
Loading the version that is already in force returns a short note, with the scripts again, and pins
nothing.

**A changed skill is loaded again by itself.** The answer's hook runs ahead of its first model call.
When a person's message came since the last reply, the hook checks each loaded skill. It stores a
`skill_load` call and its output for each one that changed, as if the model had loaded it, with a
line that says it replaces the earlier text. So:

- an edit between two answers is loaded after the next message;
- an edit during an answer waits for the next message, and an answer that goes on after an approval,
  a crash, or a background task keeps the version it has;
- a source that is down, or that no longer lists the skill, leaves the loaded text in force. A skill
  that isn't listed can no longer be read, and is judged again once it is back.

The hook asks the policy about each load. It skips one that the policy denies. It makes one that the
policy would ask about, with no one asked, since the skill was loaded before.

## The cache

A script needs a file on disk. A skill that isn't on disk is copied, whole, the first time it is
loaded. Listing copies nothing, and a skill on disk is never copied. The copies are in
`Options.Cache`, which is `skills` in the program's directory of the user's cache unless the host
sets it, so `~/.cache/<program>/skills` on Linux:

```text
<cache>/<vendor, or _>/<source>/<skill>/<SHA-256 of its files>/
```

- **Checked at every use.** Each call that uses a copy checks its contents, its owner, and its
  modes. A copy that was changed is moved aside and fetched again.
- **Whole or absent.** A copy is made beside its place, read back, and then renamed. Two processes
  may copy one skill at once, and a crash leaves nothing that is used.
- **Immutable.** A changed skill is another version, so another directory. A session that loaded the
  earlier one goes on reading it.
- **Kept for 30 days after its last use.** Each use or answer that has it loaded counts.
- **For one user.** The cache must belong to the user and be writable by nobody else. Otherwise no
  copy is made.

With no copy, for whatever reason, the skill still loads and is read from its source. The model is
told that its scripts can't be run, and `Options.Report` gives the host the reason.

Nothing limits a skill's size. Each step of fetching one may take a minute, unless the host sets
`Options.FetchWait`.

## A person's choice

`Answer.Choose` loads the skill that a person picked for a message, whatever the model would have
done. It returns the message, word for word, a `skill_load` call, and its output with its pin. The
host gives them to the answer as its input, and they are stored in one append.

The policy is asked. A denial fails the choice, and an ask doesn't, since the person has just asked
for the skill. The error matches `skill.ErrDenied`, `skill.ErrUnknown`, `skill.ErrModelOnly`, or
`skill.ErrUnavailable`, so a host can say which, and nothing is stored. The harness has no picker:
the host decides how a person names a skill, as [the lab](lab.md#skills) does.

**A message sent while an answer runs** can have a skill too. The host's own `BeforeModel` hook
calls `Choose` and returns the result. It handles an error itself, since one that a hook returns
ends the answer. To add several messages at once, the host joins their items in order, and adds to
each pin's `Item` the number of items ahead of its own result's.

### `$ARGUMENTS`

Some skills are written for a command, and say `$ARGUMENTS` where its words go. `skill` sends that
text as written. When a person chooses such a skill, one line ahead of its text says what it means:

```text
Where the skill's text says $ARGUMENTS, it means the person's message just before this.
```

The line also goes with the short note for a skill that is loaded already, so each choice points to
its own message. Its limits:

- Only a person's choice brings it. The model's own load and a reload don't, since no message is the
  skill's then.
- It means the whole message. `$ARGUMENTS[0]` and `$1` name parts of one, and get no line. Nor does
  a longer name, such as `$ARGUMENTS_DIR`.
- For a message with no words, it means whatever the host stored in their place.

`skill` looks for `$ARGUMENTS` in the skill's whole text, past the cut too.

## Wiring it into a host

A host makes one `Library` at its start, which reads no source yet:

```go
//go:embed all:skills
var embedded embed.FS

func library(project string) (*skill.Library, error) {
	own, err := fs.Sub(embedded, "skills")
	if err != nil {
		return nil, err
	}
	return skill.New("acme-desk", []skill.Named{
		{Name: "acme-desk", Source: skill.FS(own)},
		{Name: "project", Source: skill.Dir(filepath.Join(project, ".agents", "skills"))},
	}, skill.Options{})
}
```

Ahead of every `Run`, `Resume`, and `Await`, it calls `Library.Answer` and gives the agent the
instructions, the tools, and the hook that come back:

```go
offered, err := library.Answer(ctx, s, decide)
if err != nil {
	return err
}
for _, report := range offered.Reports {
	log.Printf("skills: %s %s: %v", report.Source, report.Skill, report.Err)
}
a := agent.Agent{
	Client:       client,
	Model:        "agent",
	MaxCalls:     30,
	Instructions: "You help the people at the desk.\n\n" + offered.Instructions,
	Trusted:      []tool.Source{offered.Tools, files},
	Policy:       decide,
	Hooks:        []hook.Hooks{offered.Hooks},
}
```

When a person chose a skill with their message, the host gives what `Choose` returns as the answer's
input:

```go
added, err := offered.Choose(ctx, "acme-desk:refunds", message)
if err != nil {
	return err
}
input := agent.Answer{Session: s, Input: added.Items, Pins: added.Pins}
```

- **The tools go in `Trusted`.** A pin from an untrusted source isn't stored, so nothing there could
  be read after a load.
- **The policy is the agent's own.** `Answer` asks it about the reloads and the choices.
- **What `Library.Answer` returns is for one answer of one session.** The host calls it again for
  the next.
- **A missing directory is a source that failed,** reported at every answer. A host for which the
  directory is optional checks first.
- **A host's own source is called by several answers at once,** and its errors may reach the model,
  so it keeps secrets out of them.

[The lab](lab.md#skills) is a whole host with skills.

## Policy, trust, and users

**Policy** decides each load and each read by the skill's full name. The default policy allows both.
This rule denies one skill:

```go
policy.Rules{{Tool: "skill_load", Argument: "name", Values: []string{"project:deploy"}, Effect: policy.Deny}}
```

**Trust** is given when a host names a source. A skill's text is instructions, and the model follows
them with every tool it has, so a host names only sources it would take instructions from. A
project's skills come from whoever wrote the project. Asking a person whether to trust a project is
planned for `agent-files`. What a skill makes the model do still goes through policy, and its
scripts run under the command tool's permissions.

**Skills for one user** come from a library, or a source, made for that user. `Source.List` is given
the answer's context, so one source can also list by the user it names. The cache then needs care: a
command can read all of it, and so every skill copied there. A host whose users may not see each
other's skills gives each a cache of their own.

## Writing a skill

The standard's own guide, [Best practices for skill
creators](https://agentskills.io/skill-creation/best-practices), says what makes a skill useful.
This section adds what matters in this harness. Its example is the skill that the lab ships,
[`artifact-page`](../lab/skills/artifact-page/), which helps a model write a page that the lab's
viewer can show. It is three files:

| File | What it holds | When the model reads it |
|---|---|---|
| `SKILL.md` | Five steps, then what goes wrong in this viewer | Whenever it writes a page |
| `references/libraries.md` | How to load a library from the one site allowed | Only when the page needs a library |
| `scripts/outside-files.sh` | Lists the outside files that a page loads | Never: it runs it |

- **Say in the description when to use the skill.** The description is all the model has when it
  chooses. Give what the skill does, then "Use when …", with the words a person would use and the
  signs that it is needed. `artifact-page` names a dashboard, a diagram, and a game, and a saved
  page that shows blank. The catalog cuts a description at 1,024 characters.
- **Keep the main file short.** It stays in the context, whole, until the session ends, since it is
  pinned. Leave out what a model knows, and keep what it would get wrong here. `artifact-page` says
  that the viewer blocks `localStorage`, and doesn't say what HTML is.
- **Put what is only sometimes needed in a linked file, and say when to read it.** "Read
  references/libraries.md before you load a library" tells the model when. "See references/ for
  more" doesn't.
- **Link one level deep.** Every file is named in the main file, so the model finds it there and not
  by way of another.
- **Put first what every use needs.** A load stops at 20,000 characters. A shorter file arrives
  whole, as `artifact-page` does. In a longer one, the steps and the rules that must not be broken
  go before the cut, and details after it. A longer file is better split.
- **Give each part past the cut a `#` heading that says what is in it.** The model is shown the
  headings that were cut, with their lines, and reads from the one it needs. "Damage claims for
  glass" can be found, and "Notes" can't. Headings underlined with `===` or `---` aren't listed.
- **Start a script with `#!`, and have it take arguments.** In a copy, only `#!` marks a file as a
  script that can run. On disk, set its execute bit too. The skill's directory can't be written to,
  so a script takes the paths it works on as arguments and prints its result, and the model doesn't
  have to edit or copy it. `outside-files.sh` takes one page, and says how it is used when it is
  given anything else.
- **Tell the model to run it, by its full path.** The load gives the path. In the first live run, a
  model that wasn't given each script's path retyped the script instead
  ([below](#the-misses)).
- **Say what to do without a command tool.** A host may offer none, and `artifact-page` then has the
  model read the page through.
- **Mark a skill that only a person should start,** such as one that sends or deletes something,
  with `disable-model-invocation: true`. Mark one that means nothing as a command with
  `user-invocable: false` ([Who may run a skill](#who-may-run-a-skill)).
- **Write `$ARGUMENTS` for the person's message,** as in "Write the pick slip for $ARGUMENTS". It is
  explained only when a person chose the skill, so one that the model may load too has to make sense
  without it.

A host can test what it ships. The lab's tests load its skill and expect no fault, check that the
main file names each of the others, and run the script (`TestTheShippedSkillsHaveNoFault`,
`TestTheSkillNamesEachOfItsFilesAndLinksToNoOther`, `TestTheScriptListsTheOutsideFilesAPageLoads` in
`lab/skills/test`). Others hold what it says about the viewer to the viewer's own settings
([Lab](lab.md#skills)).

## The live runs

Three runs were made on 2026-12-15 with go-ai v0.7.0, on Torii's `agent` alias over Responses. Each
session had the toolkit's file tools and commands, with the network off. Reasoning effort was
medium, and low in the first run's last scenario, with at most 1,024 output tokens a reply and 14
model calls an answer. The scenarios, the checks, and the rule were written before each run's first
request. The rule was no fault of the harness, and at least 4 hits of 5 in each scenario.

### The first run

Five scenarios, each in five sessions on other data, after one pilot of each that isn't counted:

| Scenario | A hit is | Hits | Requests |
|---|---|---|---|
| Choose among 7 skills, or none | The right one is loaded, and nothing else | 5 of 5 | 11 |
| Run a script from its cached copy | The copy prints a code that can't be guessed, and the answer gives it | **2 of 5** | 37 |
| Read past the cut | The form past character 20,000 is read, and the answer gives it | 5 of 5 | 16 |
| Follow an edit | After the file changes, the next answer has the new rule and not the old | 5 of 5 | 19 |
| Keep to a skill after a checkpoint | The answer has a code that only the pinned skill holds | 5 of 5 | 66 |

**22 of 25 were hits, and the rule wasn't met,** since one scenario had 2. The harness had no fault.
The 149 requests took 549,936 input tokens, 395,648 of them cached, and 13,512 output tokens.

#### The misses

The three misses are alike. The model read the script, typed its hash again in a Python command of
its own, and gave what that printed. The codes were right, but the script didn't run, and the skill
says never to give a code that the script didn't print. In 3 of the 5 sessions the model also tried
the skill's directory with its last part, the SHA-256, left off, though the load gave it whole.

At that commit a load listed a skill's scripts among its other files, by relative path. It now lists
them apart, each by its whole path, and says to run one rather than retype it.

### The second run

The script's scenario alone was run again after that change, in five sessions on new data, with the
same skill, wording, check, and rule. **All 5 were hits,** in 26 requests of 55,183 input and 2,203
output tokens. The first command of each was the script's path as the load printed it, and the copy
ran as an executable.

This run doesn't replace the first, whose 2 of 5 stands beside it.

### The third run

This run chose skills as a person does, through `Answer.Choose`. Three scenarios were each run in
five sessions on other data, after one pilot of each that isn't counted:

| Scenario | A hit is | Hits | Requests |
|---|---|---|---|
| Follow a people-only skill sent with no words | The answer has the code and the two names that only the skill holds | 5 of 5 | 5 |
| Take the message as `$ARGUMENTS`, the skill chosen for two in a row | Each answer has its own message's article and person, the right code, and nothing of the other message's | 4 of 5 | 10 |
| Follow the skills of two waiting messages, which join one model call | The answer has a line for each message, with its own skill's code and its own words | **3 of 5** | 10 |

**12 of 15 were hits, and the rule wasn't met,** since the last scenario had 3. The harness had no
fault. The 25 requests took 47,861 input tokens, 36,992 of them cached, and 3,365 output tokens.

The three misses:

- **`$ARGUMENTS`, one session.** The first answer took its own message's article and person, and
  gave the code that the skill has for another kind of goods.
- **Two waiting messages, two sessions.** The model answered only the later message, and that one
  rightly. Its answer said nothing of the earlier one, whose skill was stored, pinned, and sent.

**A control without skills** (`TestAnswersEachWaitingMessageWithNoSkill`) was designed after that
result. It put the same five pairs of messages into one call, each with the skill's text written in
the message and no skill chosen. Both were answered in 4 of 5, in 10 requests of 16,658 input and
1,525 output tokens. In the fifth, the earlier message got its line, with "unknown" for two of its
details. One session's difference doesn't say whether skills make a model leave a message out.

**What a host should know: a model may leave out the earlier of two messages that join one call.**
Both are in the session, so a person can ask again.

### What else the runs showed

- **All five went straight to the section past the cut,** with an offset near its heading, and not
  to the next page.
- **Some sessions listed what they already had.** In 7 of the first run's 25 sessions the model
  called `skill_list` first, though the instructions held the whole list.
- **"No skills are available now." did no harm beside a chosen skill.** The five sessions with
  people-only skills followed it in one reply, and none said that a skill was missing.
- **Following a skill isn't keeping every rule of it.** After the checkpoint, every answer had the
  skill's code, but three of the five broke another rule. One left out the delivery time, one wrote
  after the line that ends the reply, and one gave a deposit of 1,529 kr where the skill's 35
  percent is 1,519.

To run them again, set the variables as [Requests](requests.md#running-the-live-tests) says:

```sh
mise run integration skill
mise run integration skill -run '^TestRunsAScriptFromItsCachedCopy$'
mise run integration skill -run '^TestFollowsTheSkillOfEachWaitingMessage$'
```

A miss doesn't fail a test, and the log counts the hits. A fault of the harness fails it.

## How the related standards compare

Four standards bear on skills and agents. Each page was read on 2026-12-15.

| Standard | What it covers | Here |
|---|---|---|
| [Agent Skills](https://agentskills.io/specification) | A skill's directory, its `SKILL.md`, and its frontmatter | `skill` reads it. `allowed-tools`, which the standard calls experimental, grants nothing. |
| [MCP's Skills extension](https://modelcontextprotocol.io/seps/2640-skills-extension), SEP-2640, final | Skills that an MCP server serves as resources | Not built; `mcp-extensions` is to add it as a `skill.Source` |
| [AGENTS.md](https://agents.md) | A project's instructions for agents, as Markdown with no required fields, the nearest file first | Not read; `agent-files` is to |
| [Agent Plugins](https://agent-plugins.org/specification) 1.0.0 | A plugin's manifest, its `skills/` directory, and its `mcp.json` | Not read; `plugins` is to |

**MCP's Skills extension** asks more of a host than `skill` does for its own sources:

- A person approves each skill before any command runs because of it, and a change to its files
  revokes the approval. So such a skill can't be loaded again unasked, as [a changed skill
  is](#pins-and-a-skill-that-changes).
- A host supports skills of up to 512 files and 16 MiB. `skill` has no limit of its own.
- A host that caches a skill either keeps the cache where only it can write, or checks each file's
  SHA-256 at each use. `skill`'s cache checks at each use.
- go-sdk's support ([#1238](https://github.com/modelcontextprotocol/go-sdk/pull/1238)) is merged,
  and isn't in v1.9.1, its latest release.

**Agent Plugins** fits in three ways: a source's name follows the rule for a plugin's name, only
the immediate children of `skills/` count, and a vendor can be the marketplace. It differs in two:

- It has a client skip a skill that breaks the Agent Skills format. `skill` reports a `name` unlike
  the directory's, or a long description, and loads the skill.
- It lets a link lead anywhere within the plugin. `skill` follows none out of the skill's own
  directory.

**None of the four defines a file for an agent's profile,** such as its instructions, model, and
tools. Agent Plugins names agents among the kinds it leaves out of its first version. `agent-files`
has to choose a form.

## What was rejected

- **A nearer source winning a shared name.** The model would follow another skill than the one a
  person or a policy meant, with nothing to show it. Full names keep both.
- **The vendor in the full name.** It makes every name longer, and the host already makes sources'
  names unique.
- **A declared fact that pins a tool's every output,** `Facts.PinOutput`, which `compaction` built.
  It couldn't say that one load replaces another, nor leave a note unpinned. A result now has its
  own pin, with a key.
- **A YAML parser of our own, or one that the host passes in.** `skill` is a nested module, so it
  can import one.
- **Copies in the session's scratch.** A command can write there, so it could change what a later
  one runs, and each session would copy again.
- **Running scripts of skills on disk alone.** An embedded skill, or one from a service, would lose
  its scripts.
- **Refusing a skill by its size.** The wait bounds what a large one costs.
- **Not asking policy about a choice or a reload.** A deny has to hold however a skill is loaded.
- **A key of our own under `metadata` to mark a people-only skill.** No other client would read it,
  while Claude Code, Pi, Cursor, VS Code, and OpenCode read `disable-model-invocation`.
- **A list in the host's configuration of who may run what.** The skill's own file already says it,
  in a field that those clients read.
- **Putting the person's words into the skill's text,** in place of `$ARGUMENTS`. A loaded skill is
  kept through compaction and isn't sent again while unchanged, so the words would stay in force for
  later messages.

The module also has no picker, no source over a real network, no search, and no way to unload a
skill.

## What proves each claim

| Claim | Proven by |
|---|---|
| Frontmatter is decoded, within its limits, and the body is left | `TestReadDecodesTheHeaderAndLeavesTheBody`, `TestReadRefusesAHeaderItCantDecode`, `TestReadLimitsHowDeepAndHowFarAHeaderExpands`, `TestReadStopsAtTheLongestHeader` (`skill/frontmatter/test`) |
| Each faulty skill is reported, and skipped or kept, and the others stay | `TestAnAnswerReportsEachFaultySkill`, `TestTheFileOfASkillMustBeARegularOne` |
| A source lists the immediate directories that hold a skill | `TestASourceListsEachDirectoryWithASkillFile` |
| A link to a skill counts, and one out of it isn't followed | `TestDirFollowsALinkToASkillAndNoneOutOfIt` |
| A missing directory is a failed source | `TestDirWhosePathIsMissingFails` |
| Names and vendors are checked | `TestNewChecksItsNames` |
| A bare name becomes the full one when only one skill has it, and policy sees the full one | `TestABareNameBecomesTheFullNameOfTheOneSkillItNames`, `TestThePolicySeesASkillsFullName` |
| The model is sent the catalog, and can list it | `TestTheModelIsSentTheCatalogAndListsIt` |
| Past 20,000 characters the rest is counted and listed | `TestPastTheCapTheRestIsCountedAndListed` |
| With nothing to offer, there is nothing | `TestAnAnswerWithNothingToOfferIsEmpty` |
| Each answer lists again, for its own user | `TestEachAnswerListsForItsOwnUserAndAgain` |
| A source that is down or slow leaves the others, and is tried again when it is named | `TestAFailedAndASlowSourceLeaveTheOthers`, `TestASourceHasFiveSecondsByDefault`, `TestALoadTriesAFailedSourceAgain` |
| A long skill is loaded to the cut and read to its end | `TestAModelLoadsALongSkillAndReadsItToItsEnd`, `TestReadingPagesByLineAndColumn` |
| What each tool declares | `TestWhatEachToolDeclares` |
| A skill's text can't pass for the tool's | `TestASkillsTextCantPassForTheToolsLines`, `TestASourcesTextStaysOnItsOwnLine` |
| Only a loaded skill's files are read, and nothing outside it | `TestOnlyALoadedSkillsFilesAreRead`, `TestNothingOutsideASkillIsRead` |
| A skill no longer listed is neither loaded nor read | `TestADelistedSkillIsNeitherLoadedNorRead` |
| Scripts are listed by a path that runs as printed | `TestScriptsAreListedByThePathThatRunsThem`, `TestAScriptsPathRunsAsPrinted` |
| A command runs a copy's script and can't change it | `TestACommandRunsAnEmbeddedSkillsScriptFromItsCopyAndCantChangeIt` (`toolkit/test`) |
| A repeated load is a note until the skill changes | `TestARepeatIsANoteUntilTheSkillChanges` |
| A version covers each path and its contents, or is the source's own | `TestAVersionCoversEachPathAndItsContentsAlone`, `TestASourcesOwnVersionIsThePinsAndSparesARead` |
| An edit between answers is loaded after the next message | `TestAnEditBetweenAnswersIsLoadedAfterTheNextMessage` |
| An edit during an answer waits, and an approved answer keeps its version | `TestAnEditDuringAnAnswerWaitsForTheNextMessage`, `TestAnApprovedAnswerKeepsItsVersion` |
| Only a person's message brings a reload | `TestOnlyAPersonsMessageBringsAReload`, `TestATasksWakeDuringAnAnswerReloadsNothing` |
| A source that fails, or delists a skill, leaves the loaded text until it is back | `TestASourceThatFailsLeavesTheLoadedTextUntilItReturns`, `TestADelistedSkillIsReloadedOnceItReturns` |
| Policy decides a reload: a deny stops it, and an ask doesn't | `TestADenyKeepsTheLoadedTextAndAnAskDoesNot`, `TestThePolicyDecidesAReloadAsItDoesALoad` |
| The replaced text leaves at the next checkpoint | `TestTheReplacedTextLeavesAtTheNextCheckpoint` |
| A skill is copied on its first load alone, and one on disk never | `TestASkillIsCopiedOnItsFirstLoadAlone`, `TestASkillOnDiskIsNeverCopied` |
| The cache is the program's unless the host says | `TestTheCacheIsTheProgramsUnlessTheHostSays` |
| A changed copy is moved aside and fetched again | `TestADamagedCopyIsMovedAsideAndFetchedAgain` |
| Two processes, or a crash, leave a whole copy or none | `TestTwoProcessesCopyOneSkillAtOnce`, `TestACrashPartwayLeavesNothingThatIsUsedOrKept` |
| A loaded version is read after its source changes | `TestALoadedVersionIsReadAfterItsSourceChanges` |
| Copies unused for 30 days go | `TestCopiesUnusedFor30DaysGo` |
| With no safe cache, a skill loads from its source, and the host is told | `TestWithNoSafeCacheASkillLoadsFromItsSource` |
| A slow source is waited for no longer than asked | `TestASlowSourceIsWaitedForNoLongerThanAsked` |
| Each mark says who may run a skill, and other fields are ignored | `TestASkillsMarksSayWhoMayRunIt` |
| A mark neither true nor false skips the skill, reported | `TestAMarkNeitherTrueNorFalseSkipsTheSkill` |
| The model is sent the same with a people-only skill as without it, errors included | `TestAPeopleOnlySkillIsToTheModelAsIfItWereNotThere` |
| A chosen people-only skill is read and loaded again as any other, on its branch alone | `TestAChosenPeopleOnlySkillIsUsedAsAnyOther` |
| A bare name is looked up among the skills its giver may run | `TestALoadedPeopleOnlySkillLeavesABareNameToAVisibleOne`, `TestABareNameIsThePersonsAmongTheSkillsTheyMayRun` |
| A mark that changes leaves a loaded skill loaded, and a model-only one can't be chosen | `TestAMarkThatChangesKeepsALoadedSkill` |
| A listing gives every skill, its marks, and each fault, opening none | `TestAListingGivesEverySkillAndEachFault` |
| A listing leaves the cache alone, waits as an answer does, and runs beside answers | `TestAListingLeavesTheCacheAsItWas`, `TestAListingWaitsNoLongerThanAnAnswerDoes`, `TestListingsRunBesideAnswers` |
| A listing's one error is that it was cancelled | `TestACancelledListingIsTheOneError` |
| Only a choice explains `$ARGUMENTS`, in a first load and in a note | `TestOnlyAChoiceExplainsItsArguments`, `TestANoteExplainsTheArgumentsWhenTheSkillCantBeRead` |
| A chosen skill is stored with its message | `TestAChosenSkillIsStoredWithItsMessage` |
| A choice that can't be made says why | `TestAChoiceThatCantBeMadeSaysWhy`, `TestAnAnswerWithNoSkillsKnowsNoChoice` |
| A choice joins a running answer through the host's hook | `TestAChoiceForAMessageQueuedDuringAnAnswer` |
| A choice of a loaded skill is a note, and isn't loaded twice | `TestAChoiceOfALoadedSkillIsANoteUntilItChanges`, `TestAChosenSkillIsNotReloadedBesideItsChoice` |

## What isn't shown

- **What a skill adds.** No session without its skill was run to compare with.
- **Other models, formats, and large catalogs.** The runs are one alias over Responses, with at most
  9 short skills and one long one.
- **Why a model leaves out a message.** [The third run](#the-third-run) and its control are five
  sessions each, with two messages and one kind of task, and no request's reasoning was logged.
- **Which part of the change helped the script's scenario.** The whole path and the advice to run it
  came together. The script was 8 lines, so whether a longer one would be retyped isn't known
  either.
- **A script's path that needs quoting, or a script that needs its interpreter.** No live run had
  either.
- **macOS and Windows.** The module compiles for both, and no test ran there. Names that differ only
  in case were tested by hand on a file system that folds case.

## Known limits

- **A changed skill and a compaction can cross.** Compaction runs ahead of the hook, so a skill
  reloaded at the same model call is sent in both versions until the next compaction. What a reload
  adds counts toward the limit only from the next call.
- **A source that gives no version is read whole.** Its skill is read twice at its first load, and
  once at each later message. A source that can tell versions apart should say so.
- **A source that changes files and keeps the version isn't noticed** until the process starts
  again.
- **A host whose commands can write the cache** gets a new copy at each call that finds a change,
  and a command could still change a script between the check and its run. Keep the cache out of
  every `Write` place.
- **The directories above the cache aren't checked.** The host sees to it that nobody else can
  replace them.
- **Without Unix's owners and modes,** as on Windows, the default cache isn't used, and one that the
  host sets is used unchecked.
- **`skill_read` may write the cache,** though it declares that it is read-only: it replaces a
  damaged copy.
- **A message that joins a running answer brings no reload.** The host's hook adds it, and only a
  message in `agent.Answer.Input` counts. So when that answer fails, and the host runs again with no
  new input, a skill that changed keeps its loaded text until the next input.
- **A choice is of one skill.** `Answer.Choose` takes one name, so a message can't carry two.
  `skill-mentions` is planned to change that.
- **A loaded skill can't be unloaded.** Its text stays pinned on its branch.
