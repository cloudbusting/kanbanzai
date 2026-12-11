---
name: do
description: Take a request or card through its configured workflow, stopping for decisions, gates or failures. Use when the owner asks to do work or resume a card.
argument-hint: "[request, card id or card number]"
---

# Do

Run `kanbanzai step do` first. It prints this route's `extend` and `context` from the project's
`[routes.do]` table (and nothing more when the project sets none): read every file in its `context`, and follow every
skill in its `extend` alongside this one, at the points this skill names. They are the project's own rules for this route.

The main session owns the conversation, board, claims, decisions, review and close. Run `kanbanzai context` and
read its files, then `kanbanzai workflow show` for the configured columns, steps, gates, pull order and isolation.
If there is no board, stop and use `/setup`. A new request goes to `/triage` first. For an existing card use its ID;
without one, continue relevant work in the current conversation before looking for new work, using this session's
claim or the relevant card when known. Otherwise use `kanbanzai wip --next`; when it offers nothing because cards are blocked by gates, holds or Needs lines,
run `/detangle` to find the card that frees them. The configured pull order only ranks a
choice /do makes itself: it never holds back a card the owner named. A card ahead of it in the pull order, further
along the pipeline, is not a reason to stop, hand the owner a different card or ask whether to go on; run the named
card. Respect the configured cap before starting a card, and a Doing column's `wip_limit` (a refused move into a full column is a stop that names the cards holding it, never forced); a held card, a closed gate, another session's live claim and
a hard audit finding still stop it.

A card can be named by its number alone. When the argument is only digits (`123`, `07`), run
`kanbanzai resolve <number>` first and use the id it prints in every command, path, branch and commit message. If it
refuses (no card has that number, or two do), stop and report its message; never guess a card.

Before picking up a new card, if the prior conversation is unrelated to that card, ask the owner through the question
tool whether to continue in this context and recommend a new clean session; wait for their answer before claiming or
starting the card. If they choose a new session, stop and hand over the card ID and next action. Do not ask merely
because a session has context: a related request or resumed card belongs in this conversation.

## Pick up or resume

Read the brief, especially Comments, Next action, Held and Where. Run `kanbanzai claim status <ID>`,
`kanbanzai step --for <ID>` and `kanbanzai workspace <ID>`. When that prints a `link:` line, the project uses the
bundled OpenCode plugin: `move ... start` runs it when it records the card's worktree, so run it yourself only for a
worktree you made by hand or before OpenCode is started there. For a resume with no live claim (an interrupted Doing
step, or a card stopped between steps with its work preserved in a column that needs a workspace) in worktree or
branch isolation, when the brief records that card's worktree or branch, run
`kanbanzai wip --audit --card <ID> --recovery`; otherwise run `kanbanzai wip --audit --card <ID>`. A design
interrupted before a workspace was recorded uses the ordinary audit. Recovery is a
pre-claim diagnostic, not a claim, and does not change the whole-board audit. A held card is never eligible: clear
the hold first, and only when its blocker has actually gone. Stop on a hard audit finding, another
session's live claim, a held or parked card, or a closed gate. Only the owner can unpark a card;
clear a hold only when its blocker has actually gone. Report what must happen next.
If the hold points to an open question in `## Questions`, direct the owner to `/answer <ID>`; do not claim or
clear it yourself. After the answer, use the card's route and audit to decide how it can resume.

The card-specific route distinguishes a fresh start, an interrupted step to resume, a skipped step, a gate and
close. A named step alone is not permission to execute it. Use `kanbanzai gate status <ID>` for the gate. Record an
owner gate only after the owner actually approves: `kanbanzai gate pass <ID> --note "<their words>"`. Never invent
approval or bypass a gate. For any other gate, record a pass only on evidence and authority the project requires.
For a production action resumed after interruption, confirm any required owner approval again before proceeding.

