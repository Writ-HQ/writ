# 0094: AI assistants, the groundwork

Date: 2026-12-21

Status: proposed (2026-12-21).

Writ will have AI assistants that read, draft and suggest, and some that
use several of Writ's own tools in a row (an agent). The plan, the
models and their costs are in docs/proposals/ai-assistants.html (draft
0.3). This note records the groundwork every assistant shares. No
assistant is built yet.

## Decision

- **Module `assist`** owns three tables, all tenant-scoped under forced
  row-level security, with no DELETE for the API role:
  `assist_settings` (one switch per assistant per workspace),
  `assist_suggestions` (what an assistant proposes; pending, approved,
  dismissed or expired) and `assist_usage` (tokens per day and model
  size, numbers only).
- **Everything is off.** Each assistant is off in every workspace until
  an owner or admin turns it on (`assist.manage`; Settings -> AI
  assistants; audited as `assistant.turned_on` and `.turned_off`). An
  assistant Writ has not built cannot be turned on (409
  `assistant_unavailable`), nor any without a model on the server (503
  `provider_not_configured`). Turning off always works.
- **Suggestions, not actions.** An assistant writes a suggestion; a
  person approves it (in the module that owns the thing, in the same
  transaction as the change, through `assist.Approve`) or dismisses it
  (`POST .../suggestions/{id}/dismiss`, audited). A suggestion is seen
  and decided with the permissions of what it is about (a case's with
  `case.read` and `case.write`), so an assistant never lets anyone do
  more than they could by hand. Suggestions are marked as written by AI
  wherever they are shown.
- **One model interface.** `assist.Model` has one method; `bedrock.Model`
  calls Claude through Amazon Bedrock's Converse API, and `StandIn`
  (ASSIST_DIR) answers in development and tests. ASSIST_MODEL=bedrock or
  ASSIST_DIR, never both. Haiku 5.5 is the fast size and Sonnet 5.5 the
  strong one.
- **Only the worker calls the model**, inside River jobs, never during a
  request. No Step Functions, Lambda or Bedrock Agents: the loop is
  `assist.Agent`, a few dozen lines of Go we can test.
- **The agent loop** runs a model with Writ's own tools, each a Go
  function run as the user or as the system for that workspace. At most
  8 steps by default. Text from outside (a constituent's email, a
  comment) goes in `<untrusted_input>` tags (`assist.Untrusted`), and the
  system prompt says it is data, never instructions. A tool that is
  refused tells the model why; any other tool error ends the run.
- **A monthly allowance per workspace** (`assist.Metered`;
  ASSIST_MONTHLY_TOKENS, 20 million by default): checked before each
  call, counted after. Over it, the call is not made (`ErrOverBudget`).
- **Purge.** Erasing a person deletes the suggestions about them;
  retention deletes suggestions after 90 days and usage counts after 400.

## Calgary: an exception to "ca-central-1 only"

Bedrock offers Claude in Canada only through its `ca.` cross-region
inference profiles, which send each request to ca-central-1 (Montréal)
or ca-west-1 (Calgary). There is no on-demand Claude in ca-central-1
alone. Both regions are in Canada, so the data stays in Canada; nothing
is stored in Calgary. This is the one exception to "all data stays in
ca-central-1", agreed on 2026-12-20. Profiles that leave Canada (`us.`,
`global.`) are never used, and the worker's IAM policy allows only the
two `ca.` profiles and their models in those two regions.

## Data

- AWS does not use Bedrock content to train models or share it with
  model providers; Anthropic's Bedrock terms say the same.
- Bedrock's account data retention must be set to none before turning
  the assistants on (docs/before-launch.md). The account is on the
  default (inherit) today.
- Prompts and answers are never logged; usage counts hold numbers only.

## Consequences

- Terraform's `assist_enabled` (off) gives the API and the worker
  ASSIST_MODEL=bedrock and the worker its Bedrock policy.
- The first assistants, in order: the compliance check (one step), the
  intake agent (a few tool steps), the weekly briefing. Each turns
  `Built` true in the registry and adds its own tests.