Claim before work: `kanbanzai claim claim <ID>`. Exit 3 means another session holds it: stop. Exit 4 means an
expired claim: take over only with `kanbanzai claim claim <ID> --takeover "<reason>"`; inspect the workspace status,
last commit, brief and handover before resuming. The claim may move the card automatically; `--no-move` records a
claim without starting the step. Re-read `kanbanzai step --for <ID>` after claiming, since the card may have moved.
After a recovery claim, run both the ordinary `kanbanzai wip --audit --card <ID>` and the recovery audit again;
stop if either has a hard finding, before touching the work. The second recovery audit checks for competing branch
claims that may have appeared since the first. Do not rebase, reset or discard work as part of recovery; inspect
divergence separately.

## Run the configured route

`/do` is an instruction to get the card done: it carries the card as far along its configured route as it can in one
run and does not stop when a step completes. After each successful step, re-read `kanbanzai step --for <ID>` and run
the next actionable step in the same turn. Only the individual step commands (`/design`, `/build`, `/check`) stop at
the end of their own step; that is step-scoped behavior, not `/do`'s. Stop only for the conditions below: a decision
or approval that waits on the owner, a red check or failure, a hold, a closed gate, a parked card, a skipped or
unsupported route, a finished card or the turn limit. Those stops exist to respect the safeguards, never to bypass
them, and a step boundary alone is never a reason to stop or to ask whether to go on.

Normal test-first checkpoints and partial progress within an unfinished step are not stop conditions: continue the
unfinished step in the same turn when it is safe and possible. An expected failing test in the red phase is not itself
a failed check; implement the change and rerun it. Unexpected failures, genuinely blocked work and the safeguards
above still require the appropriate stop or decision.

For each actionable step, run `kanbanzai step <name>` and read its context, skill and extensions. Follow the
configured skill and extensions; if no skill or a skip is reported, follow the card-specific close or next-route
instruction rather than inventing a step. If the route is ambiguous, stop and report it. Never treat a skipped,
held, gated or parked step as runnable. A resumed step needs no second start move. If the flow has no separate
in-progress column, keep the claim while working and follow the command's route; do not invent a column.

Before a required workspace, follow `kanbanzai workspace <ID>`: use its make instructions, record and work location,
not a guessed branch or path. The main session starts a step using the applicable command's instruction, normally
`kanbanzai move <ID> start` or the workspace's `then:` command when a workspace record is needed. If the claim
already moved it, do not move again. A refusal is a stop, not permission to force. For each successful step, use
`kanbanzai move <ID> finish --next "<next action>" --progress "<result>"` only when the route supports it; tick
tasks, renew the claim, and append a dated Comment only for a handover another session needs. Never edit Stage by
hand. Re-run `kanbanzai step --for <ID>` after each move, and use `kanbanzai wip --title <ID>` to update the main
session title. Follow any configured check skill in order; a red check or failed review stops advancement. Fix only
in scope and rerun affected checks; triage unrelated work. Never fabricate a backward transition if the command
does not support it: report the blocker and leave the card truthful.

Keep the claim between steps while proceeding. For a main-session decision, ask the owner directly through the question tool
with the recommended option and real alternatives, and wait for the answer. Once answered, continue the configured route
when permitted; do not call `kanbanzai ask`, do not release the claim, and do not require `/answer` solely for that
decision. When useful, record the decision durably in the brief or the project's decision record without creating an open
question. If the question tool is unavailable or the question is a deferred batch handoff, use the recorded-question,
hold and `/answer` workflow; existing open questions still use the recovery instructions above.

Stop if a decision or approval remains unanswered, or for a failure, a hold, a closed gate, a parked card, an
unsupported route, a finished card or the turn limit. Do not skip checks, approvals or shipping safeguards; run
configured release actions in the main session, not a subagent.

## Delegation

Delegate only contained tasks with named, non-overlapping files, a clear acceptance check, no open decision and
sufficient context. Keep sensitive work (authorisation, secrets, money, data deletion), work spanning most of the
brief, and a task that has already failed once in a subagent in the main session. The subagent's brief is all it
knows:

```
Card: <ID> — it never claims or edits the card.
Goal: <one sentence>
Owns: <files it may change>. Read first: <files, brief sections, the Comments handover, the workspace>
Do: <the change, specific>
Done when: <the acceptance check: a test name, a command and its expected output>
Not: <out of scope>
```

A subagent never claims, edits a card or board, comments, commits, pushes, ships, asks the owner or adds dependencies.
The main session reviews each diff and test result; a subagent's completion report is not proof. Sensitive work and
decisions remain in the main session. Parallel tasks must not share files.

## Close or stop

If the owner decides no further work is needed, `kanbanzai move <ID> close --reason "<why>"` records a no change
cancellation, not completed delivery. This explicit cancellation may leave a closed current-column gate, but never
overrides a hold, parking or claim safeguards. Preserve and inspect any workspace; cancellation is not cleanup.

Close only when the card-specific route says it can close and all required work, checks, approvals and delivery are
complete. Merge only when the configured workspace and project rules require it, into the configured integration
branch, after `kanbanzai tree --merge <ID>` exactly as `/check` describes: board-only changes by other sessions in the
main checkout do not stop it; a `blocked` answer, a refused merge or a conflict does, and no other session's file is
staged, committed, stashed, reset, discarded or edited to clear it. Pushing requires the owner's approval unless an approved delivery step authorizes it. Use the destination
and close instructions from `kanbanzai step --for <ID>` and `kanbanzai workflow show`, supplying `--done` with date,
commit and delivery outcome where required. If the move command cannot perform the reported route, stop and report
the limitation; do not claim it succeeded or force around it. Release the claim and use `/cleanup` only after proving
the workspace clean, merged and safe to remove; once the card is Done and not an early close, `/cleanup` removes a
workspace that passes those proofs without asking again, and keeps and reports any that does not.

At every stop make the brief true: current Next action, progress, hold if blocked or waiting, and a handover Comment
only if needed. Commit only this session's files by path when project rules and authorization permit (a board kept on a board branch is
published with `kanbanzai sync`, not committed by hand, and never on the main branch); never stage
another session's work. Renew then release the claim when stopping, including at a turn limit, after preserving the
work. Run `kanbanzai wip --audit --card <ID>` and report any remaining finding rather than hiding it. A stop on an
audit finding must not leave a second blocker: record that finding as the Held line and the Next action, preserve the
work, and release the claim; once the blocker has gone and the hold is cleared, the next `/do` resumes it through the
recovery audit, whose warning about that card's own unclaimed work is not a new stop. The exception is that one
finding: a released card's own preserved work always shows as a hard finding in the ordinary audit, and only a claim
resolves it, which a hold would bar. If the only hard finding is the card's own unclaimed workspace work, run
`kanbanzai wip --audit --card <ID> --recovery`; when that passes, record no Held line, name the preserved work in
Next, and say the next `/do` resumes through the recovery audit. Every other hard finding still becomes the Held line,
and a card the recovery audit does not cover (no workspace, another isolation mode) keeps the ordinary rule. A Held
line that records only this finding is the owner's to clear: do not clear it and do not claim around it; end the
stop block with `Yours: clear the Held line (it records only this card's own preserved work)`. If unfinished
work cannot safely be committed or a workspace removed, preserve it and say so. Do not delete another session's work.

Every stop ends with the same block, last, in plain language. The stage word is the card's actual column
(`interrupted` for a Doing-column card left without a claim; say a Held line out loud; name a red check):

```
**<ID> — <actual column>** · Where: <the card's workspace record, or the configured trunk when closed>
Owner: <claim label> · claim until <YYYY-MM-DD HH:MM UTC> | released
Committed: none | <sha> "<ID>: …" (pushed: no|yes) · Shipped: none | <what, where, which sha>
Tree: clean | <n> uncommitted files (named below); board changes by other sessions in the main checkout are theirs, not counted
Next: <the one step the next turn starts with>
Yours: nothing | decide <the question> | approve <the step that waits on the owner>
```

When something is the owner's, follow it with a question-tool call, the recommended option first. Never call the
card finished until the configured close has actually occurred.
